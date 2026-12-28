package auth

import (
	"context"
	"database/sql"
	"net/http"
	"os"
	"strings"
	"time"

	"sitecraft/internal/secrets"

	"github.com/alexedwards/scs/v2"
	"github.com/justinas/nosurf"
	"golang.org/x/crypto/bcrypt"
)

const (
	SessionKeyAdminAuth  = "admin_authenticated"
	SessionKeyAdminEmail = "admin_email"
	SessionKeyFlashError = "flash_error"
	SessionKeyFlashInfo  = "flash_info"
)

type csrfTokenContextKey struct{}

// WithCSRFToken stores the current request's masked CSRF token in ctx.
func WithCSRFToken(ctx context.Context, token string) context.Context {
	return context.WithValue(ctx, csrfTokenContextKey{}, token)
}

// CSRFTokenFromContext reads the CSRF token from ctx if present.
func CSRFTokenFromContext(ctx context.Context) string {
	if tok, ok := ctx.Value(csrfTokenContextKey{}).(string); ok {
		return tok
	}
	return ""
}

// NewSessionManager creates a configured SCS session manager.
func NewSessionManager(db *sql.DB, isPostgres bool) *scs.SessionManager {
	sm := scs.New()
	sm.Store = NewSQLStore(db, isPostgres)
	sm.Lifetime = 24 * time.Hour
	sm.IdleTimeout = 4 * time.Hour
	sm.Cookie.Name = "sitecraft_session"
	sm.Cookie.HttpOnly = true
	sm.Cookie.Path = "/"
	sm.Cookie.SameSite = http.SameSiteLaxMode

	// Secure cookie only in production (HTTPS) or when explicitly configured
	if secrets.IsProductionEnv() || strings.EqualFold(os.Getenv("COOKIE_SECURE"), "true") {
		sm.Cookie.Secure = true
	} else {
		sm.Cookie.Secure = false
	}

	return sm
}

// CloseSessionManager stops background workers owned by sm.Store if it implements Close().
func CloseSessionManager(sm *scs.SessionManager) {
	if sm == nil {
		return
	}
	if closer, ok := sm.Store.(interface{ Close() }); ok {
		closer.Close()
	}
}

const bcryptCost = 12

// HashPassword hashes plain text password with bcrypt.
func HashPassword(password string) (string, error) {
	bytes, err := bcrypt.GenerateFromPassword([]byte(password), bcryptCost)
	return string(bytes), err
}

// CheckPassword verifies plain password against bcrypt hash.
func CheckPassword(password, hash string) bool {
	err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password))
	return err == nil
}

// RequireAdminAuth returns a middleware protecting routes from unauthenticated users.
func RequireAdminAuth(sm *scs.SessionManager, redirectURL string) func(http.Handler) http.Handler {
	if redirectURL == "" {
		redirectURL = "/admin/login"
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			isAuth := sm.GetBool(r.Context(), SessionKeyAdminAuth)
			if !isAuth {
				// If HTMX request, ask client to redirect via HX-Redirect header
				if r.Header.Get("HX-Request") == "true" {
					w.Header().Set("HX-Redirect", redirectURL)
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
				http.Redirect(w, r, redirectURL, http.StatusSeeOther)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// CSRFProtection returns a nosurf CSRF middleware with exemptions for webhook and API paths.
func CSRFProtection(exemptPrefixes ...string) func(http.Handler) http.Handler {
	secureCookie := secrets.IsProductionEnv() || strings.EqualFold(os.Getenv("COOKIE_SECURE"), "true")
	return func(next http.Handler) http.Handler {
		injectToken := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tok := nosurf.Token(r)
			if tok != "" {
				r = r.WithContext(WithCSRFToken(r.Context(), tok))
			}
			next.ServeHTTP(w, r)
		})
		csrfHandler := nosurf.New(injectToken)
		csrfHandler.SetIsTLSFunc(func(r *http.Request) bool {
			return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
		})
		csrfHandler.SetBaseCookie(http.Cookie{ //nolint:gosec // G124: Secure derives from env/TLS check; HttpOnly is explicitly true
			Name:     nosurf.CookieName,
			Path:     "/",
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
			Secure:   secureCookie,
			MaxAge:   nosurf.MaxAge,
		})
		csrfHandler.SetFailureHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "400 Bad Request: Invalid or missing CSRF token", http.StatusBadRequest)
		}))
		csrfHandler.ExemptFunc(func(r *http.Request) bool {
			// Exempt specific API and webhook endpoints
			path := r.URL.Path
			for _, prefix := range exemptPrefixes {
				if strings.HasPrefix(path, prefix) {
					return true
				}
			}
			// Default exempt paths for external integrations / webhooks
			if strings.HasPrefix(path, "/api/webhook") || strings.HasPrefix(path, "/api/telegram") {
				return true
			}
			return false
		})
		return csrfHandler
	}
}

// CSRFToken returns the current request CSRF token string.
func CSRFToken(r *http.Request) string {
	return nosurf.Token(r)
}

// SetAdminSession marks the current session as authenticated for the given email.
func SetAdminSession(ctx context.Context, sm *scs.SessionManager, email string) error {
	if err := sm.RenewToken(ctx); err != nil {
		return err
	}
	sm.Put(ctx, SessionKeyAdminAuth, true)
	sm.Put(ctx, SessionKeyAdminEmail, email)
	return nil
}

// ClearAdminSession logs out administrator by clearing session values and renewing token.
func ClearAdminSession(ctx context.Context, sm *scs.SessionManager) error {
	sm.Remove(ctx, SessionKeyAdminAuth)
	sm.Remove(ctx, SessionKeyAdminEmail)
	return sm.RenewToken(ctx)
}

// InvalidateOtherSessions renews the current session token and deletes all other persisted sessions.
func InvalidateOtherSessions(ctx context.Context, sm *scs.SessionManager) error {
	if sm == nil {
		return nil
	}
	if err := sm.RenewToken(ctx); err != nil {
		return err
	}
	keepToken := sm.Token(ctx)
	if deleter, ok := sm.Store.(interface{ DeleteAllExcept(string) error }); ok {
		return deleter.DeleteAllExcept(keepToken)
	}
	return nil
}

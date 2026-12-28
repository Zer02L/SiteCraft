package server

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"unicode/utf8"

	"sitecraft/internal/auth"
	"sitecraft/internal/models"
	"sitecraft/internal/secrets"
	"sitecraft/ui/pages"
)

func (s *Server) initBootstrapAdminPassword() {
	if !secrets.IsProductionEnv() {
		return
	}
	settings, _ := s.Repo.GetSiteSettings(context.Background())
	if settings.ClientAdminPasswordHash != "" || settings.ClientAdminPassword != "" {
		return
	}
	if strings.TrimSpace(os.Getenv("ADMIN_PASSWORD")) != "" {
		return
	}

	raw := make([]byte, 18)
	if _, err := rand.Read(raw); err != nil {
		slog.Error("failed to generate one-time bootstrap admin password", "error", err)
		return
	}
	oneTime := base64.RawURLEncoding.EncodeToString(raw)
	hash, err := auth.HashPassword(oneTime)
	if err != nil {
		slog.Error("failed to hash one-time bootstrap admin password", "error", err)
		return
	}
	s.authMu.Lock()
	s.bootstrapAdminPasswordHash = hash
	s.authMu.Unlock()
	slog.Warn("ADMIN_PASSWORD not set in production; generated one-time bootstrap password (change immediately in Security tab)", "bootstrap_password", oneTime)
}

func (s *Server) verifyAdminPassword(settings models.SiteSettings, password string) bool {
	if password == "" {
		return false
	}
	if settings.ClientAdminPasswordHash != "" {
		return auth.CheckPassword(password, settings.ClientAdminPasswordHash)
	}
	if settings.ClientAdminPassword != "" {
		return subtle.ConstantTimeCompare([]byte(password), []byte(settings.ClientAdminPassword)) == 1
	}
	if envPass := strings.TrimSpace(os.Getenv("ADMIN_PASSWORD")); envPass != "" {
		return subtle.ConstantTimeCompare([]byte(password), []byte(envPass)) == 1
	}
	s.authMu.RLock()
	bootstrapHash := s.bootstrapAdminPasswordHash
	s.authMu.RUnlock()
	if bootstrapHash != "" {
		return auth.CheckPassword(password, bootstrapHash)
	}
	if !secrets.IsProductionEnv() {
		return subtle.ConstantTimeCompare([]byte(password), []byte("admin123")) == 1
	}
	return false
}

// HandleAdminLoginPage renders admin login screen.
func (s *Server) HandleAdminLoginPage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if s.SessionMgr.GetBool(ctx, auth.SessionKeyAdminAuth) {
		http.Redirect(w, r, "/admin", http.StatusSeeOther)
		return
	}
	settings, _ := s.Repo.GetSiteSettings(ctx)
	errMsg := s.SessionMgr.PopString(ctx, auth.SessionKeyFlashError)

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pages.ClientLogin(settings, errMsg).Render(ctx, w)
}

// HandleAdminLogin authenticates administrator.
func (s *Server) HandleAdminLogin(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !parseFormSafe(w, r) {
		return
	}
	password := strings.TrimSpace(r.FormValue("password"))

	settings, _ := s.Repo.GetSiteSettings(ctx)
	authenticated := s.verifyAdminPassword(settings, password)

	if !authenticated {
		s.SessionMgr.Put(ctx, auth.SessionKeyFlashError, "Неверный пароль доступа")
		http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
		return
	}

	// Auto-migrate legacy plaintext admin password to bcrypt hash on successful login.
	if settings.ClientAdminPassword != "" && settings.ClientAdminPasswordHash == "" {
		if hash, err := auth.HashPassword(password); err == nil {
			settings.ClientAdminPasswordHash = hash
			settings.ClientAdminPassword = ""
			if err := s.Repo.UpsertSiteSettings(ctx, settings); err != nil {
				slog.Error("failed to persist migrated bcrypt admin password hash", "error", err)
			}
		}
	}

	if err := auth.SetAdminSession(ctx, s.SessionMgr, "admin@sitecraft.local"); err != nil {
		slog.Error("failed to create admin session", "error", err)
		s.SessionMgr.Put(ctx, auth.SessionKeyFlashError, "Не удалось создать сессию администратора")
		http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
		return
	}
	slog.Info("Admin logged in successfully", "ip", extractClientIP(r))
	http.Redirect(w, r, "/admin", http.StatusSeeOther)
}

// HandleAdminLogout clears session.
func (s *Server) HandleAdminLogout(w http.ResponseWriter, r *http.Request) {
	_ = auth.ClearAdminSession(r.Context(), s.SessionMgr)
	http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
}

// HandleAdminChangePassword updates the administrator password and returns ClientSecurityTab.
func (s *Server) HandleAdminChangePassword(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !parseFormSafe(w, r) {
		return
	}
	currentPass := strings.TrimSpace(r.FormValue("current_password"))
	newPass := strings.TrimSpace(r.FormValue("new_password"))
	confirmPass := strings.TrimSpace(r.FormValue("confirm_password"))

	settings, _ := s.Repo.GetSiteSettings(ctx)

	var msg, errMsg string
	if currentPass == "" {
		errMsg = "Введите текущий пароль."
	} else if !s.verifyAdminPassword(settings, currentPass) {
		errMsg = "Текущий пароль указан неверно."
	}

	if errMsg == "" && utf8.RuneCountInString(newPass) < 8 {
		errMsg = "Новый пароль должен содержать не менее 8 символов."
	}
	if errMsg == "" && confirmPass != newPass {
		errMsg = "Новые пароли не совпадают."
	}

	if errMsg == "" {
		hash, err := auth.HashPassword(newPass)
		if err != nil {
			errMsg = "Не удалось зашифровать пароль."
		} else {
			settings.ClientAdminPasswordHash = hash
			settings.ClientAdminPassword = ""
			if err := s.Repo.UpsertSiteSettings(ctx, settings); err != nil {
				errMsg = "Ошибка сохранения пароля."
			} else {
				s.authMu.Lock()
				s.bootstrapAdminPasswordHash = ""
				s.authMu.Unlock()
				if invErr := auth.InvalidateOtherSessions(ctx, s.SessionMgr); invErr != nil {
					slog.Warn("failed to invalidate other admin sessions after password change", "error", invErr)
				}
				msg = "Пароль доступа успешно обновлён."
				w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Пароль обновлён","tone":"success"}}`)
			}
		}
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pages.ClientSecurityTab(msg, errMsg).Render(ctx, w)
}

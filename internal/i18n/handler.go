package i18n

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/go-chi/chi/v5"
)

func isHTTPS(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

// SafeLocalRedirect validates rawReferer against requestHost and strips any lang query parameter.
func SafeLocalRedirect(rawReferer, requestHost string) string {
	ref := strings.TrimSpace(rawReferer)
	if ref == "" || strings.ContainsAny(ref, "\r\n\x00\\") {
		return "/"
	}
	u, err := url.Parse(ref)
	if err != nil {
		return "/"
	}
	if u.Scheme != "" || u.Host != "" {
		if (!strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https")) ||
			requestHost == "" || !strings.EqualFold(u.Host, requestHost) {
			return "/"
		}
	}
	target := u.Path
	if target == "" {
		target = "/"
	}
	if !strings.HasPrefix(target, "/") || strings.HasPrefix(target, "//") || strings.HasPrefix(target, "/\\") {
		return "/"
	}
	q := u.Query()
	q.Del("lang")
	if encoded := q.Encode(); encoded != "" {
		target += "?" + encoded
	}
	return target
}

// HandleSetLang handles language switching via /api/lang/{code}.
// It sets the cookie and redirects the visitor back to a validated local Referer or root.
func HandleSetLang(w http.ResponseWriter, r *http.Request) {
	code := chi.URLParam(r, "code")
	if code == "" {
		code = r.PathValue("code")
	}
	normalized := Normalize(code)

	http.SetCookie(w, &http.Cookie{ //nolint:gosec // G124: Secure derives from TLS/X-Forwarded-Proto; non-sensitive UI locale cookie
		Name:     CookieName,
		Value:    normalized,
		Path:     "/",
		MaxAge:   365 * 24 * 3600,
		SameSite: http.SameSiteLaxMode,
		Secure:   isHTTPS(r),
		HttpOnly: false,
	})

	targetURL := SafeLocalRedirect(r.Header.Get("Referer"), r.Host)
	http.Redirect(w, r, targetURL, http.StatusSeeOther) //nolint:gosec // G710: targetURL is strictly validated as local path
}

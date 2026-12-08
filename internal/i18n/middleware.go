package i18n

import (
	"net/http"
	"net/url"
	"strings"
)

func requestOriginURL(r *http.Request) string {
	if r == nil {
		return ""
	}
	host := strings.TrimSpace(r.Host)
	if host == "" || strings.ContainsAny(host, " \t\r\n\x00\\/<>\"'?") {
		return ""
	}
	scheme := "http"
	if isHTTPS(r) {
		scheme = "https"
	}
	path := "/"
	if r.URL != nil && r.URL.Path != "" {
		path = r.URL.Path
	}
	u := url.URL{
		Scheme: scheme,
		Host:   host,
		Path:   path,
	}
	return u.String()
}

// HTTPMiddleware returns a standard net/http middleware compatible with Chi.
func HTTPMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lang := DetectLang(r)

		qLang := strings.TrimSpace(r.URL.Query().Get("lang"))
		if qLang != "" {
			normalized := Normalize(qLang)
			http.SetCookie(w, &http.Cookie{ //nolint:gosec // G124: Secure derives from TLS/X-Forwarded-Proto; non-sensitive UI locale cookie
				Name:     CookieName,
				Value:    normalized,
				Path:     "/",
				MaxAge:   365 * 24 * 3600,
				SameSite: http.SameSiteLaxMode,
				Secure:   isHTTPS(r),
				HttpOnly: false,
			})
			lang = normalized
		}

		ctx := WithLocale(r.Context(), lang)
		if reqURL := requestOriginURL(r); reqURL != "" {
			ctx = WithRequestURL(ctx, reqURL)
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// Middleware is an alias for HTTPMiddleware.
func Middleware(next http.Handler) http.Handler {
	return HTTPMiddleware(next)
}

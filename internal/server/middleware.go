package server

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"time"

	"sitecraft/internal/media"
	"sitecraft/internal/models"
)

// GetUTMData extracts UTM attribution stored by HTTPUTMMiddleware from request context.
func GetUTMData(ctx context.Context) UTMData {
	if val, ok := ctx.Value(utmContextKey{}).(UTMData); ok {
		return val
	}
	return UTMData{}
}

func maxBodyBytesForPath(path string) int64 {
	switch path {
	case "/admin/importer/upload", "/client/importer/upload":
		return 50 << 20
	case "/admin/media/upload", "/client/media/upload":
		return media.MaxUploadSize + (1 << 20)
	case "/admin/api/theme/extract-palette", "/client/api/theme/extract-palette",
		"/admin/articles/save", "/client/articles/save":
		return 12 << 20
	default:
		return 1 << 20
	}
}

// HTTPMaxBodySizeMiddleware bounds incoming mutating request bodies via http.MaxBytesReader.
func HTTPMaxBodySizeMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost, http.MethodPut, http.MethodPatch:
			if r.Body != nil {
				r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytesForPath(r.URL.Path))
			}
		}
		next.ServeHTTP(w, r)
	})
}

func parseFormSafe(w http.ResponseWriter, r *http.Request) bool {
	if err := r.ParseForm(); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			http.Error(w, "Request body too large", http.StatusRequestEntityTooLarge)
			return false
		}
		http.Error(w, "Invalid form payload", http.StatusBadRequest)
		return false
	}
	return true
}

func parseFormOrMultipart(w http.ResponseWriter, r *http.Request, maxMemory int64) bool {
	ct := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(maxMemory); err != nil { //nolint:gosec // G120: request body bounded via HTTPMaxBodySizeMiddleware
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				http.Error(w, "Request body too large", http.StatusRequestEntityTooLarge)
				return false
			}
			http.Error(w, "Invalid multipart payload", http.StatusBadRequest)
			return false
		}
		return true
	}
	return parseFormSafe(w, r)
}

// --- A/B Testing ---
const ABCookieName = "sitecraft_ab"

type abContextKey struct{}

var botUserAgentMarkers = []string{
	"bot",
	"crawler",
	"spider",
	"slurp",
	"mediapartners-google",
	"adsbot",
	"apis-google",
	"feedfetcher-google",
	"yandex",
	"bingpreview",
	"facebookexternalhit",
	"facebot",
	"twitterbot",
	"telegrambot",
	"whatsapp",
	"vkshare",
	"linkedinbot",
	"discordbot",
	"slackbot",
	"lighthouse",
	"pagespeed",
	"gtmetrix",
	"pingdom",
	"uptimerobot",
	"headlesschrome",
	"curl/",
	"wget/",
	"python-requests",
	"go-http-client",
	"httpie",
	"semrush",
	"ahrefs",
	"bytespider",
	"petalbot",
}

func shouldSkipABPath(path string) bool {
	if strings.HasPrefix(path, "/assets/") || strings.HasPrefix(path, "/media/") {
		return true
	}
	if path == "/api" || strings.HasPrefix(path, "/api/") {
		return true
	}
	if path == "/health" || path == "/sitemap.xml" || path == "/robots.txt" || path == "/favicon.ico" {
		return true
	}
	if path == "/admin" || strings.HasPrefix(path, "/admin/") ||
		path == "/client" || strings.HasPrefix(path, "/client/") ||
		path == "/fleet" || strings.HasPrefix(path, "/fleet/") {
		return true
	}
	return false
}

func isBotUserAgent(ua string) bool {
	if ua == "" {
		return false
	}
	lower := strings.ToLower(ua)
	for _, marker := range botUserAgentMarkers {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func WithABVariant(ctx context.Context, variant string) context.Context {
	return context.WithValue(ctx, abContextKey{}, variant)
}

func GetABVariant(ctx context.Context) string {
	if val, ok := ctx.Value(abContextKey{}).(string); ok && (val == "A" || val == "B") {
		return val
	}
	return "A"
}

func isHTTPS(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

func setABCookie(w http.ResponseWriter, r *http.Request, variant string) {
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // G124: non-sensitive A/B variant cookie; Secure set when TLS active
		Name:     ABCookieName,
		Value:    variant,
		Path:     "/",
		MaxAge:   30 * 24 * 3600,
		SameSite: http.SameSiteLaxMode,
		Secure:   isHTTPS(r),
	})
}

func HTTPABTestingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if shouldSkipABPath(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		if isBotUserAgent(r.UserAgent()) {
			next.ServeHTTP(w, r.WithContext(WithABVariant(r.Context(), "A")))
			return
		}
		if r.Method != http.MethodGet {
			variant := "A"
			if cookie, err := r.Cookie(ABCookieName); err == nil && cookie != nil && (cookie.Value == "A" || cookie.Value == "B") {
				variant = cookie.Value
			}
			next.ServeHTTP(w, r.WithContext(WithABVariant(r.Context(), variant)))
			return
		}

		var variant string
		if qParam := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("ab"))); qParam == "A" || qParam == "B" {
			variant = qParam
			setABCookie(w, r, variant)
		} else if cookie, err := r.Cookie(ABCookieName); err == nil && cookie != nil && (cookie.Value == "A" || cookie.Value == "B") {
			variant = cookie.Value
		} else {
			if rand.IntN(2) == 0 { //nolint:gosec // G404: non-cryptographic A/B bucket assignment
				variant = "A"
			} else {
				variant = "B"
			}
			setABCookie(w, r, variant)
		}
		next.ServeHTTP(w, r.WithContext(WithABVariant(r.Context(), variant)))
	})
}

// --- UTM Attribution ---
const UTMCookieName = "sitecraft_utm"

type utmContextKey struct{}

type UTMData struct {
	Source   string `json:"source,omitempty"`
	Medium   string `json:"medium,omitempty"`
	Campaign string `json:"campaign,omitempty"`
	Content  string `json:"content,omitempty"`
	Term     string `json:"term,omitempty"`
	Yclid    string `json:"yclid,omitempty"`
	Gclid    string `json:"gclid,omitempty"`
}

func (u UTMData) IsEmpty() bool {
	return u.Source == "" && u.Medium == "" && u.Campaign == "" &&
		u.Content == "" && u.Term == "" && u.Yclid == "" && u.Gclid == ""
}

func trimMaxRunes(s string, maxRunes int) string {
	s = strings.TrimSpace(s)
	if maxRunes <= 0 || len(s) <= maxRunes {
		return s
	}
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes])
}

func HTTPUTMMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		queryUTM := UTMData{
			Source:   trimMaxRunes(q.Get("utm_source"), 128),
			Medium:   trimMaxRunes(q.Get("utm_medium"), 128),
			Campaign: trimMaxRunes(q.Get("utm_campaign"), 128),
			Content:  trimMaxRunes(q.Get("utm_content"), 128),
			Term:     trimMaxRunes(q.Get("utm_term"), 128),
			Yclid:    trimMaxRunes(q.Get("yclid"), 128),
			Gclid:    trimMaxRunes(q.Get("gclid"), 128),
		}

		var utmData UTMData
		if !queryUTM.IsEmpty() {
			utmData = queryUTM
			if rawJSON, err := json.Marshal(utmData); err == nil {
				http.SetCookie(w, &http.Cookie{ //nolint:gosec // G124: non-sensitive UTM attribution cookie; Secure set when TLS active
					Name:     UTMCookieName,
					Value:    url.QueryEscape(string(rawJSON)),
					Path:     "/",
					MaxAge:   30 * 24 * 3600,
					SameSite: http.SameSiteLaxMode,
					Secure:   isHTTPS(r),
				})
			}
		} else if cookie, err := r.Cookie(UTMCookieName); err == nil && cookie != nil && cookie.Value != "" {
			if decoded, err := url.QueryUnescape(cookie.Value); err == nil {
				_ = json.Unmarshal([]byte(decoded), &utmData)
			}
		}

		ctx := context.WithValue(r.Context(), utmContextKey{}, utmData)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func isTrustedProxyAddr(remoteAddr string) bool {
	host := strings.TrimSpace(remoteAddr)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	if addr.IsLoopback() || addr.IsPrivate() {
		return true
	}
	if extra := strings.TrimSpace(os.Getenv("TRUSTED_PROXIES")); extra != "" {
		for _, item := range strings.Split(extra, ",") {
			p, parseErr := netip.ParsePrefix(strings.TrimSpace(item))
			if parseErr == nil && p.Contains(addr) {
				return true
			}
		}
	}
	return false
}

func resolveClientIPFromXFF(xff string) string {
	parts := strings.Split(xff, ",")
	var leftmostValid string
	for i := len(parts) - 1; i >= 0; i-- {
		hop := strings.TrimSpace(parts[i])
		if hop == "" || net.ParseIP(hop) == nil {
			continue
		}
		leftmostValid = hop
		if !isTrustedProxyAddr(hop) {
			return hop
		}
	}
	return leftmostValid
}

// TrustedProxyRealIP updates r.RemoteAddr from X-Forwarded-For / X-Real-IP only
// when the direct peer belongs to loopback, private proxy networks, or TRUSTED_PROXIES CIDRs.
func TrustedProxyRealIP(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isTrustedProxyAddr(r.RemoteAddr) {
			if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
				if ip := resolveClientIPFromXFF(xff); ip != "" {
					r.RemoteAddr = ip
				}
			} else if xrip := strings.TrimSpace(r.Header.Get("X-Real-IP")); xrip != "" && net.ParseIP(xrip) != nil {
				r.RemoteAddr = xrip
			}
		} else {
			// Strip forwarding headers from untrusted peers so downstream code cannot trust spoofed scheme or IP.
			r.Header.Del("X-Forwarded-For")
			r.Header.Del("X-Real-IP")
			r.Header.Del("X-Forwarded-Proto")
		}
		next.ServeHTTP(w, r)
	})
}

// HTTPSecurityHeadersMiddleware sets baseline browser security headers on all responses
// without overriding stricter handler-specific policies (e.g. sandboxed SVG CSP).
func HTTPSecurityHeadersMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		if h.Get("X-Content-Type-Options") == "" {
			h.Set("X-Content-Type-Options", "nosniff")
		}
		if h.Get("X-Frame-Options") == "" {
			h.Set("X-Frame-Options", "SAMEORIGIN")
		}
		if h.Get("Referrer-Policy") == "" {
			h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		}
		if h.Get("Permissions-Policy") == "" {
			h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		}
		if h.Get("Content-Security-Policy") == "" {
			h.Set("Content-Security-Policy", "frame-ancestors 'self'; object-src 'none'; base-uri 'self'; form-action 'self'")
		}
		if isHTTPS(r) && h.Get("Strict-Transport-Security") == "" {
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		next.ServeHTTP(w, r)
	})
}

func setReportOnlyCSP(w http.ResponseWriter, settings models.SiteSettings, mapIframe string) {
	scriptSrc := []string{"'self'", "'unsafe-inline'", "'unsafe-eval'"}
	frameSrc := []string{"'self'"}
	connectSrc := []string{"'self'"}

	if strings.TrimSpace(settings.YandexMetrikaID) != "" {
		scriptSrc = append(scriptSrc, "https://mc.yandex.ru")
		connectSrc = append(connectSrc, "https://mc.yandex.ru", "wss://mc.yandex.ru")
	}
	if settings.EnableTurnstile {
		scriptSrc = append(scriptSrc, "https://challenges.cloudflare.com")
		frameSrc = append(frameSrc, "https://challenges.cloudflare.com")
	}
	if settings.EnableTMA {
		scriptSrc = append(scriptSrc, "https://telegram.org")
	}
	if safeMap := models.SafeMapIframeURL(mapIframe); safeMap != "" {
		if u, err := url.Parse(safeMap); err == nil && u.Host != "" {
			frameSrc = append(frameSrc, "https://"+u.Host)
		}
	}

	policy := strings.Join([]string{
		"default-src 'self'",
		"script-src " + strings.Join(scriptSrc, " "),
		"style-src 'self' 'unsafe-inline'",
		"img-src 'self' data: https:",
		"font-src 'self' data:",
		"connect-src " + strings.Join(connectSrc, " "),
		"frame-src " + strings.Join(frameSrc, " "),
		"frame-ancestors 'self'",
		"object-src 'none'",
		"base-uri 'self'",
		"form-action 'self'",
	}, "; ")
	w.Header().Set("Content-Security-Policy-Report-Only", policy)
}

// --- Cache-Control ---
func HTTPCacheControlMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		method := r.Method

		switch {
		case strings.HasPrefix(path, "/assets/"), strings.HasPrefix(path, "/media/"):
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		case strings.HasPrefix(path, "/admin"), strings.HasPrefix(path, "/client"), strings.HasPrefix(path, "/fleet"):
			w.Header().Set("Cache-Control", "private, no-cache, no-store, must-revalidate")
			w.Header().Set("Pragma", "no-cache")
			w.Header().Set("Expires", "0")
		case strings.HasSuffix(path, "/sse") || strings.Contains(path, "/sse/"):
			w.Header().Set("Cache-Control", "no-cache, no-transform")
			w.Header().Set("Connection", "keep-alive")
		case strings.HasPrefix(path, "/blog/") && method == http.MethodGet:
			if w.Header().Get("Cache-Control") == "" {
				w.Header().Set("Cache-Control", "public, max-age=300, stale-while-revalidate=3600")
			}
		case method == http.MethodGet:
			if w.Header().Get("Cache-Control") == "" {
				w.Header().Set("Cache-Control", "private, no-cache")
			}
		default:
			if w.Header().Get("Cache-Control") == "" {
				w.Header().Set("Cache-Control", "no-store")
			}
		}

		next.ServeHTTP(w, r)
	})
}

// --- Structured Request Logger ---
type statusRecorder struct {
	http.ResponseWriter
	status  int
	written int64
}

func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

func (r *statusRecorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	n, err := r.ResponseWriter.Write(b)
	r.written += int64(n)
	return n, err
}

func (r *statusRecorder) Flush() {
	if f, ok := r.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (r *statusRecorder) Unwrap() http.ResponseWriter {
	return r.ResponseWriter
}

func HTTPRequestLoggerMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		path := r.URL.Path

		rec := &statusRecorder{
			ResponseWriter: w,
			status:         http.StatusOK,
		}

		next.ServeHTTP(rec, r)

		if strings.HasPrefix(path, "/assets/") {
			return
		}

		latency := time.Since(start)
		status := rec.status

		clientIP := extractClientIP(r)

		attrs := []slog.Attr{
			slog.String("method", r.Method),
			slog.String("path", path),
			slog.Int("status", status),
			slog.Duration("latency", latency),
			slog.String("ip", clientIP),
			slog.Int64("bytes", rec.written),
		}

		switch {
		case status >= 500:
			slog.LogAttrs(r.Context(), slog.LevelError, "http_request", attrs...)
		case status >= 400:
			slog.LogAttrs(r.Context(), slog.LevelWarn, "http_request", attrs...)
		default:
			slog.LogAttrs(r.Context(), slog.LevelInfo, "http_request", attrs...)
		}
	})
}

// HTTPRedirectMiddleware intercepts incoming requests and matches them against the
// in-memory redirects hash-map. Redirects are served with 301 Moved Permanently in < 0.1 ms.
func (s *Server) HTTPRedirectMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path

		// Never redirect internal assets, media, admin console, or API requests
		if strings.HasPrefix(path, "/assets/") ||
			strings.HasPrefix(path, "/media/") ||
			strings.HasPrefix(path, "/admin") ||
			strings.HasPrefix(path, "/client") ||
			strings.HasPrefix(path, "/api") {
			next.ServeHTTP(w, r)
			return
		}

		if s.Repo != nil {
			if rule, found := s.Repo.FindRedirect(r.Context(), path, r.URL.RequestURI()); found {
				statusCode := rule.StatusCode
				if statusCode != http.StatusMovedPermanently && statusCode != http.StatusFound {
					statusCode = http.StatusMovedPermanently
				}
				http.Redirect(w, r, rule.TargetPath, statusCode) //nolint:gosec // G710: redirect target originates from admin-managed redirects table
				return
			}
		}

		next.ServeHTTP(w, r)
	})
}

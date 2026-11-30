package server_test

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"sitecraft/internal/cache"
	"sitecraft/internal/db"
	"sitecraft/internal/media"
	"sitecraft/internal/server"
	"sitecraft/internal/testutil"
)

func setupTestServer(t *testing.T) (*server.Server, *sql.DB) {
	t.Helper()
	cache.GetStore().InvalidateAll()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	conn, queries, err := db.Open(fmt.Sprintf("file:%s?_pragma=busy_timeout(5000)", dbPath))
	if err != nil {
		t.Fatalf("failed to open test db: %v", err)
	}

	mediaSvc, err := media.NewService(t.TempDir())
	if err != nil {
		t.Fatalf("failed to init media service: %v", err)
	}

	sessionMgr := testutil.NewTestSessionManager(t, conn)

	srv, err := server.New(conn, queries, mediaSvc, sessionMgr)
	if err != nil {
		t.Fatalf("failed to create server: %v", err)
	}
	srv.Repo.WithCache(&cache.Store{})
	return srv, conn
}

func fetchCSRF(t *testing.T, srv *server.Server) (*http.Cookie, string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/admin/login", nil)
	rr := httptest.NewRecorder()
	srv.Router.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /admin/login for CSRF failed with %d", rr.Code)
	}
	var csrfCookie *http.Cookie
	for _, c := range rr.Result().Cookies() {
		if c.Name == "csrf_token" {
			csrfCookie = c
			break
		}
	}
	if csrfCookie == nil {
		t.Fatalf("expected csrf_token cookie on GET /admin/login")
	}
	body := rr.Body.String()
	const marker = `<meta name="csrf-token" content="`
	idx := strings.Index(body, marker)
	if idx == -1 {
		t.Fatalf("expected csrf-token meta tag in /admin/login response")
	}
	rest := body[idx+len(marker):]
	end := strings.Index(rest, `"`)
	if end == -1 {
		t.Fatalf("malformed csrf-token meta tag")
	}
	return csrfCookie, rest[:end]
}

func attachCSRF(req *http.Request, csrfCookie *http.Cookie, token string) {
	if csrfCookie != nil {
		req.AddCookie(csrfCookie)
	}
	if token != "" {
		req.Header.Set("X-CSRF-Token", token)
	}
	if req.Header.Get("Origin") == "" && req.Host != "" {
		req.Header.Set("Origin", "http://"+req.Host)
	}
}

func TestPublicRoutes(t *testing.T) {
	srv, conn := setupTestServer(t)
	defer conn.Close()

	routes := []string{
		"/",
		"/blog",
		"/privacy",
		"/terms",
		"/careers",
		"/invoice",
		"/track",
		"/shop",
		"/vip",
		"/health",
		"/api/health",
		"/sitemap.xml",
	}

	for _, route := range routes {
		req := httptest.NewRequest("GET", route, nil)
		rr := httptest.NewRecorder()
		srv.Router.ServeHTTP(rr, req)

		if rr.Code != http.StatusOK {
			t.Errorf("route %s returned status %d, expected 200", route, rr.Code)
		}

		if route == "/" {
			body := rr.Body.String()
			if strings.Contains(body, "quill.min.js") || strings.Contains(body, "quill.snow.css") {
				t.Errorf("public route / should not include Quill assets (Phase 1.1)")
			}
			if strings.Contains(body, "fonts.googleapis.com") || strings.Contains(body, "fonts.gstatic.com") {
				t.Errorf("public route / should not include external Google Fonts (Phase 1.2)")
			}
		}
	}
}

func TestHTMXLeadSubmission(t *testing.T) {
	srv, conn := setupTestServer(t)
	defer conn.Close()

	form := url.Values{}
	form.Set("name", "Алексей Смирнов")
	form.Set("phone", "+7 (911) 222-33-44")
	form.Set("source", "Онлайн-запись")

	req := httptest.NewRequest("POST", "/api/leads", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rr := httptest.NewRecorder()

	srv.Router.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d: %s", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), "Алексей Смирнов") {
		t.Errorf("expected response to contain lead name, got: %s", rr.Body.String())
	}
}

func TestAdminAuthProtection(t *testing.T) {
	srv, conn := setupTestServer(t)
	defer conn.Close()

	// 1. Unauthenticated request to /admin should redirect to /admin/login
	req := httptest.NewRequest("GET", "/admin", nil)
	rr := httptest.NewRecorder()
	srv.Router.ServeHTTP(rr, req)

	if rr.Code != http.StatusSeeOther {
		t.Errorf("expected redirect status 303, got %d", rr.Code)
	}
	if loc := rr.Header().Get("Location"); loc != "/admin/login" {
		t.Errorf("expected redirect to /admin/login, got %s", loc)
	}

	// 2. Login with password + CSRF token
	csrfCookie, csrfToken := fetchCSRF(t, srv)
	loginForm := url.Values{}
	loginForm.Set("password", "admin123")
	loginForm.Set("csrf_token", csrfToken)
	loginReq := httptest.NewRequest("POST", "/admin/login", strings.NewReader(loginForm.Encode()))
	loginReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	loginReq.Header.Set("Origin", "http://"+loginReq.Host)
	loginReq.AddCookie(csrfCookie)
	loginRR := httptest.NewRecorder()

	srv.Router.ServeHTTP(loginRR, loginReq)

	if loginRR.Code != http.StatusSeeOther {
		t.Fatalf("login failed, status %d", loginRR.Code)
	}

	cookies := loginRR.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatalf("expected session cookie after login")
	}

	// 3. Authenticated request to /admin should return 200
	authReq := httptest.NewRequest("GET", "/admin", nil)
	for _, c := range cookies {
		authReq.AddCookie(c)
	}
	authRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(authRR, authReq)

	if authRR.Code != http.StatusOK {
		t.Errorf("expected status 200 for authenticated admin, got %d", authRR.Code)
	}
}

func TestHealthEndpoint(t *testing.T) {
	srv, conn := setupTestServer(t)
	defer conn.Close()

	req := httptest.NewRequest("GET", "/health", nil)
	rr := httptest.NewRecorder()
	srv.Router.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected status 200 from /health, got %d", rr.Code)
	}

	var payload map[string]interface{}
	if err := json.Unmarshal(rr.Body.Bytes(), &payload); err != nil {
		t.Fatalf("failed to decode health JSON: %v", err)
	}

	if payload["status"] != "ok" {
		t.Errorf("expected status 'ok', got %v", payload["status"])
	}
	if payload["database"] != "connected" {
		t.Errorf("expected database 'connected', got %v", payload["database"])
	}
	if _, ok := payload["uptime"]; !ok {
		t.Errorf("expected uptime in health payload")
	}
}

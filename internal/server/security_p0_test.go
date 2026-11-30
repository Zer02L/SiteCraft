package server_test

import (
	"bytes"
	"context"
	"encoding/csv"
	"image"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"sitecraft/internal/db"
	"sitecraft/internal/models"
	"sitecraft/internal/server"
)

func loginAsAdminWithCSRF(t *testing.T, srv *server.Server, password string) ([]*http.Cookie, *http.Cookie, string) {
	t.Helper()
	csrfCookie, csrfToken := fetchCSRF(t, srv)
	form := url.Values{}
	form.Set("password", password)
	form.Set("csrf_token", csrfToken)
	req := httptest.NewRequest(http.MethodPost, "/admin/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "http://"+req.Host)
	req.AddCookie(csrfCookie)
	rr := httptest.NewRecorder()
	srv.Router.ServeHTTP(rr, req)
	if rr.Code != http.StatusSeeOther || rr.Header().Get("Location") != "/admin" {
		t.Fatalf("expected redirect to /admin after login, got %d loc=%q", rr.Code, rr.Header().Get("Location"))
	}
	return rr.Result().Cookies(), csrfCookie, csrfToken
}

func TestMCPAndAgentAPI_RequiresBearerAuth(t *testing.T) {
	srv, conn := setupTestServer(t)
	defer conn.Close()

	// Ensure no ambient MCP token leaks into the test
	t.Setenv("SITECRAFT_MCP_TOKEN", "")
	t.Setenv("SITECRAFT_MCP_TOKEN_HASH", "")

	endpoints := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/api/v1/mcp", ""},
		{http.MethodPost, "/api/v1/mcp", `{"jsonrpc":"2.0","id":1,"method":"ping"}`},
		{http.MethodPost, "/api/v1/mcp/message", `{"jsonrpc":"2.0","id":1,"method":"ping"}`},
		{http.MethodGet, "/api/v1/agent/openapi.json", ""},
		{http.MethodGet, "/api/v1/agent/info", ""},
		{http.MethodGet, "/api/v1/agent/articles", ""},
		{http.MethodPost, "/api/v1/agent/articles", `{"title":"T","content":"C"}`},
		{http.MethodPost, "/api/v1/agent/seo/generate", `{"text":"sample"}`},
	}

	// 1. Fail-closed without configured token
	for _, ep := range endpoints {
		req := httptest.NewRequest(ep.method, ep.path, strings.NewReader(ep.body))
		rr := httptest.NewRecorder()
		srv.Router.ServeHTTP(rr, req)
		if rr.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without token: expected 401, got %d", ep.method, ep.path, rr.Code)
		}
		if !strings.HasPrefix(rr.Header().Get("WWW-Authenticate"), "Bearer") {
			t.Errorf("%s %s: expected Bearer WWW-Authenticate header", ep.method, ep.path)
		}
	}

	// 2. Configured raw token via SITECRAFT_MCP_TOKEN
	const rawToken = "bearer-test-token-alpha"
	t.Setenv("SITECRAFT_MCP_TOKEN", rawToken)

	// Wrong token rejected
	wrongReq := httptest.NewRequest(http.MethodGet, "/api/v1/agent/info", nil)
	wrongReq.Header.Set("Authorization", "Bearer wrong-token")
	wrongRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(wrongRR, wrongReq)
	if wrongRR.Code != http.StatusUnauthorized {
		t.Errorf("wrong token: expected 401, got %d", wrongRR.Code)
	}

	// Valid token accepted on Agent API & MCP POST & SSE
	okReq := httptest.NewRequest(http.MethodGet, "/api/v1/agent/info", nil)
	okReq.Header.Set("Authorization", "Bearer "+rawToken)
	okRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(okRR, okReq)
	if okRR.Code != http.StatusOK {
		t.Fatalf("valid token on /api/v1/agent/info: expected 200, got %d", okRR.Code)
	}

	sseCtx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	sseReq := httptest.NewRequest(http.MethodGet, "/api/v1/mcp", nil).WithContext(sseCtx)
	sseReq.Header.Set("Authorization", "Bearer "+rawToken)
	sseRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(sseRR, sseReq)
	if sseRR.Code != http.StatusOK {
		t.Fatalf("valid token on GET /api/v1/mcp: expected 200, got %d", sseRR.Code)
	}

	// 3. Configured SHA-256 hash via SITECRAFT_MCP_TOKEN_HASH
	t.Setenv("SITECRAFT_MCP_TOKEN", "")
	const hashedRaw = "hashed-token-beta"
	t.Setenv("SITECRAFT_MCP_TOKEN_HASH", server.HashBearerToken(hashedRaw))

	hashReq := httptest.NewRequest(http.MethodGet, "/api/v1/agent/articles", nil)
	hashReq.Header.Set("Authorization", "Bearer "+hashedRaw)
	hashRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(hashRR, hashReq)
	if hashRR.Code != http.StatusOK {
		t.Fatalf("valid hashed token: expected 200, got %d", hashRR.Code)
	}
}

func TestBlogPost_DraftHiddenFromPublicAndXSSStripped(t *testing.T) {
	srv, conn := setupTestServer(t)
	defer conn.Close()

	ctx := context.Background()
	settings, _ := srv.Repo.GetSiteSettings(ctx)
	settings.EnableBlog = true
	if err := srv.Repo.UpsertSiteSettings(ctx, settings); err != nil {
		t.Fatalf("UpsertSiteSettings: %v", err)
	}

	draft := models.ArticleItem{
		ID:          "draft-xss-1",
		Title:       "Draft Article",
		Slug:        "draft-xss-article",
		Content:     `<p>Safe intro</p><script>alert("xss")</script><img src="https://example.com/a.jpg" onerror="alert(1)"/>`,
		IsPublished: false,
	}
	if err := srv.Repo.SaveArticle(ctx, draft); err != nil {
		t.Fatalf("SaveArticle: %v", err)
	}

	saved, err := srv.Repo.GetArticleByID(ctx, draft.ID)
	if err != nil {
		t.Fatalf("GetArticleByID: %v", err)
	}
	if strings.Contains(saved.Content, "<script") || strings.Contains(saved.Content, "onerror") {
		t.Fatalf("SaveArticle stored unsanitized XSS: %s", saved.Content)
	}
	if !strings.Contains(saved.Content, "Safe intro") {
		t.Fatalf("SaveArticle stripped safe text: %s", saved.Content)
	}

	// Unauthenticated user gets 404 on draft
	pubReq := httptest.NewRequest(http.MethodGet, "/blog/"+draft.Slug, nil)
	pubRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(pubRR, pubReq)
	if pubRR.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for draft without admin session, got %d", pubRR.Code)
	}

	// Admin session can preview draft with non-cacheable headers
	cookies, _, _ := loginAsAdminWithCSRF(t, srv, "admin123")
	adminReq := httptest.NewRequest(http.MethodGet, "/blog/"+draft.Slug, nil)
	for _, c := range cookies {
		adminReq.AddCookie(c)
	}
	adminRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(adminRR, adminReq)
	if adminRR.Code != http.StatusOK {
		t.Fatalf("expected 200 for draft with admin session, got %d", adminRR.Code)
	}
	if cc := adminRR.Header().Get("Cache-Control"); !strings.Contains(cc, "no-store") {
		t.Errorf("expected no-store Cache-Control on draft preview, got %q", cc)
	}

	// Defense-in-depth: raw XSS directly in DB must still be stripped by BlogPost template/handler
	_, err = srv.Queries.CreateArticle(ctx, db.CreateArticleParams{
		ID:          "raw-db-xss",
		Title:       "Raw DB Article",
		Slug:        "raw-db-xss",
		Content:     `<p>DirectDB</p><script>alert('direct')</script>`,
		IsPublished: 1,
	})
	if err != nil {
		t.Fatalf("CreateArticle: %v", err)
	}
	rawReq := httptest.NewRequest(http.MethodGet, "/blog/raw-db-xss", nil)
	rawRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(rawRR, rawReq)
	if rawRR.Code != http.StatusOK {
		t.Fatalf("expected 200 for published article, got %d", rawRR.Code)
	}
	body := rawRR.Body.String()
	if strings.Contains(body, "alert('direct')") {
		t.Errorf("raw DB script payload rendered into BlogPost HTML")
	}
	if !strings.Contains(body, "DirectDB") {
		t.Errorf("safe DB article content missing from BlogPost HTML")
	}
}

func TestAdminCSRF_BlocksMissingTokenAndAllowsValidToken(t *testing.T) {
	srv, conn := setupTestServer(t)
	defer conn.Close()

	// POST /admin/login without CSRF token -> 400
	loginReq := httptest.NewRequest(http.MethodPost, "/admin/login", strings.NewReader("password=admin123"))
	loginReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	loginReq.Header.Set("Origin", "http://"+loginReq.Host)
	loginRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(loginRR, loginReq)
	if loginRR.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for POST /admin/login without CSRF, got %d", loginRR.Code)
	}

	// Log in with valid CSRF
	cookies, csrfCookie, csrfToken := loginAsAdminWithCSRF(t, srv, "admin123")

	// Authenticated POST /admin/settings without CSRF -> 400
	noCSRFReq := httptest.NewRequest(http.MethodPost, "/admin/settings", strings.NewReader("site_name=Test"))
	noCSRFReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	noCSRFReq.Header.Set("Origin", "http://"+noCSRFReq.Host)
	for _, c := range cookies {
		noCSRFReq.AddCookie(c)
	}
	noCSRFRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(noCSRFRR, noCSRFReq)
	if noCSRFRR.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for POST /admin/settings without CSRF, got %d", noCSRFRR.Code)
	}

	// Authenticated POST /admin/settings with CSRF -> 200
	okReq := httptest.NewRequest(http.MethodPost, "/admin/settings", strings.NewReader("site_name=Test"))
	okReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, c := range cookies {
		okReq.AddCookie(c)
	}
	attachCSRF(okReq, csrfCookie, csrfToken)
	okRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(okRR, okReq)
	if okRR.Code != http.StatusOK {
		t.Fatalf("expected 200 for POST /admin/settings with CSRF, got %d", okRR.Code)
	}
}

func TestAdminLogout_PostOnly(t *testing.T) {
	srv, conn := setupTestServer(t)
	defer conn.Close()

	cookies, csrfCookie, csrfToken := loginAsAdminWithCSRF(t, srv, "admin123")

	for _, path := range []string{"/admin/logout", "/client/logout"} {
		getReq := httptest.NewRequest(http.MethodGet, path, nil)
		for _, c := range cookies {
			getReq.AddCookie(c)
		}
		getRR := httptest.NewRecorder()
		srv.Router.ServeHTTP(getRR, getReq)
		if getRR.Code != http.StatusMethodNotAllowed {
			t.Errorf("GET %s: expected 405 Method Not Allowed, got %d", path, getRR.Code)
		}
	}

	// Session must still be active after rejected GET logout
	dashReq := httptest.NewRequest(http.MethodGet, "/admin", nil)
	for _, c := range cookies {
		dashReq.AddCookie(c)
	}
	dashRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(dashRR, dashReq)
	if dashRR.Code != http.StatusOK {
		t.Fatalf("expected session to remain active after GET logout, got %d", dashRR.Code)
	}

	// POST /admin/logout without CSRF -> 400
	badPost := httptest.NewRequest(http.MethodPost, "/admin/logout", nil)
	badPost.Header.Set("Origin", "http://"+badPost.Host)
	for _, c := range cookies {
		badPost.AddCookie(c)
	}
	badPostRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(badPostRR, badPost)
	if badPostRR.Code != http.StatusBadRequest {
		t.Fatalf("POST /admin/logout without CSRF: expected 400, got %d", badPostRR.Code)
	}

	// POST /admin/logout with CSRF -> 303 and invalidates session
	postReq := httptest.NewRequest(http.MethodPost, "/admin/logout", nil)
	for _, c := range cookies {
		postReq.AddCookie(c)
	}
	attachCSRF(postReq, csrfCookie, csrfToken)
	postRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(postRR, postReq)
	if postRR.Code != http.StatusSeeOther || postRR.Header().Get("Location") != "/admin/login" {
		t.Fatalf("POST /admin/logout: expected 303 to /admin/login, got %d loc=%q", postRR.Code, postRR.Header().Get("Location"))
	}

	afterCookies := postRR.Result().Cookies()
	afterReq := httptest.NewRequest(http.MethodGet, "/admin", nil)
	for _, c := range afterCookies {
		afterReq.AddCookie(c)
	}
	afterRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(afterRR, afterReq)
	if afterRR.Code != http.StatusSeeOther {
		t.Fatalf("expected 303 after logout, got %d", afterRR.Code)
	}
}

func TestAdminChangePassword_RequiresCurrentPassword(t *testing.T) {
	srv, conn := setupTestServer(t)
	defer conn.Close()

	cookies, csrfCookie, csrfToken := loginAsAdminWithCSRF(t, srv, "admin123")

	sendChange := func(current, next, confirm string) *httptest.ResponseRecorder {
		form := url.Values{}
		form.Set("current_password", current)
		form.Set("new_password", next)
		form.Set("confirm_password", confirm)
		req := httptest.NewRequest(http.MethodPost, "/admin/security/password", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		for _, c := range cookies {
			req.AddCookie(c)
		}
		attachCSRF(req, csrfCookie, csrfToken)
		rr := httptest.NewRecorder()
		srv.Router.ServeHTTP(rr, req)
		return rr
	}

	// 1. Empty current_password must be rejected
	emptyRR := sendChange("", "NewStrongPass123", "NewStrongPass123")
	if emptyRR.Code != http.StatusOK || !strings.Contains(emptyRR.Body.String(), "Введите текущий пароль") {
		t.Fatalf("expected missing current_password rejection, got %d: %s", emptyRR.Code, emptyRR.Body.String())
	}

	// 2. Wrong current_password must be rejected
	wrongRR := sendChange("wrong-pass", "NewStrongPass123", "NewStrongPass123")
	if wrongRR.Code != http.StatusOK || !strings.Contains(wrongRR.Body.String(), "неверно") {
		t.Fatalf("expected wrong current_password rejection, got %d: %s", wrongRR.Code, wrongRR.Body.String())
	}

	// 3. Mismatched confirm_password (even empty) must be rejected
	mismatchRR := sendChange("admin123", "NewStrongPass123", "")
	if mismatchRR.Code != http.StatusOK || !strings.Contains(mismatchRR.Body.String(), "не совпадают") {
		t.Fatalf("expected confirm_password mismatch rejection, got %d: %s", mismatchRR.Code, mismatchRR.Body.String())
	}

	// 4. Valid current_password updates password
	okRR := sendChange("admin123", "NewStrongPass123", "NewStrongPass123")
	if okRR.Code != http.StatusOK || !strings.Contains(okRR.Body.String(), "успешно обновлён") {
		t.Fatalf("expected password update success, got %d: %s", okRR.Code, okRR.Body.String())
	}

	// New password works, old password no longer works
	loginAsAdminWithCSRF(t, srv, "NewStrongPass123")

	csrfC2, csrfT2 := fetchCSRF(t, srv)
	oldForm := url.Values{"password": {"admin123"}, "csrf_token": {csrfT2}}
	oldReq := httptest.NewRequest(http.MethodPost, "/admin/login", strings.NewReader(oldForm.Encode()))
	oldReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	oldReq.Header.Set("Origin", "http://"+oldReq.Host)
	oldReq.AddCookie(csrfC2)
	oldRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(oldRR, oldReq)
	if oldRR.Header().Get("Location") != "/admin/login" {
		t.Errorf("expected old password to be rejected after change, got loc=%q", oldRR.Header().Get("Location"))
	}
}

func TestAdminLogin_NoDefaultPasswordsInProduction(t *testing.T) {
	t.Setenv("APP_ENV", "production")
	t.Setenv("COOKIE_SECURE", "false")
	t.Setenv("ADMIN_PASSWORD", "")

	srv, conn := setupTestServer(t)
	defer conn.Close()

	csrfCookie, csrfToken := fetchCSRF(t, srv)

	for _, weak := range []string{"admin", "sitecraft", "admin123"} {
		form := url.Values{"password": {weak}, "csrf_token": {csrfToken}}
		req := httptest.NewRequest(http.MethodPost, "/admin/login", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Origin", "http://"+req.Host)
		req.AddCookie(csrfCookie)
		rr := httptest.NewRecorder()
		srv.Router.ServeHTTP(rr, req)
		if rr.Header().Get("Location") != "/admin/login" {
			t.Errorf("production mode allowed weak default password %q (loc=%q)", weak, rr.Header().Get("Location"))
		}
	}

	// When ADMIN_PASSWORD is provided in production, it succeeds while defaults remain blocked.
	t.Setenv("ADMIN_PASSWORD", "ProdSecretPass!2026")
	loginAsAdminWithCSRF(t, srv, "ProdSecretPass!2026")
}

func TestRateLimiting_LoginAndPublicForms(t *testing.T) {
	srv, conn := setupTestServer(t)
	defer conn.Close()

	csrfCookie, csrfToken := fetchCSRF(t, srv)

	// 5 failed login attempts allowed; 6th rate-limited with 429
	for i := 0; i < 6; i++ {
		form := url.Values{"password": {"bad-pass"}, "csrf_token": {csrfToken}}
		req := httptest.NewRequest(http.MethodPost, "/admin/login", strings.NewReader(form.Encode()))
		req.RemoteAddr = "198.51.100.10:1234"
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Origin", "http://"+req.Host)
		req.AddCookie(csrfCookie)
		rr := httptest.NewRecorder()
		srv.Router.ServeHTTP(rr, req)

		if i < 5 {
			if rr.Code != http.StatusSeeOther {
				t.Fatalf("attempt %d: expected 303, got %d", i+1, rr.Code)
			}
		} else {
			if rr.Code != http.StatusTooManyRequests {
				t.Fatalf("attempt %d: expected 429, got %d", i+1, rr.Code)
			}
			if rr.Header().Get("Retry-After") == "" {
				t.Errorf("expected Retry-After header on 429 response")
			}
		}
	}

	// 10 public lead requests allowed; 11th rate-limited with 429
	for i := 0; i < 11; i++ {
		form := url.Values{"name": {"Иван"}, "phone": {"+79991112233"}}
		req := httptest.NewRequest(http.MethodPost, "/api/leads", strings.NewReader(form.Encode()))
		req.RemoteAddr = "198.51.100.20:5555"
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("HX-Request", "true")
		rr := httptest.NewRecorder()
		srv.Router.ServeHTTP(rr, req)

		if i < 10 {
			if rr.Code != http.StatusOK {
				t.Fatalf("lead %d: expected 200, got %d", i+1, rr.Code)
			}
		} else if rr.Code != http.StatusTooManyRequests {
			t.Fatalf("lead %d: expected 429, got %d", i+1, rr.Code)
		}
	}
}

func TestHandleSetLang_BlocksOpenRedirect(t *testing.T) {
	srv, conn := setupTestServer(t)
	defer conn.Close()

	cases := []struct {
		name     string
		host     string
		referer  string
		expected string
	}{
		{"external_https", "example.com", "https://evil.com/phish", "/"},
		{"scheme_relative", "example.com", "//evil.com/path", "/"},
		{"backslash_bypass", "example.com", `/\evil.com`, "/"},
		{"javascript_scheme", "example.com", "javascript:alert(1)", "/"},
		{"same_host_https", "example.com", "https://example.com/blog/post?x=1", "/blog/post?x=1"},
		{"relative_path", "example.com", "/shop?a=1", "/shop?a=1"},
		{"empty_referer", "example.com", "", "/"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/lang/en", nil)
			req.Host = tc.host
			if tc.referer != "" {
				req.Header.Set("Referer", tc.referer)
			}
			rr := httptest.NewRecorder()
			srv.Router.ServeHTTP(rr, req)
			if rr.Code != http.StatusSeeOther {
				t.Fatalf("expected 303, got %d", rr.Code)
			}
			if loc := rr.Header().Get("Location"); loc != tc.expected {
				t.Errorf("Referer %q -> Location %q, want %q", tc.referer, loc, tc.expected)
			}
		})
	}
}

func TestAdminExportLeadsCSV_EscapesFormulasAndQuotes(t *testing.T) {
	srv, conn := setupTestServer(t)
	defer conn.Close()

	ctx := context.Background()
	_, err := srv.Repo.CreateLead(ctx, models.Lead{
		Name:        `=CMD|'/C calc'!A0`,
		Phone:       `+1234567890`,
		Email:       `user@example.com`,
		Source:      `-2+3, "quoted"`,
		BookingDate: `@SUM(1,2)`,
		Status:      "новая",
	})
	if err != nil {
		t.Fatalf("CreateLead: %v", err)
	}

	cookies, _, _ := loginAsAdminWithCSRF(t, srv, "admin123")
	req := httptest.NewRequest(http.MethodGet, "/admin/export/leads.csv", nil)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rr := httptest.NewRecorder()
	srv.Router.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rr.Code)
	}
	if rr.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("expected X-Content-Type-Options: nosniff")
	}

	records, err := csv.NewReader(bytes.NewReader(rr.Body.Bytes())).ReadAll()
	if err != nil {
		t.Fatalf("invalid RFC 4180 CSV output: %v\n%s", err, rr.Body.String())
	}
	if len(records) != 2 {
		t.Fatalf("expected header + 1 row, got %d rows", len(records))
	}
	row := records[1]
	if row[1] != `'=CMD|'/C calc'!A0` {
		t.Errorf("expected escaped = formula in Name, got %q", row[1])
	}
	if row[2] != `'+1234567890` {
		t.Errorf("expected escaped + formula in Phone, got %q", row[2])
	}
	if row[4] != `'-2+3, "quoted"` {
		t.Errorf("expected escaped - formula and preserved quotes in Source, got %q", row[4])
	}
	if row[5] != `'@SUM(1,2)` {
		t.Errorf("expected escaped @ formula in BookingDate, got %q", row[5])
	}
}

func TestHTTPServerTimeoutsAndMaxBodySize(t *testing.T) {
	srv, conn := setupTestServer(t)
	defer conn.Close()

	hs := srv.NewHTTPServer(":0")
	if hs.ReadHeaderTimeout <= 0 || hs.IdleTimeout <= 0 {
		t.Errorf("expected positive ReadHeaderTimeout and IdleTimeout, got header=%v idle=%v", hs.ReadHeaderTimeout, hs.IdleTimeout)
	}
	if hs.WriteTimeout != 0 || hs.ReadTimeout != 0 {
		t.Errorf("expected zero WriteTimeout/ReadTimeout to keep SSE streams alive, got write=%v read=%v", hs.WriteTimeout, hs.ReadTimeout)
	}

	// Over 1MB POST to public form must fail with 413 Request Entity Too Large
	oversized := "name=Test&phone=123456&source=" + strings.Repeat("a", (1<<20)+4096)
	req := httptest.NewRequest(http.MethodPost, "/api/leads", strings.NewReader(oversized))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rr := httptest.NewRecorder()
	srv.Router.ServeHTTP(rr, req)
	if rr.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 for >1MB POST /api/leads, got %d", rr.Code)
	}
}

func TestPublicForms_HoneypotAndValidation(t *testing.T) {
	srv, conn := setupTestServer(t)
	defer conn.Close()

	ctx := context.Background()

	// 1. Honeypot on leads returns 200 silently without saving
	hpLead := url.Values{
		"name":                {"Bot Name"},
		"phone":               {"+79990001122"},
		"company_website_url": {"https://spam.example"},
	}
	req1 := httptest.NewRequest(http.MethodPost, "/api/leads", strings.NewReader(hpLead.Encode()))
	req1.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rr1 := httptest.NewRecorder()
	srv.Router.ServeHTTP(rr1, req1)
	if rr1.Code != http.StatusOK {
		t.Fatalf("honeypot lead: expected silent 200, got %d", rr1.Code)
	}

	// 2. Honeypot on careers returns 200 silently without saving
	hpCareer := url.Values{
		"name":                {"Bot Career"},
		"phone":               {"+79990001122"},
		"company_website_url": {"https://spam.example"},
	}
	req2 := httptest.NewRequest(http.MethodPost, "/api/careers/apply", strings.NewReader(hpCareer.Encode()))
	req2.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rr2 := httptest.NewRecorder()
	srv.Router.ServeHTTP(rr2, req2)
	if rr2.Code != http.StatusOK {
		t.Fatalf("honeypot career: expected silent 200, got %d", rr2.Code)
	}

	// 3. Honeypot on reviews returns 200 silently without saving
	hpRev := url.Values{
		"author_name":         {"Bot Reviewer"},
		"comment":             {"Spam comment text here"},
		"website_company_url": {"https://spam.example"},
	}
	req3 := httptest.NewRequest(http.MethodPost, "/api/reviews", strings.NewReader(hpRev.Encode()))
	req3.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rr3 := httptest.NewRecorder()
	srv.Router.ServeHTTP(rr3, req3)
	if rr3.Code != http.StatusOK {
		t.Fatalf("honeypot review: expected silent 200, got %d", rr3.Code)
	}

	// 4. Overlong / invalid fields return 422 without saving
	longLead := url.Values{
		"name":  {strings.Repeat("А", 121)},
		"phone": {"+79990001122"},
	}
	req4 := httptest.NewRequest(http.MethodPost, "/api/leads", strings.NewReader(longLead.Encode()))
	req4.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rr4 := httptest.NewRecorder()
	srv.Router.ServeHTTP(rr4, req4)
	if rr4.Code != http.StatusUnprocessableEntity {
		t.Fatalf("overlong lead name: expected 422, got %d", rr4.Code)
	}

	longReview := url.Values{
		"author_name": {"Иван"},
		"comment":     {strings.Repeat("Б", 2001)},
	}
	req5 := httptest.NewRequest(http.MethodPost, "/api/reviews", strings.NewReader(longReview.Encode()))
	req5.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rr5 := httptest.NewRecorder()
	srv.Router.ServeHTTP(rr5, req5)
	if rr5.Code != http.StatusUnprocessableEntity {
		t.Fatalf("overlong review comment: expected 422, got %d", rr5.Code)
	}

	badCareer := url.Values{
		"name":        {"Мария"},
		"phone":       {"+79990001122"},
		"resume_link": {"javascript:alert(1)"},
	}
	req6 := httptest.NewRequest(http.MethodPost, "/api/careers/apply", strings.NewReader(badCareer.Encode()))
	req6.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rr6 := httptest.NewRecorder()
	srv.Router.ServeHTTP(rr6, req6)
	if rr6.Code != http.StatusUnprocessableEntity {
		t.Fatalf("javascript resume_link: expected 422, got %d", rr6.Code)
	}

	leads, _ := srv.Repo.GetLeads(ctx)
	if len(leads) != 0 {
		t.Errorf("expected 0 leads persisted from honeypot/invalid submissions, got %d", len(leads))
	}
	reviews, _ := srv.Repo.GetReviews(ctx)
	if len(reviews) != 0 {
		t.Errorf("expected 0 reviews persisted from honeypot/invalid submissions, got %d", len(reviews))
	}
}

// Keep image import referenced cleanly if needed in future test extensions.
var _ = image.Rect

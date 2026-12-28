package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sitecraft/internal/db"
	"sitecraft/internal/exporter"
	"sitecraft/internal/models"
	"sitecraft/internal/modules"
)

func TestSecurityHeadersMiddleware(t *testing.T) {
	srv, conn := setupTestServer(t)
	defer conn.Close()

	// HTTP response: baseline headers present, HSTS absent
	httpReq := httptest.NewRequest(http.MethodGet, "/", nil)
	httpRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(httpRR, httpReq)

	if got := httpRR.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q, want nosniff", got)
	}
	if got := httpRR.Header().Get("X-Frame-Options"); got != "SAMEORIGIN" {
		t.Errorf("X-Frame-Options = %q, want SAMEORIGIN", got)
	}
	if got := httpRR.Header().Get("Referrer-Policy"); got != "strict-origin-when-cross-origin" {
		t.Errorf("Referrer-Policy = %q, want strict-origin-when-cross-origin", got)
	}
	if got := httpRR.Header().Get("Permissions-Policy"); !strings.Contains(got, "camera=()") {
		t.Errorf("Permissions-Policy = %q, expected camera=()", got)
	}
	if got := httpRR.Header().Get("Strict-Transport-Security"); got != "" {
		t.Errorf("expected no HSTS on plain HTTP, got %q", got)
	}

	// HTTPS response from trusted proxy peer: HSTS set
	httpsReq := httptest.NewRequest(http.MethodGet, "/", nil)
	httpsReq.RemoteAddr = "127.0.0.1:1234"
	httpsReq.Header.Set("X-Forwarded-Proto", "https")
	httpsRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(httpsRR, httpsReq)

	if got := httpsRR.Header().Get("Strict-Transport-Security"); !strings.Contains(got, "max-age=31536000") {
		t.Errorf("expected HSTS on HTTPS from trusted proxy, got %q", got)
	}

	// Spoofed X-Forwarded-Proto from untrusted public peer must be stripped (no HSTS)
	spoofHTTPS := httptest.NewRequest(http.MethodGet, "/", nil)
	spoofHTTPS.RemoteAddr = "198.51.100.1:1234"
	spoofHTTPS.Header.Set("X-Forwarded-Proto", "https")
	spoofRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(spoofRR, spoofHTTPS)

	if got := spoofRR.Header().Get("Strict-Transport-Security"); got != "" {
		t.Errorf("expected spoofed X-Forwarded-Proto from public IP to be stripped (no HSTS), got %q", got)
	}
}

func TestHandleHealth_HidesRawDBError(t *testing.T) {
	srv, conn := setupTestServer(t)
	_ = conn.Close()

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rr := httptest.NewRecorder()
	srv.Router.ServeHTTP(rr, req)

	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when DB closed, got %d", rr.Code)
	}
	body := rr.Body.String()
	if strings.Contains(body, `"error":`) || strings.Contains(body, "database is closed") {
		t.Errorf("health check leaked raw DB error: %s", body)
	}
}

func TestAdminSaveSettings_ValidatesYandexMetrikaID(t *testing.T) {
	srv, conn := setupTestServer(t)
	defer conn.Close()

	cookies, csrfCookie, csrfToken := loginAsAdminWithCSRF(t, srv, "admin123")

	badForm := url.Values{"yandex_metrika_id": {"123);alert(1)//"}}
	badReq := httptest.NewRequest(http.MethodPost, "/admin/settings", strings.NewReader(badForm.Encode()))
	badReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, c := range cookies {
		badReq.AddCookie(c)
	}
	attachCSRF(badReq, csrfCookie, csrfToken)
	badRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(badRR, badReq)
	if badRR.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for invalid yandex_metrika_id, got %d", badRR.Code)
	}

	okForm := url.Values{"yandex_metrika_id": {"98765432"}}
	okReq := httptest.NewRequest(http.MethodPost, "/admin/settings", strings.NewReader(okForm.Encode()))
	okReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, c := range cookies {
		okReq.AddCookie(c)
	}
	attachCSRF(okReq, csrfCookie, csrfToken)
	okRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(okRR, okReq)
	if okRR.Code != http.StatusOK {
		t.Fatalf("expected 200 for numeric yandex_metrika_id, got %d", okRR.Code)
	}
}

func TestAdminCreateRedirect_ValidatesTargetURL(t *testing.T) {
	srv, conn := setupTestServer(t)
	defer conn.Close()

	cookies, csrfCookie, csrfToken := loginAsAdminWithCSRF(t, srv, "admin123")

	postRedirect := func(src, dst string) {
		form := url.Values{"source_path": {src}, "target_path": {dst}, "status_code": {"301"}}
		req := httptest.NewRequest(http.MethodPost, "/admin/redirects/new", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		for _, c := range cookies {
			req.AddCookie(c)
		}
		attachCSRF(req, csrfCookie, csrfToken)
		rr := httptest.NewRecorder()
		srv.Router.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("redirect %s -> %s: got HTTP %d", src, dst, rr.Code)
		}
	}

	postRedirect("/bad-js", "javascript:alert(1)")
	postRedirect("/bad-proto-rel", "//evil.example/phish")
	postRedirect("/good-rel", "/new-page")
	postRedirect("/good-abs", "https://example.com/landing")

	rules, err := srv.Repo.ListRedirects(context.Background())
	if err != nil {
		t.Fatalf("ListRedirects: %v", err)
	}
	if len(rules) != 2 {
		t.Fatalf("expected only 2 valid redirects stored, got %d: %+v", len(rules), rules)
	}
}

func TestRateLimiting_CommerceAndChatEndpoints(t *testing.T) {
	srv, conn := setupTestServer(t)
	defer conn.Close()

	paths := []string{
		"/api/cart/checkout",
		"/api/cart/validate-coupon",
		"/api/payment/create",
		"/api/chat/send",
	}

	for idx, path := range paths {
		ip := "203.0.113." + string(rune('1'+idx)) + "0:4321"
		var lastCode int
		for i := 0; i < 11; i++ {
			req := httptest.NewRequest(http.MethodPost, path, strings.NewReader("code=TEST"))
			req.RemoteAddr = ip
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			rr := httptest.NewRecorder()
			srv.Router.ServeHTTP(rr, req)
			lastCode = rr.Code
		}
		if lastCode != http.StatusTooManyRequests {
			t.Errorf("%s: expected 429 on 11th request, got %d", path, lastCode)
		}
	}
}

func TestCheckoutAndPayment_ServerAuthoritativePrices(t *testing.T) {
	srv, conn := setupTestServer(t)
	defer conn.Close()
	ctx := context.Background()

	// Unknown item ID in checkout must be rejected with 422
	badCart, _ := json.Marshal([]models.CartItem{{ID: "nonexistent-item", Title: "Fake", Price: 1, Qty: 1}})
	badForm := url.Values{
		"name":         {"Иван Петров"},
		"phone":        {"+79991112233"},
		"cart_payload": {string(badCart)},
	}
	badReq := httptest.NewRequest(http.MethodPost, "/api/cart/checkout", strings.NewReader(badForm.Encode()))
	badReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	badRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(badRR, badReq)
	if badRR.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for unknown checkout item, got %d: %s", badRR.Code, badRR.Body.String())
	}

	// Valid service created in DB -> 10-char ORD- code and server-side price in HandleCreatePayment
	if _, err := srv.Queries.CreateService(ctx, db.CreateServiceParams{
		ID:         "svc-sec-1",
		Title:      "Аудит",
		Price:      "3500",
		StockCount: -1,
		Active:     1,
	}); err != nil {
		t.Fatalf("CreateService: %v", err)
	}
	okCart, _ := json.Marshal([]models.CartItem{{ID: "svc-sec-1", Title: "Fake", Price: 1, Qty: 1}})
	okForm := url.Values{
		"name":         {"Иван Петров"},
		"phone":        {"+79991112233"},
		"cart_payload": {string(okCart)},
	}
	okReq := httptest.NewRequest(http.MethodPost, "/api/cart/checkout", strings.NewReader(okForm.Encode()))
	okReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	okRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(okRR, okReq)
	if okRR.Code != http.StatusOK {
		t.Fatalf("checkout valid service failed: %d %s", okRR.Code, okRR.Body.String())
	}
	orders, _ := srv.Queries.ListOrders(ctx)
	if len(orders) != 1 || len(orders[0].OrderCode) != len("ORD-")+10 || orders[0].TotalAmount != 3500 {
		t.Fatalf("expected 1 order with 10-char code and total 3500, got %+v", orders)
	}

	prov := &staticPaymentProvider{status: "pending"}
	srv.SetPaymentProviderFactory(func(models.SiteSettings) modules.PaymentProvider { return prov })

	payBad := url.Values{"service_id": {"unknown-svc"}, "amount": {"100"}}
	payBadReq := httptest.NewRequest(http.MethodPost, "/api/payment/create", strings.NewReader(payBad.Encode()))
	payBadReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	payBadRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(payBadRR, payBadReq)
	if payBadRR.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown service_id payment, got %d", payBadRR.Code)
	}

	payForm := url.Values{"service_id": {"svc-sec-1"}, "amount": {"1"}}
	payReq := httptest.NewRequest(http.MethodPost, "/api/payment/create", strings.NewReader(payForm.Encode()))
	payReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	payRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(payRR, payReq)
	if payRR.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid service_id payment, got %d: %s", payRR.Code, payRR.Body.String())
	}
	prov.mu.Lock()
	gotAmt := prov.requests[0].Amount
	prov.mu.Unlock()
	if gotAmt != 3500 {
		t.Errorf("expected server-side service price 3500, got %.2f", gotAmt)
	}
}

func TestTrackerAndInvoice_MaskPIIForGuests(t *testing.T) {
	srv, conn := setupTestServer(t)
	defer conn.Close()
	ctx := context.Background()

	_, err := srv.Queries.CreateOrder(ctx, db.CreateOrderParams{
		ID:           "ord-pii-1",
		OrderCode:    "ORD-PII1234567",
		ClientName:   "Александр Смирнов",
		ClientPhone:  "+79995554433",
		ItemTitle:    "Консультация",
		CurrentStage: "received",
		TotalAmount:  5000,
		Notes:        "Домашний адрес: ул. Секретная 10",
	})
	if err != nil {
		t.Fatalf("CreateOrder: %v", err)
	}

	for _, path := range []string{"/track/ORD-PII1234567", "/invoice/ORD-PII1234567"} {
		rr := httptest.NewRecorder()
		srv.Router.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, path, nil))
		if rr.Code != http.StatusOK {
			t.Fatalf("%s: expected 200, got %d", path, rr.Code)
		}
		body := rr.Body.String()
		if strings.Contains(body, "Смирнов") || strings.Contains(body, "+79995554433") || strings.Contains(body, "Секретная") {
			t.Errorf("%s leaked unmasked guest PII: %s", path, body)
		}
	}

	cookies, _, _ := loginAsAdminWithCSRF(t, srv, "admin123")
	adminReq := httptest.NewRequest(http.MethodGet, "/track/ORD-PII1234567", nil)
	for _, c := range cookies {
		adminReq.AddCookie(c)
	}
	adminRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(adminRR, adminReq)
	if !strings.Contains(adminRR.Body.String(), "Смирнов") {
		t.Errorf("expected admin view to show full client name")
	}
}

func TestChatHistory_IsolatedByHttpOnlyCookie(t *testing.T) {
	srv, conn := setupTestServer(t)
	defer conn.Close()

	// Alice sends a message (gets HttpOnly cookie)
	sendForm := url.Values{"message": {"Секретный вопрос Алисы"}}
	sendReq := httptest.NewRequest(http.MethodPost, "/api/chat/send", strings.NewReader(sendForm.Encode()))
	sendReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	sendRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(sendRR, sendReq)
	if sendRR.Code != http.StatusOK {
		t.Fatalf("chat send failed: %d", sendRR.Code)
	}
	var aliceCookie *http.Cookie
	for _, c := range sendRR.Result().Cookies() {
		if c.Name == "sitecraft_chat_sid" {
			aliceCookie = c
		}
	}
	if aliceCookie == nil || !aliceCookie.HttpOnly {
		t.Fatalf("expected HttpOnly sitecraft_chat_sid cookie")
	}

	// Bob tries reading Alice's history via query param without cookie -> []
	bobRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(bobRR, httptest.NewRequest(http.MethodGet, "/api/chat/history?session_id="+aliceCookie.Value, nil))
	if strings.Contains(bobRR.Body.String(), "Алисы") {
		t.Fatalf("chat history leaked Alice's message via query param: %s", bobRR.Body.String())
	}

	// Alice reads her own history via cookie -> contains message
	aliceReq := httptest.NewRequest(http.MethodGet, "/api/chat/history", nil)
	aliceReq.AddCookie(aliceCookie)
	aliceRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(aliceRR, aliceReq)
	if !strings.Contains(aliceRR.Body.String(), "Алисы") {
		t.Fatalf("expected Alice's history to contain her message, got: %s", aliceRR.Body.String())
	}
}

func TestAdminChangePassword_InvalidatesOtherSessions(t *testing.T) {
	srv, conn := setupTestServer(t)
	defer conn.Close()

	cookiesA, csrfA, tokA := loginAsAdminWithCSRF(t, srv, "admin123")
	cookiesB, _, _ := loginAsAdminWithCSRF(t, srv, "admin123")

	form := url.Values{
		"current_password": {"admin123"},
		"new_password":     {"BrandNewPass!2026"},
		"confirm_password": {"BrandNewPass!2026"},
	}
	req := httptest.NewRequest(http.MethodPost, "/admin/security/password", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, c := range cookiesA {
		req.AddCookie(c)
	}
	attachCSRF(req, csrfA, tokA)
	rr := httptest.NewRecorder()
	srv.Router.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "успешно обновлён") {
		t.Fatalf("password change failed: %d %s", rr.Code, rr.Body.String())
	}

	// Session B must now be rejected (redirected to /admin/login)
	reqB := httptest.NewRequest(http.MethodGet, "/admin", nil)
	for _, c := range cookiesB {
		reqB.AddCookie(c)
	}
	rrB := httptest.NewRecorder()
	srv.Router.ServeHTTP(rrB, reqB)
	if rrB.Code != http.StatusSeeOther || rrB.Header().Get("Location") != "/admin/login" {
		t.Errorf("expected other session B to be invalidated, got %d loc=%q", rrB.Code, rrB.Header().Get("Location"))
	}
}

func TestCrossOriginProtection_AndCSP_AndMapAllowlist_AndRealIP(t *testing.T) {
	srv, conn := setupTestServer(t)
	defer conn.Close()

	// 1. Cross-origin POST /api/leads blocked with 403
	crossReq := httptest.NewRequest(http.MethodPost, "/api/leads", strings.NewReader("name=Bob&phone=+79991112233"))
	crossReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	crossReq.Header.Set("Sec-Fetch-Site", "cross-site")
	crossReq.Header.Set("Origin", "https://evil.example")
	crossRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(crossRR, crossReq)
	if crossRR.Code != http.StatusForbidden {
		t.Errorf("expected 403 for cross-origin POST /api/leads, got %d", crossRR.Code)
	}

	// 2. Webhook bypasses CrossOriginProtection but is rate-limited
	var whLast int
	for i := 0; i < 61; i++ {
		whReq := httptest.NewRequest(http.MethodPost, "/api/payment/webhook", strings.NewReader(`{}`))
		whReq.RemoteAddr = "198.51.100.77:5555"
		whReq.Header.Set("Sec-Fetch-Site", "cross-site")
		whRR := httptest.NewRecorder()
		srv.Router.ServeHTTP(whRR, whReq)
		if i == 0 && whRR.Code == http.StatusForbidden {
			t.Fatalf("webhook must bypass CrossOriginProtection")
		}
		whLast = whRR.Code
	}
	if whLast != http.StatusTooManyRequests {
		t.Errorf("expected 429 on 61st webhook request, got %d", whLast)
	}

	// 3. Enforcing minimal CSP & Report-Only CSP on home page
	homeRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(homeRR, httptest.NewRequest(http.MethodGet, "/", nil))
	if got := homeRR.Header().Get("Content-Security-Policy"); !strings.Contains(got, "frame-ancestors 'self'") || !strings.Contains(got, "object-src 'none'") {
		t.Errorf("unexpected enforcing CSP: %q", got)
	}
	if got := homeRR.Header().Get("Content-Security-Policy-Report-Only"); !strings.Contains(got, "default-src 'self'") {
		t.Errorf("expected Report-Only CSP header, got %q", got)
	}

	// 4. SafeMapIframeURL allowlist
	if got := models.SafeMapIframeURL("https://yandex.ru/map-widget/v1/?um=123"); got == "" {
		t.Errorf("expected valid yandex.ru map iframe URL to pass")
	}
	for _, bad := range []string{"http://yandex.ru/map", "javascript:alert(1)", "https://evil.example/embed"} {
		if got := models.SafeMapIframeURL(bad); got != "" {
			t.Errorf("expected SafeMapIframeURL(%q) to return empty, got %q", bad, got)
		}
	}

	// 5. TrustedProxyRealIP ignores spoofed X-Forwarded-For from public peer
	spoofReq := httptest.NewRequest(http.MethodPost, "/api/leads", strings.NewReader("name=A&phone=1"))
	spoofReq.RemoteAddr = "198.51.100.99:1234"
	spoofReq.Header.Set("X-Forwarded-For", "1.2.3.4")
	spoofReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var lastSpoofCode int
	for i := 0; i < 11; i++ {
		r2 := spoofReq.Clone(context.Background())
		r2.Body = httptest.NewRequest(http.MethodPost, "/api/leads", strings.NewReader("name=A&phone=1")).Body
		r2.Header.Set("X-Forwarded-For", "1.2.3."+string(rune('1'+(i%9))))
		rr := httptest.NewRecorder()
		srv.Router.ServeHTTP(rr, r2)
		lastSpoofCode = rr.Code
	}
	if lastSpoofCode != http.StatusTooManyRequests {
		t.Errorf("expected spoofed X-Forwarded-For from public IP to still hit rate limit (429), got %d", lastSpoofCode)
	}

	// 6. SSG exporter writes _headers file
	outDir := filepath.Join(t.TempDir(), "dist")
	if err := exporter.ExportStaticSite(srv.Repo, outDir); err != nil {
		t.Fatalf("ExportStaticSite: %v", err)
	}
	hdrBytes, err := os.ReadFile(filepath.Join(outDir, "_headers"))
	if err != nil || !strings.Contains(string(hdrBytes), "X-Content-Type-Options: nosniff") {
		t.Fatalf("expected exported _headers with security headers, err=%v body=%q", err, string(hdrBytes))
	}
}

func TestAgentCreateArticle_NormalizesSlug(t *testing.T) {
	srv, conn := setupTestServer(t)
	defer conn.Close()

	const rawToken = "agent-slug-test-token"
	t.Setenv("SITECRAFT_MCP_TOKEN", rawToken)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/agent/articles", strings.NewReader(`{"title":"Заголовок","slug":"../../Привет Мир! Test","content":"<p>Body</p>"}`))
	req.Header.Set("Authorization", "Bearer "+rawToken)
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	srv.Router.ServeHTTP(rr, req)
	if rr.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created, got %d: %s", rr.Code, rr.Body.String())
	}

	var resp struct {
		Slug string `json:"slug"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.Slug != "privet-mir-test" {
		t.Fatalf("expected normalized slug %q, got %q", "privet-mir-test", resp.Slug)
	}
}

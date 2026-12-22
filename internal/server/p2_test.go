package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"sitecraft/internal/db"
	"sitecraft/internal/models"
	"sitecraft/ui"
)

func hasABCookie(rr *httptest.ResponseRecorder) bool {
	for _, c := range rr.Result().Cookies() {
		if c.Name == "sitecraft_ab" {
			return true
		}
	}
	return false
}

func TestP2_1_ZeroCDN_Defer_AssetHashes_And_ThemePriority(t *testing.T) {
	srv, conn := setupTestServer(t)
	defer conn.Close()

	ctx := context.Background()
	stylesHash := ui.AssetHash("styles.css")
	adminHash := ui.AssetHash("admin.css")
	htmxHash := ui.AssetHash("js/htmx.min.js")
	compatHash := ui.AssetHash("js/hx-alpine-compat.js")
	if len(stylesHash) != 12 || len(adminHash) != 12 || len(htmxHash) != 12 || len(compatHash) != 12 {
		t.Fatalf("expected 12-char asset hashes, got styles=%q admin=%q htmx=%q compat=%q", stylesHash, adminHash, htmxHash, compatHash)
	}

	// 1. Default storefront (EnableTMA=false)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rr := httptest.NewRecorder()
	srv.Router.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET / returned %d", rr.Code)
	}
	body := rr.Body.String()

	if strings.Contains(body, "telegram-web-app.js") {
		t.Errorf("GET / with EnableTMA=false must not include telegram-web-app.js")
	}
	if strings.Contains(body, "preview_live_v2") {
		t.Errorf("GET / must not contain hardcoded ?v=preview_live_v2")
	}
	if !strings.Contains(body, `<script defer src="/assets/js/htmx.min.js?v=`+htmxHash+`"></script>`) {
		t.Errorf("GET / missing deferred content-hashed htmx.min.js")
	}
	if !strings.Contains(body, `<script defer src="/assets/js/hx-alpine-compat.js?v=`+compatHash+`"></script>`) {
		t.Errorf("GET / missing deferred content-hashed hx-alpine-compat.js")
	}
	if !strings.Contains(body, `/assets/styles.css?v=`+stylesHash) {
		t.Errorf("GET / missing content-hashed styles.css?v=%s", stylesHash)
	}
	if !strings.Contains(body, "sitecraft_server_theme") || !strings.Contains(body, "preview=true") {
		t.Errorf("GET / missing server theme priority / preview guard in theme script")
	}

	// 2. Storefront with EnableTMA=true loads Telegram WebApp SDK with defer
	settings, _ := srv.Repo.GetSiteSettings(ctx)
	settings.EnableTMA = true
	if err := srv.Repo.UpsertSiteSettings(ctx, settings); err != nil {
		t.Fatalf("UpsertSiteSettings: %v", err)
	}
	tmaRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(tmaRR, httptest.NewRequest(http.MethodGet, "/", nil))
	tmaBody := tmaRR.Body.String()
	if !strings.Contains(tmaBody, `<script defer src="https://telegram.org/js/telegram-web-app.js"></script>`) {
		t.Errorf("GET / with EnableTMA=true must load telegram-web-app.js with defer")
	}

	// 3. /invoice and /admin/login also emit content-hashed CSS
	invRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(invRR, httptest.NewRequest(http.MethodGet, "/invoice", nil))
	if !strings.Contains(invRR.Body.String(), `/assets/styles.css?v=`+stylesHash) {
		t.Errorf("GET /invoice missing content-hashed styles.css")
	}

	loginRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(loginRR, httptest.NewRequest(http.MethodGet, "/admin/login", nil))
	if !strings.Contains(loginRR.Body.String(), `/assets/admin.css?v=`+adminHash) {
		t.Errorf("GET /admin/login missing content-hashed admin.css")
	}
}

func TestP2_1_ABTestingMiddleware_SkipsStaticAPIHealthAndBots(t *testing.T) {
	srv, conn := setupTestServer(t)
	defer conn.Close()

	skipPaths := []string{
		"/assets/styles.css",
		"/api/health",
		"/health",
		"/sitemap.xml",
		"/admin/login",
	}
	for _, p := range skipPaths {
		req := httptest.NewRequest(http.MethodGet, p, nil)
		req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 Chrome/130.0.0.0 Safari/537.36")
		rr := httptest.NewRecorder()
		srv.Router.ServeHTTP(rr, req)
		if hasABCookie(rr) {
			t.Errorf("GET %s should NOT set sitecraft_ab cookie", p)
		}
	}

	headReq := httptest.NewRequest(http.MethodHead, "/", nil)
	headReq.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64)")
	headRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(headRR, headReq)
	if hasABCookie(headRR) {
		t.Errorf("HEAD / should NOT set sitecraft_ab cookie")
	}

	botUAs := []string{
		"Googlebot/2.1 (+http://www.google.com/bot.html)",
		"Mozilla/5.0 (compatible; YandexBot/3.0; +http://yandex.com/bots)",
		"Mozilla/5.0 (Linux; Android 11; moto g power (2022)) AppleWebKit/537.36 Chrome-Lighthouse",
		"curl/8.5.0",
	}
	for _, ua := range botUAs {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("User-Agent", ua)
		rr := httptest.NewRecorder()
		srv.Router.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("GET / for UA %q returned %d", ua, rr.Code)
		}
		if hasABCookie(rr) {
			t.Errorf("GET / with bot User-Agent %q must NOT set sitecraft_ab cookie", ua)
		}
	}

	browserReq := httptest.NewRequest(http.MethodGet, "/", nil)
	browserReq.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 Chrome/130.0.0.0 Safari/537.36")
	browserRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(browserRR, browserReq)
	if !hasABCookie(browserRR) {
		t.Errorf("expected normal browser GET / to receive sitecraft_ab cookie")
	}
}

func TestP2_3_TemplPartials_SemanticTokensAndEscaping(t *testing.T) {
	srv, conn := setupTestServer(t)
	defer conn.Close()

	ctx := context.Background()
	_, err := srv.Queries.CreateService(ctx, db.CreateServiceParams{
		ID:         "svc-p2-1",
		Title:      "Консультация",
		Price:      "2000 ₽",
		OrderIndex: 1,
		Active:     1,
		StockCount: -1,
	})
	if err != nil {
		t.Fatalf("CreateService: %v", err)
	}
	_, err = srv.Queries.CreateCoupon(ctx, db.CreateCouponParams{
		ID:            "cpn-p2",
		Code:          "P2SALE",
		DiscountType:  "fixed",
		DiscountValue: 300,
		Active:        1,
	})
	if err != nil {
		t.Fatalf("CreateCoupon: %v", err)
	}
	_, err = srv.Queries.CreateOrder(ctx, db.CreateOrderParams{
		ID:           "ord-p2",
		OrderCode:    "ORD-P200",
		ClientName:   "Мария",
		ClientPhone:  "+79990001122",
		ItemTitle:    "Консультация",
		CurrentStage: "in_progress",
		TotalAmount:  2000,
	})
	if err != nil {
		t.Fatalf("CreateOrder: %v", err)
	}

	assertSemanticTempl := func(name string, rr *httptest.ResponseRecorder, wantCode int, mustContain string) {
		t.Helper()
		if rr.Code != wantCode {
			t.Fatalf("%s: expected HTTP %d, got %d (%s)", name, wantCode, rr.Code, rr.Body.String())
		}
		body := rr.Body.String()
		if !strings.Contains(body, `data-source="ui/components/htmx_partials.templ"`) {
			t.Errorf("%s: expected Templ partial data-source marker, got: %s", name, body)
		}
		for _, forbidden := range []string{"text-white", "bg-slate-900", "text-slate-300", "<script"} {
			if strings.Contains(body, forbidden) {
				t.Errorf("%s: response contains forbidden raw/unsafe fragment %q: %s", name, forbidden, body)
			}
		}
		if mustContain != "" && !strings.Contains(body, mustContain) {
			t.Errorf("%s: response missing %q: %s", name, mustContain, body)
		}
	}

	postForm := func(path string, vals url.Values) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(vals.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rr := httptest.NewRecorder()
		srv.Router.ServeHTTP(rr, req)
		return rr
	}

	// 1. HandleCreateLead (success + XSS escaping + 422 validation)
	assertSemanticTempl("CreateLead_OK",
		postForm("/api/leads", url.Values{"name": {"<script>alert(1)</script>Иван"}, "phone": {"+79991112233"}}),
		http.StatusOK, "&lt;script&gt;alert(1)&lt;/script&gt;Иван")
	assertSemanticTempl("CreateLead_422",
		postForm("/api/leads", url.Values{"name": {"А"}, "phone": {"12"}}),
		http.StatusUnprocessableEntity, "корректное имя")

	// 2. HandleApplyVacancy
	assertSemanticTempl("ApplyVacancy_OK",
		postForm("/api/careers/apply", url.Values{"name": {"Анна"}, "phone": {"+79991112233"}, "position": {"Юрист"}}),
		http.StatusOK, "Спасибо за отклик")

	// 3. HandleSubmitReview
	assertSemanticTempl("SubmitReview_OK",
		postForm("/api/reviews", url.Values{"author_name": {"Олег"}, "comment": {"Отличный сервис"}, "rating": {"5"}}),
		http.StatusOK, "модерацию")

	// 4. HandleValidateCoupon (valid + invalid)
	assertSemanticTempl("ValidateCoupon_OK",
		postForm("/api/cart/validate-coupon", url.Values{"code": {"P2SALE"}, "subtotal": {"2000"}}),
		http.StatusOK, "P2SALE")
	assertSemanticTempl("ValidateCoupon_Invalid",
		postForm("/api/cart/validate-coupon", url.Values{"code": {"NOPE"}}),
		http.StatusOK, "не найден")

	// 5. HandleCheckout
	cartPayload, _ := json.Marshal([]models.CartItem{{ID: "svc-p2-1", Title: "Консультация", Price: 2000, Qty: 1}})
	assertSemanticTempl("Checkout_OK",
		postForm("/api/cart/checkout", url.Values{
			"name":         {"Дмитрий"},
			"phone":        {"+79992223344"},
			"cart_payload": {string(cartPayload)},
		}),
		http.StatusOK, "Отследить заказ")

	// 6. HandleBookingAction (unsigned -> 403, signed -> 200)
	unsignedRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(unsignedRR, httptest.NewRequest(http.MethodGet, "/api/booking/action", nil))
	if unsignedRR.Code != http.StatusForbidden {
		t.Errorf("expected 403 for unsigned booking action, got %d", unsignedRR.Code)
	}
	lead, err := srv.Repo.CreateLead(ctx, models.Lead{
		Name:        "Тест Бронь",
		Phone:       "+79995554433",
		BookingDate: "2026-12-25",
		BookingTime: "10:00",
		Status:      "новая",
	})
	if err != nil {
		t.Fatalf("CreateLead for booking action: %v", err)
	}
	signedURL, err := srv.BuildBookingActionURL("", lead.ID, "confirm", time.Hour)
	if err != nil {
		t.Fatalf("BuildBookingActionURL: %v", err)
	}
	bookRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(bookRR, httptest.NewRequest(http.MethodGet, signedURL, nil))
	assertSemanticTempl("BookingAction", bookRR, http.StatusOK, "Статус бронирования обновлен")

	// 7. HandleTrackStatusPartial (found + not found)
	trackOK := httptest.NewRecorder()
	srv.Router.ServeHTTP(trackOK, httptest.NewRequest(http.MethodGet, "/api/track/status/ORD-P200", nil))
	assertSemanticTempl("TrackStatus_Found", trackOK, http.StatusOK, "in_progress")

	trackMiss := httptest.NewRecorder()
	srv.Router.ServeHTTP(trackMiss, httptest.NewRequest(http.MethodGet, "/api/track/status/MISSING", nil))
	assertSemanticTempl("TrackStatus_NotFound", trackMiss, http.StatusOK, "Заказ не найден")
}

package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"sitecraft/internal/db"
	"sitecraft/internal/models"
	"sitecraft/internal/modules"
)

func TestPhase3_YooKassaWebhookBackVerifyAndPaymentSuccess(t *testing.T) {
	srv, sqlDB := setupTestServer(t)
	defer func() { _ = sqlDB.Close() }()
	ctx := context.Background()

	var (
		mu              sync.Mutex
		mockStatus      = "pending"
		mockAmount      = "1500.00"
		mockOrderCode   = "ORD-YK01"
		statusCallCount int
	)
	ykServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/payments/") {
			mu.Lock()
			statusCallCount++
			st, amt, oc := mockStatus, mockAmount, mockOrderCode
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"id":       strings.TrimPrefix(r.URL.Path, "/payments/"),
				"status":   st,
				"paid":     st == "succeeded",
				"amount":   map[string]string{"value": amt, "currency": "RUB"},
				"metadata": map[string]string{"order_code": oc},
			})
			return
		}
		http.NotFound(w, r)
	}))
	defer ykServer.Close()

	srv.SetPaymentProviderFactory(func(models.SiteSettings) modules.PaymentProvider {
		return &modules.YooKassaClient{
			ShopID:     "10001",
			Secret:     "test_secret",
			BaseURL:    ykServer.URL + "/payments",
			HTTPClient: ykServer.Client(),
		}
	})

	if _, err := srv.Queries.CreateOrder(ctx, db.CreateOrderParams{
		ID:            "ord-yk-1",
		OrderCode:     "ORD-YK01",
		ClientName:    "Ольга",
		ClientPhone:   "+79991112233",
		ItemTitle:     "Консультация",
		CurrentStage:  "received",
		TotalAmount:   1500,
		IsPaid:        0,
		StagesHistory: "[]",
	}); err != nil {
		t.Fatalf("create order: %v", err)
	}

	// 1. Spoofed webhook claiming succeeded while API says pending -> stays unpaid
	whBody := `{"event":"payment.succeeded","object":{"id":"pay_yk_1","status":"succeeded","metadata":{"order_code":"ORD-YK01"}}}`
	whReq := httptest.NewRequest(http.MethodPost, "/api/payment/webhook", strings.NewReader(whBody))
	whReq.Header.Set("Content-Type", "application/json")
	whRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(whRR, whReq)
	if whRR.Code != http.StatusOK {
		t.Fatalf("expected 200 acknowledging pending webhook, got %d", whRR.Code)
	}
	ord, _ := srv.Queries.GetOrderByCode(ctx, "ORD-YK01")
	if ord.IsPaid != 0 {
		t.Fatalf("spoofed webhook must not mark order paid")
	}

	// 2. Amount mismatch rejected
	mu.Lock()
	mockStatus = "succeeded"
	mockAmount = "10.00"
	mu.Unlock()
	mmRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(mmRR, httptest.NewRequest(http.MethodPost, "/api/payment/webhook", strings.NewReader(whBody)))
	if mmRR.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 on amount mismatch, got %d", mmRR.Code)
	}

	// 3. Valid webhook marks paid & repeat webhook is idempotent
	mu.Lock()
	mockAmount = "1500.00"
	mu.Unlock()
	for i := range 2 {
		rr := httptest.NewRecorder()
		srv.Router.ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/api/payment/webhook", strings.NewReader(whBody)))
		if rr.Code != http.StatusOK {
			t.Fatalf("valid webhook #%d returned %d", i+1, rr.Code)
		}
	}
	ord, _ = srv.Queries.GetOrderByCode(ctx, "ORD-YK01")
	if ord.IsPaid != 1 {
		t.Fatalf("expected order marked paid after verified webhook")
	}

	// 4. MockPaymentProvider -> /payment/success returns 200 OK
	srv.SetPaymentProviderFactory(modules.NewPaymentProvider)
	mockProv := &modules.MockPaymentProvider{}
	res, err := mockProv.CreatePayment(models.PaymentRequest{Amount: 500, Currency: "RUB", OrderCode: "ORD-YK01"})
	if err != nil {
		t.Fatalf("MockPaymentProvider.CreatePayment: %v", err)
	}
	psRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(psRR, httptest.NewRequest(http.MethodGet, res.PaymentURL, nil))
	if psRR.Code != http.StatusOK || !strings.Contains(psRR.Body.String(), "Оплата подтверждена") {
		t.Fatalf("expected 200 payment success page, got %d", psRR.Code)
	}

	mu.Lock()
	calls := statusCallCount
	mu.Unlock()
	if calls < 3 {
		t.Fatalf("expected back-verification calls to YooKassa API, got %d", calls)
	}
}

func TestPhase3_StockGuardAndCommerceConfig(t *testing.T) {
	srv, sqlDB := setupTestServer(t)
	defer func() { _ = sqlDB.Close() }()
	ctx := context.Background()

	st, _ := srv.Repo.GetSiteSettings(ctx)
	st.CommerceConfig = `{"delivery_zones":[{"id":"express","title":"Экспресс","price":900,"free_from":10000}],"upsells":[{"id":"up_bag","title":"Пакет","price":150}]}`
	if err := srv.Repo.UpsertSiteSettings(ctx, st); err != nil {
		t.Fatalf("UpsertSiteSettings: %v", err)
	}

	svcID := "svc-limited-1"
	if _, err := srv.Queries.CreateService(ctx, db.CreateServiceParams{
		ID:         svcID,
		Title:      "Фильтр",
		Price:      "1000 ₽",
		OrderIndex: 1,
		Active:     1,
		StockCount: 1,
		IsPreorder: 0,
	}); err != nil {
		t.Fatalf("CreateService: %v", err)
	}

	cartJSON, _ := json.Marshal([]models.CartItem{
		{ID: svcID, Title: "Фильтр", Price: 1000, Qty: 1},
		{ID: "up_bag", Title: "Пакет", Price: 1, Qty: 1}, // tampered price overridden by commerce_config
	})
	postCheckout := func() *httptest.ResponseRecorder {
		form := url.Values{
			"name":          {"Антон"},
			"phone":         {"+79990001122"},
			"delivery_type": {"courier"},
			"delivery_zone": {"express"},
			"cart_payload":  {string(cartJSON)},
		}
		req := httptest.NewRequest(http.MethodPost, "/api/cart/checkout", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rr := httptest.NewRecorder()
		srv.Router.ServeHTTP(rr, req)
		return rr
	}

	rr1 := postCheckout()
	if rr1.Code != http.StatusOK {
		t.Fatalf("first checkout failed: %d %s", rr1.Code, rr1.Body.String())
	}
	orders, _ := srv.Queries.ListOrders(ctx)
	if len(orders) != 1 || orders[0].TotalAmount != 2050 { // 1000 + 150 + 900
		t.Fatalf("expected order total 2050 from commerce_config, got %+v", orders)
	}

	// Second checkout exceeds stock -> 409 Conflict, stock never negative
	rr2 := postCheckout()
	if rr2.Code != http.StatusConflict {
		t.Fatalf("expected 409 on depleted stock, got %d", rr2.Code)
	}
	svcAfter, _ := srv.Queries.GetServiceByID(ctx, svcID)
	if svcAfter.StockCount != 0 {
		t.Fatalf("expected stock_count=0, got %d", svcAfter.StockCount)
	}
}

func TestPhase3_TurnstileDoubleBookingAndSignedBookingAction(t *testing.T) {
	srv, sqlDB := setupTestServer(t)
	defer func() { _ = sqlDB.Close() }()
	ctx := context.Background()

	tsServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		ok := r.FormValue("response") == "valid-token"
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]bool{"success": ok})
	}))
	defer tsServer.Close()
	srv.SetTurnstileVerifyURL(tsServer.URL)

	st, _ := srv.Repo.GetSiteSettings(ctx)
	st.EnableTurnstile = true
	st.TurnstileSecretKey = "ts-secret-123"
	st.TelegramBotToken = "tg-token-999"
	st.PaymentSecret = "pay-secret-888"
	if err := srv.Repo.UpsertSiteSettings(ctx, st); err != nil {
		t.Fatalf("UpsertSiteSettings: %v", err)
	}

	// Verify secrets are encrypted at rest in raw DB row
	rawSettings, err := srv.Queries.GetSiteSettings(ctx)
	if err != nil {
		t.Fatalf("GetSiteSettings raw: %v", err)
	}
	for name, val := range map[string]string{
		"turnstile_secret_key": rawSettings.TurnstileSecretKey,
		"telegram_bot_token":   rawSettings.TelegramBotToken,
		"payment_secret":       rawSettings.PaymentSecret,
	} {
		if !strings.HasPrefix(val, "enc:v1:") {
			t.Errorf("expected %s encrypted with enc:v1:, got %q", name, val)
		}
	}

	postLead := func(token, date, slot string) *httptest.ResponseRecorder {
		form := url.Values{
			"name":                  {"Сергей"},
			"phone":                 {"+79993334455"},
			"booking_date":          {date},
			"booking_time":          {slot},
			"cf-turnstile-response": {token},
		}
		req := httptest.NewRequest(http.MethodPost, "/api/leads", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rr := httptest.NewRecorder()
		srv.Router.ServeHTTP(rr, req)
		return rr
	}

	// 1. Invalid Turnstile rejected with 422
	if rr := postLead("bad-token", "2026-12-30", "12:00"); rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for invalid turnstile token, got %d", rr.Code)
	}

	// 2. First valid booking succeeds, second same slot returns 409
	if rr := postLead("valid-token", "2026-12-30", "12:00"); rr.Code != http.StatusOK {
		t.Fatalf("expected 200 for first slot booking, got %d: %s", rr.Code, rr.Body.String())
	}
	if rr := postLead("valid-token", "2026-12-30", "12:00"); rr.Code != http.StatusConflict {
		t.Fatalf("expected 409 for double-booked slot, got %d", rr.Code)
	}

	// 3. HMAC booking action: tampered/expired -> 403, valid cancel -> 200 & slot freed
	leads, _ := srv.Repo.GetLeads(ctx)
	if len(leads) != 1 {
		t.Fatalf("expected 1 lead, got %d", len(leads))
	}
	leadID := leads[0].ID

	cancelURL, err := srv.BuildBookingActionURL("", leadID, "cancel", time.Hour)
	if err != nil {
		t.Fatalf("BuildBookingActionURL: %v", err)
	}
	badRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(badRR, httptest.NewRequest(http.MethodGet, cancelURL+"tampered", nil))
	if badRR.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for tampered booking signature, got %d", badRR.Code)
	}

	expiredURL, _ := srv.BuildBookingActionURL("", leadID, "cancel", time.Millisecond)
	time.Sleep(1100 * time.Millisecond)
	expRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(expRR, httptest.NewRequest(http.MethodGet, expiredURL, nil))
	if expRR.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for expired booking action, got %d", expRR.Code)
	}

	okRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(okRR, httptest.NewRequest(http.MethodGet, cancelURL, nil))
	if okRR.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid cancel action, got %d", okRR.Code)
	}
	updatedLead, _ := srv.Queries.GetLeadByID(ctx, leadID)
	if updatedLead.Status != "отменена" {
		t.Fatalf("expected lead status отменена, got %q", updatedLead.Status)
	}

	// Cancelled slot can be booked again
	if rr := postLead("valid-token", "2026-12-30", "12:00"); rr.Code != http.StatusOK {
		t.Fatalf("expected 200 re-booking cancelled slot, got %d", rr.Code)
	}
}

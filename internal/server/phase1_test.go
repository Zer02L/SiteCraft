package server_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"sitecraft/internal/checker"
	"sitecraft/internal/events"
	"sitecraft/internal/models"
	"sitecraft/internal/server"
)

func TestPhase1_LeadAndVacancyNotificationsAndAttribution(t *testing.T) {
	srv, sqlDB := setupTestServer(t)
	defer func() { _ = sqlDB.Close() }()

	ctx := context.Background()
	settings, err := srv.Repo.GetSiteSettings(ctx)
	if err != nil {
		t.Fatalf("get settings: %v", err)
	}
	settings.TelegramBotToken = "tg_secret_token"
	settings.TelegramChatID = "-10012345"
	settings.WebhookURL = "https://crm.example.com/hook"
	if err := srv.Repo.UpsertSiteSettings(ctx, settings); err != nil {
		t.Fatalf("save settings: %v", err)
	}

	evCh := make(chan events.LeadCreatedEvent, 4)
	unsub := srv.EventBus.SubscribeCancelable(events.EventLeadCreated, func(_ context.Context, ev events.Event) error {
		if leadEv, ok := ev.(events.LeadCreatedEvent); ok {
			evCh <- leadEv
		}
		return nil
	})
	defer unsub()

	utmCookie := &http.Cookie{
		Name:     server.UTMCookieName,
		Value:    url.QueryEscape(`{"source":"yandex","medium":"cpc","campaign":"winter_2026","yclid":"yc123"}`),
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
	}
	abCookie := &http.Cookie{
		Name:     server.ABCookieName,
		Value:    "B",
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
	}

	// 1. POST /api/leads
	leadForm := url.Values{
		"name":         {"Сергей Иванов"},
		"phone":        {"+79991112233"},
		"source":       {"quiz"},
		"quiz_payload": {`{"estimated_price":25000,"preferred_contact":"WhatsApp"}`},
	}
	leadReq := httptest.NewRequest(http.MethodPost, "/api/leads", strings.NewReader(leadForm.Encode()))
	leadReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	leadReq.AddCookie(utmCookie)
	leadReq.AddCookie(abCookie)
	leadRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(leadRR, leadReq)
	if leadRR.Code != http.StatusOK {
		t.Fatalf("expected 200 from /api/leads, got %d: %s", leadRR.Code, leadRR.Body.String())
	}

	select {
	case ev := <-evCh:
		if ev.Settings.TelegramBotToken != "tg_secret_token" || ev.Settings.WebhookURL != "https://crm.example.com/hook" {
			t.Fatalf("expected LeadCreatedEvent.Settings populated, got token=%q webhook=%q", ev.Settings.TelegramBotToken, ev.Settings.WebhookURL)
		}
		if ev.Lead.Payload["utm_source"] != "yandex" || ev.Lead.Payload["utm_campaign"] != "winter_2026" || ev.Lead.Payload["yclid"] != "yc123" {
			t.Fatalf("expected UTM attribution in event payload, got %v", ev.Lead.Payload)
		}
		if ev.Lead.Payload["ab_variant"] != "B" {
			t.Fatalf("expected ab_variant=B in event payload, got %v", ev.Lead.Payload["ab_variant"])
		}
		if _, ok := ev.Lead.Payload["quiz_summary"].(map[string]interface{}); !ok {
			t.Fatalf("expected quiz_summary map in event payload, got %v", ev.Lead.Payload["quiz_summary"])
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for LeadCreatedEvent from /api/leads")
	}

	// Verify persisted payload in DB
	leads, err := srv.Repo.GetLeads(ctx)
	if err != nil || len(leads) == 0 {
		t.Fatalf("expected persisted lead, err=%v len=%d", err, len(leads))
	}
	if leads[0].Payload["utm_source"] != "yandex" || leads[0].Payload["ab_variant"] != "B" {
		t.Fatalf("expected persisted payload with utm_source and ab_variant, got %v", leads[0].Payload)
	}

	// 2. POST /api/careers/apply
	vacForm := url.Values{
		"name":     {"Мария Петрова"},
		"phone":    {"+79994445566"},
		"position": {"Юрист"},
	}
	vacReq := httptest.NewRequest(http.MethodPost, "/api/careers/apply", strings.NewReader(vacForm.Encode()))
	vacReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	vacReq.AddCookie(utmCookie)
	vacReq.AddCookie(abCookie)
	vacRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(vacRR, vacReq)
	if vacRR.Code != http.StatusOK {
		t.Fatalf("expected 200 from /api/careers/apply, got %d: %s", vacRR.Code, vacRR.Body.String())
	}

	select {
	case ev := <-evCh:
		if ev.Settings.TelegramBotToken != "tg_secret_token" {
			t.Fatalf("expected Settings on vacancy LeadCreatedEvent, got %+v", ev.Settings.TelegramBotToken)
		}
		if ev.Lead.Payload["utm_source"] != "yandex" || ev.Lead.Payload["ab_variant"] != "B" {
			t.Fatalf("expected attribution on vacancy LeadCreatedEvent, got %v", ev.Lead.Payload)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for LeadCreatedEvent from /api/careers/apply")
	}
}

func TestPhase1_AdminContactsAndSettingsChecklistSync(t *testing.T) {
	srv, sqlDB := setupTestServer(t)
	defer func() { _ = sqlDB.Close() }()
	adminCtx, csrfCookie, csrfToken := newAdminSessionAndCSRF(t, srv)

	// 1. Save contacts + requisites + 152-FZ cookie consent
	contactsForm := url.Values{
		"site_name":             {"Тестовое Бюро"},
		"phone1":                {"+7 (999) 123-45-67"},
		"address":               {"г. Москва, ул. Тверская, д. 1"},
		"contact_email":         {"info@buro.ru"},
		"legal_entity":          {"ООО «Бюро»"},
		"legal_address":         {"г. Москва, ул. Тверская, д. 1"},
		"inn":                   {"7701234567"},
		"kpp":                   {"770101001"},
		"ogrn":                  {"1027700132195"},
		"bank_name":             {"АО «ТБанк»"},
		"bank_bik":              {"044525974"},
		"bank_account":          {"40702810000000000001"},
		"bank_corr":             {"30101810000000000001"},
		"enable_cookie_consent": {"0", "1"},
	}
	cReq := httptest.NewRequest(http.MethodPost, "/admin/contacts", strings.NewReader(contactsForm.Encode()))
	cReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	attachCSRF(cReq, csrfCookie, csrfToken)
	cRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(cRR, cReq.WithContext(adminCtx))
	if cRR.Code != http.StatusOK {
		t.Fatalf("expected 200 from /admin/contacts, got %d: %s", cRR.Code, cRR.Body.String())
	}
	body := cRR.Body.String()
	if strings.Contains(body, "contacts-save-status") {
		t.Errorf("contacts tab must not contain legacy nested #contacts-save-status target")
	}
	if count := strings.Count(body, "<form"); count != 1 {
		t.Errorf("expected exactly 1 form in contacts tab response, got %d", count)
	}
	if !strings.Contains(cRR.Header().Get("HX-Trigger-After-Settle"), "admin-toast") {
		t.Errorf("expected admin-toast in HX-Trigger-After-Settle, got %q", cRR.Header().Get("HX-Trigger-After-Settle"))
	}

	// 2. Save full settings (payment, turnstile, telegram, analytics, modules)
	settingsForm := url.Values{
		"site_name":               {"Тестовое Бюро"},
		"telegram_bot_token":      {"secret-tg-tok"},
		"telegram_chat_id":        {"-100999"},
		"yandex_metrika_id":       {"12345678"},
		"enable_payment":          {"0", "1"},
		"payment_sandbox":         {"0", "1"},
		"payment_shop_id":         {"shop_42"},
		"payment_secret":          {"live_secret_99"},
		"enable_turnstile":        {"0", "1"},
		"turnstile_site_key":      {"site_key_1"},
		"turnstile_secret_key":    {"turnstile_secret_1"},
		"enable_blog":             {"0", "1"},
		"enable_cart":             {"0", "1"},
		"enable_tracker":          {"0", "1"},
		"enable_careers":          {"0", "1"},
		"enable_live_chat":        {"0", "1"},
		"enable_tma":              {"0", "1"},
		"enable_floating_contact": {"0", "1"},
		"enable_recent_activity":  {"0", "1"},
		"enable_i18n":             {"0", "1"},
		"enable_cookie_consent":   {"0", "1"},
		"booking_mode":            {"slots"},
		"default_lang":            {"en"},
	}
	sReq := httptest.NewRequest(http.MethodPost, "/admin/settings", strings.NewReader(settingsForm.Encode()))
	sReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	attachCSRF(sReq, csrfCookie, csrfToken)
	sRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(sRR, sReq.WithContext(adminCtx))
	if sRR.Code != http.StatusOK {
		t.Fatalf("expected 200 from /admin/settings, got %d: %s", sRR.Code, sRR.Body.String())
	}
	if strings.Contains(sRR.Body.String(), "secret-tg-tok") || strings.Contains(sRR.Body.String(), "live_secret_99") || strings.Contains(sRR.Body.String(), "turnstile_secret_1") {
		t.Errorf("settings form must not render secret values back into HTML")
	}

	// 3. Partial POST must preserve existing flags and secrets
	partialForm := url.Values{
		"site_name":          {"Обновлённое Бюро"},
		"telegram_bot_token": {""},
		"payment_secret":     {""},
	}
	pReq := httptest.NewRequest(http.MethodPost, "/admin/settings", strings.NewReader(partialForm.Encode()))
	pReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	attachCSRF(pReq, csrfCookie, csrfToken)
	pRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(pRR, pReq.WithContext(adminCtx))
	if pRR.Code != http.StatusOK {
		t.Fatalf("expected 200 from partial /admin/settings, got %d", pRR.Code)
	}

	ctx := context.Background()
	st, err := srv.Repo.GetSiteSettings(ctx)
	if err != nil {
		t.Fatalf("get settings: %v", err)
	}
	if st.TelegramBotToken != "secret-tg-tok" || st.PaymentSecret != "live_secret_99" || st.TurnstileSecretKey != "turnstile_secret_1" {
		t.Fatalf("partial POST wiped secrets: tg=%q pay=%q turnstile=%q", st.TelegramBotToken, st.PaymentSecret, st.TurnstileSecretKey)
	}
	if !st.EnablePayment || !st.EnableTurnstile || !st.EnableBlog || !st.EnableCart || !st.EnableTracker || st.DefaultLang != "en" {
		t.Fatalf("partial POST reset module flags: %+v", st)
	}
	if st.KPP != "770101001" || st.BankAccount != "40702810000000000001" || !st.EnableCookieConsent {
		t.Fatalf("contacts requisites missing: kpp=%q acc=%q cookie=%v", st.KPP, st.BankAccount, st.EnableCookieConsent)
	}

	// 4. Verify checklist items completed via UI forms
	res := checker.EvaluateSiteHealth(st, sqlDB, checker.WithRepo(srv.Repo), checker.WithRegistry(func(id string, s models.SiteSettings) bool {
		return srv.AdminModules.IsActive(id, s)
	}))
	wantDone := map[string]bool{
		"contacts":  true,
		"legal":     true,
		"telegram":  true,
		"analytics": true,
		"payment":   true,
	}
	for _, item := range res.Items {
		if wantDone[item.ID] && !item.IsCompleted {
			t.Errorf("expected checklist item %q to be completed", item.ID)
		}
	}
}

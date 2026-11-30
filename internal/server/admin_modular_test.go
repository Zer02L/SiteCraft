package server_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"sitecraft/internal/auth"
)

func TestModularAdmin_RegistryAndSecurity(t *testing.T) {
	srv, conn := setupTestServer(t)
	defer conn.Close()

	ctx := context.Background()

	// 1. Authenticate an admin session
	sessionCookie, err := srv.SessionMgr.Load(ctx, "")
	if err != nil {
		t.Fatalf("failed to init session: %v", err)
	}
	ctx = sessionCookie
	_ = auth.SetAdminSession(ctx, srv.SessionMgr, "admin@sitecraft.local")

	// Save session to cookie
	_, _, err = srv.SessionMgr.Commit(ctx)
	if err != nil {
		t.Fatalf("failed to commit session: %v", err)
	}

	csrfCookie, csrfToken := fetchCSRF(t, srv)

	// Helper to send authenticated request
	sendAuthRequest := func(method, path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		if method != http.MethodGet && method != http.MethodHead {
			attachCSRF(r, csrfCookie, csrfToken)
		}
		r = r.WithContext(ctx)
		w := httptest.NewRecorder()
		srv.Router.ServeHTTP(w, r)
		return w
	}

	// 2. Default settings test: Blog/Articles is disabled by default (EnableBlog=false)
	settings, err := srv.Repo.GetSiteSettings(ctx)
	if err != nil {
		t.Fatalf("GetSiteSettings failed: %v", err)
	}

	// Ensure EnableBlog is false
	settings.EnableBlog = false
	_ = srv.Repo.UpsertSiteSettings(ctx, settings)

	// Inactive module endpoint must return 404 Not Found
	wTabArticles := sendAuthRequest("GET", "/admin/tab/articles")
	if wTabArticles.Code != http.StatusNotFound {
		t.Errorf("expected 404 for disabled module tab /admin/tab/articles, got %d", wTabArticles.Code)
	}

	// Inactive module action must return 404 Not Found
	wActionArticles := sendAuthRequest("POST", "/admin/articles/save")
	if wActionArticles.Code != http.StatusNotFound {
		t.Errorf("expected 404 for disabled module action /admin/articles/save, got %d", wActionArticles.Code)
	}

	// 3. Enable Blog/Articles module
	settings.EnableBlog = true
	_ = srv.Repo.UpsertSiteSettings(ctx, settings)

	wTabArticlesEnabled := sendAuthRequest("GET", "/admin/tab/articles")
	if wTabArticlesEnabled.Code != http.StatusOK {
		t.Errorf("expected 200 for enabled module tab /admin/tab/articles, got %d", wTabArticlesEnabled.Code)
	}

	// 4. Test disabling via SetEnabled (e.g. disable "reviews" module)
	srv.AdminModules.SetEnabled("reviews", false)

	wTabReviews := sendAuthRequest("GET", "/admin/tab/reviews")
	if wTabReviews.Code != http.StatusNotFound {
		t.Errorf("expected 404 for disabled module reviews, got %d", wTabReviews.Code)
	}

	// 5. Test ResolveActiveTab fallback
	activeMods := srv.AdminModules.GetActive(ctx, srv, settings)
	fallbackTab := srv.ResolveActiveTab("reviews", activeMods)
	if fallbackTab == "reviews" {
		t.Errorf("ResolveActiveTab should not return disabled tab 'reviews', got %s", fallbackTab)
	}
	if fallbackTab == "" {
		t.Errorf("ResolveActiveTab should return a fallback tab, got empty")
	}

	// 6. Test Dashboard rendering with active modules
	wDashboard := sendAuthRequest("GET", "/admin")
	if wDashboard.Code != http.StatusOK {
		t.Errorf("expected 200 for /admin dashboard, got %d", wDashboard.Code)
	}
	body := wDashboard.Body.String()
	if !strings.Contains(body, "Клиентская панель") {
		t.Errorf("dashboard response missing header 'Клиентская панель'")
	}
	if strings.Contains(body, "Отзывы клиентов") {
		t.Errorf("dashboard should NOT display disabled 'Отзывы клиентов' tab")
	}
}

func TestAdminSaveThemeTokens_AndTypography(t *testing.T) {
	srv, conn := setupTestServer(t)
	defer conn.Close()

	ctx := context.Background()
	sessionCookie, err := srv.SessionMgr.Load(ctx, "")
	if err != nil {
		t.Fatalf("failed to init session: %v", err)
	}
	ctx = sessionCookie
	_ = auth.SetAdminSession(ctx, srv.SessionMgr, "admin@sitecraft.local")
	_, _, _ = srv.SessionMgr.Commit(ctx)

	csrfCookie, csrfToken := fetchCSRF(t, srv)

	// 1. Post to /admin/theme/tokens with custom tokens and flavor
	bodyStr := "theme=coral&primary_color=%230f172a&accent_color=%23e65a40&design_flavor=sharp&font_family=editorial&background_color=%23ffffff"
	req := httptest.NewRequest("POST", "/admin/theme/tokens", strings.NewReader(bodyStr))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	attachCSRF(req, csrfCookie, csrfToken)
	req = req.WithContext(ctx)

	w := httptest.NewRecorder()
	srv.Router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 from /admin/theme/tokens, got %d: %s", w.Code, w.Body.String())
	}

	// 2. Verify settings in repository
	settings, err := srv.Repo.GetSiteSettings(context.Background())
	if err != nil {
		t.Fatalf("failed to get site settings: %v", err)
	}

	if settings.Theme != "coral" {
		t.Errorf("expected theme 'coral', got %s", settings.Theme)
	}
	if settings.PrimaryColor != "#0f172a" {
		t.Errorf("expected primary color '#0f172a', got %s", settings.PrimaryColor)
	}
	if settings.GetDesignFlavor() != "sharp" {
		t.Errorf("expected design flavor 'sharp', got %s", settings.GetDesignFlavor())
	}
	if settings.GetFontPair() != "editorial" {
		t.Errorf("expected font pair 'editorial', got %s", settings.GetFontPair())
	}
	if settings.GetCustomBgColor() != "#ffffff" {
		t.Errorf("expected custom bg '#ffffff', got %s", settings.GetCustomBgColor())
	}

	// 3. Test block creation with typography auto-formatting
	blockReqBody := "type=hero&title=Юридические+услуги+в+Москве+и+области&content=Компания+\"Лидер\"+-+надежный+партнер"
	bReq := httptest.NewRequest("POST", "/admin/blocks/new", strings.NewReader(blockReqBody))
	bReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	bReq.Header.Set("HX-Request", "true")
	attachCSRF(bReq, csrfCookie, csrfToken)
	bReq = bReq.WithContext(ctx)

	bRec := httptest.NewRecorder()
	srv.Router.ServeHTTP(bRec, bReq)

	if bRec.Code != http.StatusOK {
		t.Fatalf("expected 200 from /admin/blocks/new, got %d", bRec.Code)
	}

	blocks, err := srv.Repo.GetAllPageBlocks(context.Background())
	if err != nil {
		t.Fatalf("GetAllPageBlocks failed: %v", err)
	}

	var createdHero bool
	for _, b := range blocks {
		if b.Type == "hero" {
			createdHero = true
			if !strings.Contains(b.Title, "в\u00A0Москве") || !strings.Contains(b.Title, "и\u00A0области") {
				t.Errorf("block title missing typography nbsp: %q", b.Title)
			}
			if !strings.Contains(b.Content, "«Лидер»") {
				t.Errorf("block content missing normalized quotes: %q", b.Content)
			}
			if !strings.Contains(b.Content, "—") {
				t.Errorf("block content missing em-dash: %q", b.Content)
			}
		}
	}
	if !createdHero {
		t.Errorf("created hero block not found")
	}

	// 4. Test Theme Preset Apply & Rollback in 1 click
	applyReq := httptest.NewRequest("POST", "/admin/api/theme/apply", strings.NewReader("preset_id=luxury_editorial"))
	applyReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	attachCSRF(applyReq, csrfCookie, csrfToken)
	applyReq = applyReq.WithContext(ctx)
	applyRec := httptest.NewRecorder()
	srv.Router.ServeHTTP(applyRec, applyReq)

	if applyRec.Code != http.StatusOK {
		t.Fatalf("expected 200 from /admin/api/theme/apply, got %d: %s", applyRec.Code, applyRec.Body.String())
	}
	if !strings.Contains(applyRec.Body.String(), "Luxury Editorial") {
		t.Errorf("expected Luxury Editorial in response, got: %s", applyRec.Body.String())
	}

	// Verify settings updated atomically
	st, err := srv.Repo.GetSiteSettings(context.Background())
	if err != nil {
		t.Fatalf("GetSiteSettings failed: %v", err)
	}
	if st.Theme != "beauty" || st.FontFamily != "editorial" || st.PrimaryColor != "#1c1917" {
		t.Errorf("expected Luxury Editorial settings applied, got: %+v", st)
	}

	// Now rollback in 1 click
	rollReq := httptest.NewRequest("POST", "/admin/api/theme/rollback", nil)
	attachCSRF(rollReq, csrfCookie, csrfToken)
	rollReq = rollReq.WithContext(ctx)
	rollRec := httptest.NewRecorder()
	srv.Router.ServeHTTP(rollRec, rollReq)

	if rollRec.Code != http.StatusOK {
		t.Fatalf("expected 200 from /admin/api/theme/rollback, got %d", rollRec.Code)
	}
	if !strings.Contains(rollRec.Body.String(), "восстановлена") {
		t.Errorf("expected rollback success message, got: %s", rollRec.Body.String())
	}

	// Verify previous settings restored
	stRoll, _ := srv.Repo.GetSiteSettings(context.Background())
	if stRoll.Theme != "coral" || stRoll.FontFamily != "editorial" || stRoll.PrimaryColor != "#0f172a" {
		t.Errorf("expected restored settings, got: %+v", stRoll)
	}
}

func TestSetupChecklistWidgetAndAPI(t *testing.T) {
	srv, conn := setupTestServer(t)
	defer conn.Close()

	ctx := context.Background()

	// Authenticate admin session
	sessionCookie, err := srv.SessionMgr.Load(ctx, "")
	if err != nil {
		t.Fatalf("failed to init session: %v", err)
	}
	ctx = sessionCookie
	_ = auth.SetAdminSession(ctx, srv.SessionMgr, "admin@sitecraft.local")
	_, _, _ = srv.SessionMgr.Commit(ctx)

	csrfCookie, csrfToken := fetchCSRF(t, srv)

	sendAuthReq := func(method, path string, body string) *httptest.ResponseRecorder {
		var req *http.Request
		if body != "" {
			req = httptest.NewRequest(method, path, strings.NewReader(body))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		} else {
			req = httptest.NewRequest(method, path, nil)
		}
		req.Header.Set("HX-Request", "true")
		if method != http.MethodGet && method != http.MethodHead {
			attachCSRF(req, csrfCookie, csrfToken)
		}
		req = req.WithContext(ctx)
		w := httptest.NewRecorder()
		srv.Router.ServeHTTP(w, req)
		return w
	}

	// 1. Verify /admin dashboard renders the setup checklist
	wDash := sendAuthReq("GET", "/admin", "")
	if wDash.Code != http.StatusOK {
		t.Fatalf("expected 200 from /admin, got %d", wDash.Code)
	}
	bodyDash := wDash.Body.String()
	if !strings.Contains(bodyDash, "admin-setup-checklist") {
		t.Error("expected dashboard to contain admin-setup-checklist widget ID")
	}
	if !strings.Contains(bodyDash, "Чеклист готовности к запуску") {
		t.Error("expected dashboard to contain setup checklist title")
	}

	// 2. Verify /admin/api/checklist endpoint returns widget HTML directly
	wApi := sendAuthReq("GET", "/admin/api/checklist", "")
	if wApi.Code != http.StatusOK {
		t.Fatalf("expected 200 from /admin/api/checklist, got %d", wApi.Code)
	}
	bodyApi := wApi.Body.String()
	if !strings.Contains(bodyApi, "id=\"admin-setup-checklist\"") {
		t.Error("expected /admin/api/checklist to return widget element")
	}
	if !strings.Contains(bodyApi, "hx-get=\"/admin/api/checklist\"") {
		t.Error("expected hx-get attribute in widget")
	}

	// 3. Mutate contacts and verify HX-Trigger: refreshChecklist header is sent
	wContacts := sendAuthReq("POST", "/admin/contacts", "phone1=+7 (999) 111-22-33&site_name=СуперСайт&address=г. Москва")
	if wContacts.Code != http.StatusOK {
		t.Fatalf("expected 200 from /admin/contacts, got %d", wContacts.Code)
	}
	if trig := wContacts.Header().Get("HX-Trigger"); trig != "refreshChecklist" {
		t.Errorf("expected HX-Trigger: refreshChecklist, got '%s'", trig)
	}

	// 4. Mutate settings and verify HX-Trigger: refreshChecklist
	wSettings := sendAuthReq("POST", "/admin/settings", "site_name=СуперСайт&yandex_metrika_id=12345678")
	if wSettings.Code != http.StatusOK {
		t.Fatalf("expected 200 from /admin/settings, got %d", wSettings.Code)
	}
	if trig := wSettings.Header().Get("HX-Trigger"); trig != "refreshChecklist" {
		t.Errorf("expected HX-Trigger: refreshChecklist on settings save, got '%s'", trig)
	}

	// 5. Query checklist API again, should show updated metric
	wApiUpdated := sendAuthReq("GET", "/admin/api/checklist", "")
	if wApiUpdated.Code != http.StatusOK {
		t.Fatalf("expected 200 from updated checklist, got %d", wApiUpdated.Code)
	}
	bodyUpdated := wApiUpdated.Body.String()
	if !strings.Contains(bodyUpdated, "admin-setup-checklist") {
		t.Error("expected valid updated checklist")
	}
}




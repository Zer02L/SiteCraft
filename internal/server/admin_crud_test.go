package server_test

import (
	"bytes"
	"context"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"sitecraft/internal/auth"
	"sitecraft/internal/db"
	"sitecraft/internal/models"
)

func TestP3_AdminMediaUploadAndTab(t *testing.T) {
	srv, sqlDB := setupTestServer(t)
	defer func() { _ = sqlDB.Close() }()
	adminCtx, csrfCookie, csrfToken := newAdminSessionAndCSRF(t, srv)

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("file", "sample.png")
	if err != nil {
		t.Fatalf("create form file: %v", err)
	}
	_, _ = fw.Write(makeTinyPNG(t))
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/admin/media/upload", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	attachCSRF(req, csrfCookie, csrfToken)

	rr := httptest.NewRecorder()
	srv.Router.ServeHTTP(rr, req.WithContext(adminCtx))
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 on media upload, got %d: %s", rr.Code, rr.Body.String())
	}

	tabReq := httptest.NewRequest(http.MethodGet, "/admin/tab/media", nil)
	tabRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(tabRR, tabReq.WithContext(adminCtx))
	if tabRR.Code != http.StatusOK {
		t.Fatalf("expected 200 on media tab, got %d", tabRR.Code)
	}
	if !strings.Contains(tabRR.Body.String(), "sample.png") {
		t.Fatalf("expected uploaded sample.png in media tab output")
	}
}

func TestP3_AdminReviewsModerationAndDelete(t *testing.T) {
	srv, sqlDB := setupTestServer(t)
	defer func() { _ = sqlDB.Close() }()
	adminCtx, csrfCookie, csrfToken := newAdminSessionAndCSRF(t, srv)

	created, err := srv.Queries.CreateReview(context.Background(), db.CreateReviewParams{
		ID:          "rev-p3-test",
		AuthorName:  "Иван Петров",
		Rating:      5,
		Comment:     "Отличный сервис и быстрый выезд.",
		OrderID:     "ORD-100",
		Photo:       "",
		IsPublished: 0,
		Source:      "site",
	})
	if err != nil {
		t.Fatalf("create review: %v", err)
	}

	// Toggle publish (0 -> 1)
	toggleReq := httptest.NewRequest(http.MethodPost, "/admin/reviews/"+created.ID+"/toggle", nil)
	attachCSRF(toggleReq, csrfCookie, csrfToken)
	toggleRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(toggleRR, toggleReq.WithContext(adminCtx))
	if toggleRR.Code != http.StatusOK {
		t.Fatalf("expected 200 on review toggle, got %d: %s", toggleRR.Code, toggleRR.Body.String())
	}
	if trig := toggleRR.Header().Get("HX-Trigger"); trig != "refreshChecklist" {
		t.Errorf("expected HX-Trigger refreshChecklist on toggle, got %q", trig)
	}
	if toast := toggleRR.Header().Get("HX-Trigger-After-Settle"); !strings.Contains(toast, "admin-toast") {
		t.Errorf("expected admin-toast in HX-Trigger-After-Settle on toggle, got %q", toast)
	}
	toggleBody := toggleRR.Body.String()
	if strings.Contains(toggleBody, `id="reviews-tab-root"`) {
		t.Errorf("toggle response must render ReviewsTabContent partial without #reviews-tab-root")
	}
	for _, want := range []string{`data-published="true"`, "Опубликован", "Скрыть", "Заказ #ORD-100"} {
		if !strings.Contains(toggleBody, want) {
			t.Errorf("toggle publish response missing %q", want)
		}
	}

	revs, err := srv.Queries.ListReviews(context.Background())
	if err != nil || len(revs) == 0 {
		t.Fatalf("expected published review in ListReviews, err=%v len=%d", err, len(revs))
	}

	// Toggle back to pending (1 -> 0)
	toggleReq2 := httptest.NewRequest(http.MethodPost, "/admin/reviews/"+created.ID+"/toggle", nil)
	attachCSRF(toggleReq2, csrfCookie, csrfToken)
	toggleRR2 := httptest.NewRecorder()
	srv.Router.ServeHTTP(toggleRR2, toggleReq2.WithContext(adminCtx))
	if toggleRR2.Code != http.StatusOK {
		t.Fatalf("expected 200 on second review toggle, got %d: %s", toggleRR2.Code, toggleRR2.Body.String())
	}
	toggleBody2 := toggleRR2.Body.String()
	for _, want := range []string{`data-published="false"`, "На проверке", "Опубликовать"} {
		if !strings.Contains(toggleBody2, want) {
			t.Errorf("second toggle response missing %q", want)
		}
	}

	// Reply
	replyForm := url.Values{"reply": {"Спасибо за отзыв!"}}
	replyReq := httptest.NewRequest(http.MethodPost, "/admin/reviews/"+created.ID+"/reply", strings.NewReader(replyForm.Encode()))
	replyReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	attachCSRF(replyReq, csrfCookie, csrfToken)
	replyRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(replyRR, replyReq.WithContext(adminCtx))
	if replyRR.Code != http.StatusOK {
		t.Fatalf("expected 200 on review reply, got %d: %s", replyRR.Code, replyRR.Body.String())
	}
	if strings.Contains(replyRR.Body.String(), `id="reviews-tab-root"`) {
		t.Errorf("reply response must render ReviewsTabContent partial without #reviews-tab-root")
	}
	if toast := replyRR.Header().Get("HX-Trigger-After-Settle"); !strings.Contains(toast, "admin-toast") {
		t.Errorf("expected admin-toast in HX-Trigger-After-Settle on reply, got %q", toast)
	}

	// Delete
	delReq := httptest.NewRequest(http.MethodDelete, "/admin/reviews/"+created.ID, nil)
	attachCSRF(delReq, csrfCookie, csrfToken)
	delRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(delRR, delReq.WithContext(adminCtx))
	if delRR.Code != http.StatusOK {
		t.Fatalf("expected 200 on review delete, got %d: %s", delRR.Code, delRR.Body.String())
	}
	if strings.Contains(delRR.Body.String(), `id="reviews-tab-root"`) {
		t.Errorf("delete response must render ReviewsTabContent partial without #reviews-tab-root")
	}
	if toast := delRR.Header().Get("HX-Trigger-After-Settle"); !strings.Contains(toast, "admin-toast") {
		t.Errorf("expected admin-toast in HX-Trigger-After-Settle on delete, got %q", toast)
	}
}

func TestP3_AdminSettingsAndPasswordChange(t *testing.T) {
	srv, sqlDB := setupTestServer(t)
	defer func() { _ = sqlDB.Close() }()
	adminCtx, csrfCookie, csrfToken := newAdminSessionAndCSRF(t, srv)

	// 1. Save settings
	settingsForm := url.Values{
		"site_name":     {"Тестовая Студия"},
		"tagline":       {"Быстрый запуск"},
		"contact_email": {"hello@test.local"},
		"phone1":        {"+7 (999) 111-22-33"},
	}
	sReq := httptest.NewRequest(http.MethodPost, "/admin/settings", strings.NewReader(settingsForm.Encode()))
	sReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	attachCSRF(sReq, csrfCookie, csrfToken)
	sRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(sRR, sReq.WithContext(adminCtx))
	if sRR.Code != http.StatusOK {
		t.Fatalf("expected 200 on save settings, got %d: %s", sRR.Code, sRR.Body.String())
	}

	savedSettings, err := srv.Repo.GetSiteSettings(context.Background())
	if err != nil {
		t.Fatalf("get settings: %v", err)
	}
	if savedSettings.SiteName != "Тестовая Студия" {
		t.Fatalf("expected updated site name, got %q", savedSettings.SiteName)
	}

	// 2. Seed initial admin password hash and test change-password validation + update
	initHash, err := auth.HashPassword("initialSecret123")
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}
	savedSettings.ClientAdminPasswordHash = initHash
	if err := srv.Repo.UpsertSiteSettings(context.Background(), savedSettings); err != nil {
		t.Fatalf("seed password hash: %v", err)
	}

	// Missing current_password must NOT change password
	badForm := url.Values{
		"current_password": {""},
		"new_password":     {"newSecret456"},
		"confirm_password": {"newSecret456"},
	}
	badReq := httptest.NewRequest(http.MethodPost, "/admin/security/password", strings.NewReader(badForm.Encode()))
	badReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	attachCSRF(badReq, csrfCookie, csrfToken)
	badRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(badRR, badReq.WithContext(adminCtx))
	afterBad, _ := srv.Repo.GetSiteSettings(context.Background())
	if afterBad.ClientAdminPasswordHash != initHash {
		t.Fatalf("password hash changed despite empty current_password")
	}

	// Valid password change
	okForm := url.Values{
		"current_password": {"initialSecret123"},
		"new_password":     {"newSecret456"},
		"confirm_password": {"newSecret456"},
	}
	okReq := httptest.NewRequest(http.MethodPost, "/admin/security/password", strings.NewReader(okForm.Encode()))
	okReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	attachCSRF(okReq, csrfCookie, csrfToken)
	okRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(okRR, okReq.WithContext(adminCtx))
	if okRR.Code != http.StatusOK {
		t.Fatalf("expected 200 on valid password change, got %d: %s", okRR.Code, okRR.Body.String())
	}

	afterOK, err := srv.Repo.GetSiteSettings(context.Background())
	if err != nil {
		t.Fatalf("get updated settings: %v", err)
	}
	if !auth.CheckPassword("newSecret456", afterOK.ClientAdminPasswordHash) {
		t.Fatalf("expected new password to verify against stored hash")
	}
}

func TestAdminBlocksReorder(t *testing.T) {
	srv, sqlDB := setupTestServer(t)
	defer func() { _ = sqlDB.Close() }()
	adminCtx, csrfCookie, csrfToken := newAdminSessionAndCSRF(t, srv)

	ctx := context.Background()
	b1, err := srv.Repo.CreatePageBlock(ctx, models.PageBlock{Type: "hero", Title: "Первый блок", Order: 1, Active: true})
	if err != nil {
		t.Fatalf("create block 1: %v", err)
	}
	b2, err := srv.Repo.CreatePageBlock(ctx, models.PageBlock{Type: "services", Title: "Второй блок", Order: 2, Active: true})
	if err != nil {
		t.Fatalf("create block 2: %v", err)
	}
	b3, err := srv.Repo.CreatePageBlock(ctx, models.PageBlock{Type: "faq", Title: "Третий блок", Order: 3, Active: true})
	if err != nil {
		t.Fatalf("create block 3: %v", err)
	}

	// 1. Missing CSRF token must be rejected with 400
	noCSRFReq := httptest.NewRequest(http.MethodPost, "/admin/blocks/reorder", strings.NewReader(`{"ids":["`+b3.ID+`","`+b1.ID+`","`+b2.ID+`"]}`))
	noCSRFReq.Header.Set("Content-Type", "application/json")
	noCSRFReq.Header.Set("Origin", "http://"+noCSRFReq.Host)
	noCSRFRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(noCSRFRR, noCSRFReq.WithContext(adminCtx))
	if noCSRFRR.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when CSRF token missing, got %d", noCSRFRR.Code)
	}

	// 2. Empty ids must be rejected with 400
	emptyReq := httptest.NewRequest(http.MethodPost, "/admin/blocks/reorder", strings.NewReader(`{"ids":[]}`))
	emptyReq.Header.Set("Content-Type", "application/json")
	attachCSRF(emptyReq, csrfCookie, csrfToken)
	emptyRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(emptyRR, emptyReq.WithContext(adminCtx))
	if emptyRR.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty ids, got %d", emptyRR.Code)
	}

	// 3. Reorder via JSON + HX-Request on /admin/blocks/reorder
	jsonBody := `{"ids":["` + b3.ID + `","` + b1.ID + `","` + b2.ID + `"]}`
	req := httptest.NewRequest(http.MethodPost, "/admin/blocks/reorder", strings.NewReader(jsonBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("HX-Request", "true")
	attachCSRF(req, csrfCookie, csrfToken)
	rr := httptest.NewRecorder()
	srv.Router.ServeHTTP(rr, req.WithContext(adminCtx))
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 on JSON reorder, got %d: %s", rr.Code, rr.Body.String())
	}
	if trig := rr.Header().Get("HX-Trigger"); trig != "refreshChecklist" {
		t.Errorf("expected HX-Trigger refreshChecklist, got %q", trig)
	}

	html := rr.Body.String()
	for _, want := range []string{"data-blocks-sortable", "data-block-item", "data-drag-handle"} {
		if !strings.Contains(html, want) {
			t.Errorf("expected rendered BlocksList to contain %q", want)
		}
	}
	pos3 := strings.Index(html, b3.ID)
	pos1 := strings.Index(html, b1.ID)
	pos2 := strings.Index(html, b2.ID)
	if pos3 == -1 || pos1 == -1 || pos2 == -1 || !(pos3 < pos1 && pos1 < pos2) {
		t.Errorf("expected rendered card order b3 < b1 < b2, got positions %d, %d, %d", pos3, pos1, pos2)
	}

	gotBlocks, err := srv.Repo.GetAllPageBlocks(ctx)
	if err != nil {
		t.Fatalf("GetAllPageBlocks failed: %v", err)
	}
	wantJSONOrder := []string{b3.ID, b1.ID, b2.ID}
	for i, wantID := range wantJSONOrder {
		if gotBlocks[i].ID != wantID {
			t.Errorf("DB order[%d] = %s, want %s", i, gotBlocks[i].ID, wantID)
		}
	}

	// 4. Reorder via form-encoded POST on /client/blocks/reorder
	form := url.Values{"ids": {b2.ID, b3.ID, b1.ID}}
	formReq := httptest.NewRequest(http.MethodPost, "/client/blocks/reorder", strings.NewReader(form.Encode()))
	formReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	attachCSRF(formReq, csrfCookie, csrfToken)
	formRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(formRR, formReq.WithContext(adminCtx))
	if formRR.Code != http.StatusOK {
		t.Fatalf("expected 200 on form reorder, got %d: %s", formRR.Code, formRR.Body.String())
	}

	gotAfterForm, err := srv.Repo.GetAllPageBlocks(ctx)
	if err != nil {
		t.Fatalf("GetAllPageBlocks after form failed: %v", err)
	}
	wantFormOrder := []string{b2.ID, b3.ID, b1.ID}
	for i, wantID := range wantFormOrder {
		if gotAfterForm[i].ID != wantID {
			t.Errorf("DB order after form[%d] = %s, want %s", i, gotAfterForm[i].ID, wantID)
		}
	}
}

func TestAdminServicesAndArticlesEmitToast(t *testing.T) {
	srv, sqlDB := setupTestServer(t)
	defer func() { _ = sqlDB.Close() }()
	settings, _ := srv.Repo.GetSiteSettings(context.Background())
	settings.EnableBlog = true
	if err := srv.Repo.UpsertSiteSettings(context.Background(), settings); err != nil {
		t.Fatalf("UpsertSiteSettings: %v", err)
	}
	adminCtx, csrfCookie, csrfToken := newAdminSessionAndCSRF(t, srv)

	svcForm := url.Values{
		"title":  {"Тост-услуга"},
		"price":  {"1000"},
		"active": {"on"},
	}
	svcReq := httptest.NewRequest(http.MethodPost, "/admin/services/save", strings.NewReader(svcForm.Encode()))
	svcReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	attachCSRF(svcReq, csrfCookie, csrfToken)
	svcRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(svcRR, svcReq.WithContext(adminCtx))
	if svcRR.Code != http.StatusOK {
		t.Fatalf("save service status = %d: %s", svcRR.Code, svcRR.Body.String())
	}
	if toast := svcRR.Header().Get("HX-Trigger-After-Settle"); !strings.Contains(toast, `"admin-toast"`) {
		t.Errorf("expected admin-toast on service save, got %q", toast)
	}

	artForm := url.Values{
		"title":   {"Тост-статья"},
		"slug":    {"toast-article"},
		"content": {"<p>Текст</p>"},
	}
	artReq := httptest.NewRequest(http.MethodPost, "/admin/articles/save", strings.NewReader(artForm.Encode()))
	artReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	attachCSRF(artReq, csrfCookie, csrfToken)
	artRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(artRR, artReq.WithContext(adminCtx))
	if artRR.Code != http.StatusOK {
		t.Fatalf("save article status = %d: %s", artRR.Code, artRR.Body.String())
	}
	if toast := artRR.Header().Get("HX-Trigger-After-Settle"); !strings.Contains(toast, `"admin-toast"`) {
		t.Errorf("expected admin-toast on article save, got %q", toast)
	}
}

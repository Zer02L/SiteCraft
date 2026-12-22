package server_test

import (
	"bufio"
	"bytes"
	"context"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sitecraft/internal/db"
	"sitecraft/internal/models"
)

func TestPhase2_BlockPayloadEditorSanitizeAndUndo(t *testing.T) {
	srv, sqlDB := setupTestServer(t)
	defer func() { _ = sqlDB.Close() }()
	adminCtx, csrfCookie, csrfToken := newAdminSessionAndCSRF(t, srv)
	ctx := context.Background()

	blk, err := srv.Repo.CreatePageBlock(ctx, models.PageBlock{
		Type:    "faq",
		Title:   "Исходный FAQ",
		Content: "Описание",
		Order:   1,
		Active:  true,
		Payload: map[string]interface{}{"items": []interface{}{}},
	})
	if err != nil {
		t.Fatalf("create block: %v", err)
	}

	// 1. Load HTMX block editor
	edReq := httptest.NewRequest(http.MethodGet, "/admin/blocks/"+blk.ID+"/editor", nil)
	edRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(edRR, edReq.WithContext(adminCtx))
	if edRR.Code != http.StatusOK || !strings.Contains(edRR.Body.String(), "Экспертный JSON") {
		t.Fatalf("expected 200 and editor tabs, got %d", edRR.Code)
	}

	// 2. Reject invalid JSON with 422
	badForm := url.Values{
		"id":           {blk.ID},
		"type":         {"faq"},
		"title":        {"Исходный FAQ"},
		"payload_json": {`{not-valid-json`},
	}
	badReq := httptest.NewRequest(http.MethodPost, "/admin/blocks/"+blk.ID+"/edit", strings.NewReader(badForm.Encode()))
	badReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	attachCSRF(badReq, csrfCookie, csrfToken)
	badRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(badRR, badReq.WithContext(adminCtx))
	if badRR.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for invalid payload_json, got %d", badRR.Code)
	}

	// 3. Save valid payload containing <script> -> sanitized & revision saved
	okForm := url.Values{
		"id":           {blk.ID},
		"type":         {"faq"},
		"title":        {"Обновлённый FAQ"},
		"content":      {"Новое описание"},
		"payload_json": {`{"badge":"FAQ","items":[{"question":"Срок?","answer":"1 день<script>alert(1)</script>"}]}`},
	}
	okReq := httptest.NewRequest(http.MethodPost, "/admin/blocks/"+blk.ID+"/edit", strings.NewReader(okForm.Encode()))
	okReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	okReq.Header.Set("HX-Request", "true")
	attachCSRF(okReq, csrfCookie, csrfToken)
	okRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(okRR, okReq.WithContext(adminCtx))
	if okRR.Code != http.StatusOK {
		t.Fatalf("expected 200 on valid block update, got %d: %s", okRR.Code, okRR.Body.String())
	}

	updated, err := srv.Repo.GetPageBlockByID(ctx, blk.ID)
	if err != nil {
		t.Fatalf("get updated block: %v", err)
	}
	items, _ := updated.Payload["items"].([]interface{})
	if len(items) != 1 {
		t.Fatalf("expected 1 FAQ item, got %v", updated.Payload)
	}
	firstItem, _ := items[0].(map[string]interface{})
	ans, _ := firstItem["answer"].(string)
	if strings.Contains(ans, "<script") {
		t.Fatalf("expected <script> stripped from payload answer, got %q", ans)
	}

	// 4. Undo via revision revert
	revs, err := srv.Repo.ListBlockRevisions(ctx, blk.ID)
	if err != nil || len(revs) == 0 {
		t.Fatalf("expected at least 1 saved revision, err=%v len=%d", err, len(revs))
	}
	revReq := httptest.NewRequest(http.MethodPost, "/admin/blocks/"+blk.ID+"/revert/"+revs[0].ID, nil)
	revReq.Header.Set("HX-Request", "true")
	attachCSRF(revReq, csrfCookie, csrfToken)
	revRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(revRR, revReq.WithContext(adminCtx))
	if revRR.Code != http.StatusOK {
		t.Fatalf("expected 200 on revert, got %d", revRR.Code)
	}
	reverted, _ := srv.Repo.GetPageBlockByID(ctx, blk.ID)
	if reverted.Title != "Исходный FAQ" {
		t.Fatalf("expected title reverted to %q, got %q", "Исходный FAQ", reverted.Title)
	}
}

func TestPhase2_MultiPageIsolationAndSEO(t *testing.T) {
	srv, sqlDB := setupTestServer(t)
	defer func() { _ = sqlDB.Close() }()
	adminCtx, csrfCookie, csrfToken := newAdminSessionAndCSRF(t, srv)
	ctx := context.Background()

	// Home block
	if _, err := srv.Repo.CreatePageBlock(ctx, models.PageBlock{
		PageID:  "",
		Type:    "faq",
		Title:   "Только на главной",
		Order:   1,
		Active:  true,
		Payload: map[string]interface{}{"title": "Главная FAQ"},
	}); err != nil {
		t.Fatalf("create home block: %v", err)
	}

	// 1. Reserved slug rejected with 422
	for _, reserved := range []string{"admin", "blog", "api"} {
		form := url.Values{"title": {"Bad"}, "slug": {reserved}}
		req := httptest.NewRequest(http.MethodPost, "/admin/pages/new", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		attachCSRF(req, csrfCookie, csrfToken)
		rr := httptest.NewRecorder()
		srv.Router.ServeHTTP(rr, req.WithContext(adminCtx))
		if rr.Code != http.StatusUnprocessableEntity {
			t.Fatalf("expected 422 for reserved slug %q, got %d", reserved, rr.Code)
		}
	}

	// 2. Create draft custom page
	pageForm := url.Values{
		"title":           {"Ремонт АКПП"},
		"slug":            {"remont-akpp"},
		"seo_title":       {"Ремонт АКПП в Москве — Цена"},
		"seo_description": {"Профессиональный ремонт коробок передач"},
		"is_published":    {"0"},
	}
	cpReq := httptest.NewRequest(http.MethodPost, "/admin/pages/new", strings.NewReader(pageForm.Encode()))
	cpReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	cpReq.Header.Set("HX-Request", "true")
	attachCSRF(cpReq, csrfCookie, csrfToken)
	cpRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(cpRR, cpReq.WithContext(adminCtx))
	if cpRR.Code != http.StatusOK {
		t.Fatalf("expected 200 creating custom page, got %d: %s", cpRR.Code, cpRR.Body.String())
	}

	createdPage, err := srv.Repo.GetPageBySlug(ctx, "remont-akpp")
	if err != nil {
		t.Fatalf("load created page: %v", err)
	}

	// Create block strictly belonging to custom page
	if _, err := srv.Repo.CreatePageBlock(ctx, models.PageBlock{
		PageID:  createdPage.ID,
		Type:    "cinematic_marquee",
		Title:   "Только на дочерней",
		Order:   1,
		Active:  true,
		Payload: map[string]interface{}{"items": []interface{}{"ДОЧЕРНЯЯ-СЕКЦИЯ"}},
	}); err != nil {
		t.Fatalf("create child block: %v", err)
	}

	// Draft -> 404 for guest, 200 for admin
	guestRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(guestRR, httptest.NewRequest(http.MethodGet, "/remont-akpp", nil))
	if guestRR.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for draft custom page as guest, got %d", guestRR.Code)
	}
	adminPreviewRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(adminPreviewRR, httptest.NewRequest(http.MethodGet, "/remont-akpp", nil).WithContext(adminCtx))
	if adminPreviewRR.Code != http.StatusOK {
		t.Fatalf("expected 200 for draft custom page as admin, got %d", adminPreviewRR.Code)
	}
	body := adminPreviewRR.Body.String()
	if !strings.Contains(body, "ДОЧЕРНЯЯ-СЕКЦИЯ") {
		t.Errorf("expected child page block in response")
	}
	if strings.Contains(body, "Только на главной") || strings.Contains(body, "Главная FAQ") {
		t.Errorf("home page block leaked into custom page")
	}
	if !strings.Contains(body, "Ремонт АКПП в Москве — Цена") {
		t.Errorf("expected custom seo_title in page HTML")
	}

	// Publish & verify sitemap inclusion and guest 200
	createdPage.IsPublished = true
	if _, err := srv.Repo.UpdatePage(ctx, createdPage); err != nil {
		t.Fatalf("publish page: %v", err)
	}
	pubRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(pubRR, httptest.NewRequest(http.MethodGet, "/remont-akpp", nil))
	if pubRR.Code != http.StatusOK {
		t.Fatalf("expected 200 for published custom page, got %d", pubRR.Code)
	}
	smRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(smRR, httptest.NewRequest(http.MethodGet, "/sitemap.xml", nil))
	if !strings.Contains(smRR.Body.String(), "/remont-akpp") {
		t.Fatalf("expected /remont-akpp in sitemap.xml, got %s", smRR.Body.String())
	}
}

func TestPhase2_OrdersCouponsCareersMediaAndDirectories(t *testing.T) {
	srv, sqlDB := setupTestServer(t)
	defer func() { _ = sqlDB.Close() }()
	adminCtx, csrfCookie, csrfToken := newAdminSessionAndCSRF(t, srv)
	ctx := context.Background()

	// 1. Disabled modules return 404
	st, _ := srv.Repo.GetSiteSettings(ctx)
	st.EnableCart = false
	st.EnableTracker = false
	st.EnablePayment = false
	st.EnableCareers = false
	_ = srv.Repo.UpsertSiteSettings(ctx, st)

	for _, p := range []string{"/admin/tab/orders", "/admin/tab/coupons", "/admin/tab/careers"} {
		rr := httptest.NewRecorder()
		srv.Router.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, p, nil).WithContext(adminCtx))
		if rr.Code != http.StatusNotFound {
			t.Fatalf("expected 404 for disabled module %s, got %d", p, rr.Code)
		}
	}

	// Enable modules
	st.EnableCart = true
	st.EnableTracker = true
	st.EnableCareers = true
	_ = srv.Repo.UpsertSiteSettings(ctx, st)

	// 2. Order stage update pushes OrderUpdatedEvent to live SSE
	if _, err := srv.Queries.CreateOrder(ctx, db.CreateOrderParams{
		ID:            "ord-p2-sse",
		OrderCode:     "ORD-SSE1",
		ClientName:    "Клиент",
		ClientPhone:   "+79990000000",
		ItemTitle:     "Диагностика",
		CurrentStage:  "received",
		TotalAmount:   3000,
		StagesHistory: "[]",
	}); err != nil {
		t.Fatalf("create order: %v", err)
	}
	ts := httptest.NewServer(srv.Router)
	defer ts.Close()
	sseCtx, sseCancel := context.WithCancel(context.Background())
	defer sseCancel()
	sseReq, err := http.NewRequestWithContext(sseCtx, http.MethodGet, ts.URL+"/api/track/sse/ORD-SSE1", nil)
	if err != nil {
		t.Fatalf("build sse req: %v", err)
	}
	sseResp, err := ts.Client().Do(sseReq)
	if err != nil {
		t.Fatalf("open sse stream: %v", err)
	}
	defer func() { _ = sseResp.Body.Close() }()

	scanner := bufio.NewScanner(sseResp.Body)
	connected := make(chan struct{})
	foundUpdate := make(chan bool, 1)
	go func() {
		var sawPing, sawReady bool
		for scanner.Scan() {
			line := scanner.Text()
			if !sawPing && strings.Contains(line, "connected") {
				sawPing = true
				close(connected)
			}
			if strings.Contains(line, "ready") {
				sawReady = true
				sseCancel()
				break
			}
		}
		if !sawPing {
			close(connected)
		}
		foundUpdate <- sawReady
	}()

	select {
	case <-connected:
	case <-time.After(2 * time.Second):
		sseCancel()
		t.Fatal("timed out waiting for SSE connected ping")
	}

	stageForm := url.Values{"stage": {"ready"}}
	stageReq := httptest.NewRequest(http.MethodPost, "/admin/orders/ORD-SSE1/stage", strings.NewReader(stageForm.Encode()))
	stageReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	attachCSRF(stageReq, csrfCookie, csrfToken)
	stageRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(stageRR, stageReq.WithContext(adminCtx))
	if stageRR.Code != http.StatusOK {
		t.Fatalf("expected 200 updating order stage, got %d", stageRR.Code)
	}

	var gotUpdate bool
	select {
	case gotUpdate = <-foundUpdate:
	case <-time.After(2 * time.Second):
		sseCancel()
	}
	if !gotUpdate {
		t.Errorf("expected SSE order-update with stage=ready")
	}

	// 3. Coupons CRUD
	cForm := url.Values{"code": {"PHASE2"}, "discount_type": {"percent"}, "discount_value": {"15"}, "active": {"0", "1"}}
	cReq := httptest.NewRequest(http.MethodPost, "/admin/coupons/save", strings.NewReader(cForm.Encode()))
	cReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	attachCSRF(cReq, csrfCookie, csrfToken)
	cRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(cRR, cReq.WithContext(adminCtx))
	if cRR.Code != http.StatusOK || !strings.Contains(cRR.Body.String(), "PHASE2") {
		t.Fatalf("expected coupon PHASE2 created, got %d", cRR.Code)
	}

	// 4. Careers CRUD
	vForm := url.Values{"title": {"Go-разработчик"}, "department": {"Платформа"}, "active": {"0", "1"}}
	vReq := httptest.NewRequest(http.MethodPost, "/admin/careers/save", strings.NewReader(vForm.Encode()))
	vReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	attachCSRF(vReq, csrfCookie, csrfToken)
	vRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(vRR, vReq.WithContext(adminCtx))
	if vRR.Code != http.StatusOK || !strings.Contains(vRR.Body.String(), "Go-разработчик") {
		t.Fatalf("expected vacancy created, got %d", vRR.Code)
	}

	// 5. Resources & Branches CRUD
	rForm := url.Values{"name": {"Алексей"}, "role": {"Мастер"}}
	rReq := httptest.NewRequest(http.MethodPost, "/admin/resources/save", strings.NewReader(rForm.Encode()))
	rReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	attachCSRF(rReq, csrfCookie, csrfToken)
	rRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(rRR, rReq.WithContext(adminCtx))
	if rRR.Code != http.StatusOK || !strings.Contains(rRR.Body.String(), "Алексей") {
		t.Fatalf("expected resource created, got %d", rRR.Code)
	}

	bForm := url.Values{"name": {"Центр"}, "city": {"Москва"}, "address": {"Тверская, 1"}}
	bReq := httptest.NewRequest(http.MethodPost, "/admin/branches/save", strings.NewReader(bForm.Encode()))
	bReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	attachCSRF(bReq, csrfCookie, csrfToken)
	bRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(bRR, bReq.WithContext(adminCtx))
	if bRR.Code != http.StatusOK || !strings.Contains(bRR.Body.String(), "Центр") {
		t.Fatalf("expected branch created, got %d", bRR.Code)
	}

	// 6. Media upload + alt meta + path traversal block + delete cleans original & cache
	var mbuf bytes.Buffer
	mw := multipart.NewWriter(&mbuf)
	fw, _ := mw.CreateFormFile("file", "p2pic.png")
	_, _ = fw.Write(makeTinyPNG(t))
	_ = mw.Close()
	upReq := httptest.NewRequest(http.MethodPost, "/admin/media/upload", &mbuf)
	upReq.Header.Set("Content-Type", mw.FormDataContentType())
	attachCSRF(upReq, csrfCookie, csrfToken)
	upRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(upRR, upReq.WithContext(adminCtx))
	if upRR.Code != http.StatusOK {
		t.Fatalf("expected 200 on media upload, got %d", upRR.Code)
	}

	entries, _ := os.ReadDir(srv.Media.OriginalsDir())
	if len(entries) == 0 {
		t.Fatal("expected uploaded media file in originals dir")
	}
	fname := entries[0].Name()

	// Generate thumbnail cache entry first
	thumbPath, err := srv.Media.GetOrGenerateThumbnail("thumb", fname)
	if err != nil {
		t.Fatalf("generate thumb: %v", err)
	}

	// Save alt metadata
	mForm := url.Values{"alt_text": {"Описание фото"}}
	mReq := httptest.NewRequest(http.MethodPost, "/admin/media/"+fname+"/meta", strings.NewReader(mForm.Encode()))
	mReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	attachCSRF(mReq, csrfCookie, csrfToken)
	mRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(mRR, mReq.WithContext(adminCtx))
	if mRR.Code != http.StatusOK || !strings.Contains(mRR.Body.String(), "Описание фото") {
		t.Fatalf("expected alt_text persisted, got %d", mRR.Code)
	}

	// Traversal must fail
	if err := srv.Media.DeleteFile("../secret.txt"); err == nil {
		t.Fatalf("expected DeleteFile to reject path traversal")
	}

	// Delete removes original + thumbnail
	dReq := httptest.NewRequest(http.MethodPost, "/admin/media/"+fname+"/delete", nil)
	attachCSRF(dReq, csrfCookie, csrfToken)
	dRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(dRR, dReq.WithContext(adminCtx))
	if dRR.Code != http.StatusOK {
		t.Fatalf("expected 200 deleting media, got %d", dRR.Code)
	}
	if _, err := os.Stat(filepath.Join(srv.Media.OriginalsDir(), fname)); !os.IsNotExist(err) {
		t.Errorf("expected original deleted, stat err=%v", err)
	}
	if _, err := os.Stat(thumbPath); !os.IsNotExist(err) {
		t.Errorf("expected thumbnail deleted, stat err=%v", err)
	}
}

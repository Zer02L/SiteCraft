package server_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"sitecraft/internal/auth"
	"sitecraft/internal/db"
	"sitecraft/internal/events"
	"sitecraft/internal/models"
	"sitecraft/internal/modules"
	"sitecraft/internal/server"
)

func newAdminSessionAndCSRF(t *testing.T, srv *server.Server) (context.Context, *http.Cookie, string) {
	t.Helper()
	ctx, err := srv.SessionMgr.Load(context.Background(), "")
	if err != nil {
		t.Fatalf("load session: %v", err)
	}
	if err := auth.SetAdminSession(ctx, srv.SessionMgr, "admin@sitecraft.local"); err != nil {
		t.Fatalf("set admin session: %v", err)
	}
	if _, _, err := srv.SessionMgr.Commit(ctx); err != nil {
		t.Fatalf("commit session: %v", err)
	}
	csrfCookie, csrfToken := fetchCSRF(t, srv)
	return ctx, csrfCookie, csrfToken
}

func makeTinyPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(0, 0, color.RGBA{R: 12, G: 120, B: 220, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

type staticPaymentProvider struct {
	mu       sync.Mutex
	requests []models.PaymentRequest
	status   string
}

func (p *staticPaymentProvider) CreatePayment(req models.PaymentRequest) (models.PaymentResponse, error) {
	p.mu.Lock()
	p.requests = append(p.requests, req)
	p.mu.Unlock()
	st := p.status
	if st == "" {
		st = "succeeded"
	}
	return models.PaymentResponse{
		PaymentID:  "pay_test_123",
		Status:     st,
		PaymentURL: "https://pay.example.test/checkout/pay_test_123",
		IsMock:     false,
	}, nil
}

func (p *staticPaymentProvider) GetPaymentStatus(_ context.Context, paymentID string) (models.PaymentStatus, error) {
	st := p.status
	if st == "" {
		st = "succeeded"
	}
	return models.PaymentStatus{
		ID:       paymentID,
		Status:   st,
		Paid:     st == "succeeded",
		Currency: "RUB",
	}, nil
}

func TestP1_1_AdminArticlesCRUD_MultipartCoverSEOTrashAndAliases(t *testing.T) {
	srv, conn := setupTestServer(t)
	defer conn.Close()

	settings, _ := srv.Repo.GetSiteSettings(context.Background())
	settings.EnableBlog = true
	if err := srv.Repo.UpsertSiteSettings(context.Background(), settings); err != nil {
		t.Fatalf("UpsertSiteSettings: %v", err)
	}

	adminCtx, csrfCookie, csrfToken := newAdminSessionAndCSRF(t, srv)

	// 1. Create a draft article with multipart cover image, tags, and custom SEO fields via /client/articles/save
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("title", "Черновик с обложкой")
	_ = mw.WriteField("slug", "draft-with-cover")
	_ = mw.WriteField("excerpt", "Короткое описание")
	_ = mw.WriteField("content", "<p>Контент черновика</p>")
	_ = mw.WriteField("author_name", "Редактор")
	_ = mw.WriteField("tags", "Гайд, #SEO, Гайд")
	_ = mw.WriteField("seo_title", "Кастомный SEO Title")
	_ = mw.WriteField("seo_description", "Кастомное SEO Description")

	fw, err := mw.CreateFormFile("cover_image", "cover.png")
	if err != nil {
		t.Fatalf("CreateFormFile: %v", err)
	}
	if _, err := fw.Write(makeTinyPNG(t)); err != nil {
		t.Fatalf("write png: %v", err)
	}
	_ = mw.Close()

	saveReq := httptest.NewRequest(http.MethodPost, "/client/articles/save", &body)
	saveReq.Header.Set("Content-Type", mw.FormDataContentType())
	attachCSRF(saveReq, csrfCookie, csrfToken)
	saveRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(saveRR, saveReq.WithContext(adminCtx))

	if saveRR.Code != http.StatusOK {
		t.Fatalf("POST /client/articles/save failed: %d %s", saveRR.Code, saveRR.Body.String())
	}
	if !strings.Contains(saveRR.Body.String(), "Черновик с обложкой") {
		t.Errorf("expected newly created draft article to appear in admin tab response")
	}

	// Verify draft is hidden from public /blog/{slug} but returned by GetAllArticles
	pubRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(pubRR, httptest.NewRequest(http.MethodGet, "/blog/draft-with-cover", nil))
	if pubRR.Code != http.StatusNotFound {
		t.Errorf("expected draft article to return 404 publicly, got %d", pubRR.Code)
	}

	allArts, err := srv.Repo.GetAllArticles(context.Background())
	if err != nil || len(allArts) != 1 {
		t.Fatalf("expected 1 article in GetAllArticles, got %d (err=%v)", len(allArts), err)
	}
	art := allArts[0]
	if art.IsPublished {
		t.Errorf("expected draft article IsPublished=false")
	}
	if !strings.HasPrefix(art.CoverImage, "/media/raw/") {
		t.Errorf("expected uploaded CoverImage path, got %q", art.CoverImage)
	}
	if art.SEOTitle != "Кастомный SEO Title" || art.SEODescription != "Кастомное SEO Description" {
		t.Errorf("expected custom SEO fields preserved, got title=%q desc=%q", art.SEOTitle, art.SEODescription)
	}
	if len(art.Tags) != 2 || art.Tags[0] != "Гайд" || art.Tags[1] != "SEO" {
		t.Errorf("expected deduplicated tags [Гайд SEO], got %#v", art.Tags)
	}

	// Verify /admin/tab/articles shows drafts and /admin/articles/edit/{id} includes SEO inputs
	tabRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(tabRR, httptest.NewRequest(http.MethodGet, "/admin/tab/articles", nil).WithContext(adminCtx))
	if tabRR.Code != http.StatusOK || !strings.Contains(tabRR.Body.String(), "Черновик") {
		t.Errorf("expected /admin/tab/articles to render draft article, code=%d", tabRR.Code)
	}

	editRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(editRR, httptest.NewRequest(http.MethodGet, "/admin/articles/edit/"+art.ID, nil).WithContext(adminCtx))
	if editRR.Code != http.StatusOK || !strings.Contains(editRR.Body.String(), "Кастомный SEO Title") {
		t.Errorf("expected edit form to render SEO title, code=%d", editRR.Code)
	}

	// 2. Edit article WITHOUT new cover file -> existing CoverImage must NOT be clobbered
	savedCover := art.CoverImage
	editForm := url.Values{
		"id":              {art.ID},
		"title":           {"Обновлённый заголовок"},
		"slug":            {"draft-with-cover"},
		"excerpt":         {"Анонс"},
		"content":         {"<p>Новый текст</p>"},
		"tags":            {"Гайд"},
		"seo_title":       {"SEO-2"},
		"seo_description": {"Desc-2"},
	}
	updReq := httptest.NewRequest(http.MethodPost, "/admin/articles/save", strings.NewReader(editForm.Encode()))
	updReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	attachCSRF(updReq, csrfCookie, csrfToken)
	updRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(updRR, updReq.WithContext(adminCtx))
	if updRR.Code != http.StatusOK {
		t.Fatalf("update article failed: %d", updRR.Code)
	}
	afterUpd, _ := srv.Repo.GetArticleByID(context.Background(), art.ID)
	if afterUpd.CoverImage != savedCover {
		t.Errorf("expected cover image %q preserved on edit, got %q", savedCover, afterUpd.CoverImage)
	}

	// 3. Edit with remove_cover=true clears cover
	editForm.Set("remove_cover", "true")
	rmReq := httptest.NewRequest(http.MethodPost, "/admin/articles/save", strings.NewReader(editForm.Encode()))
	rmReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	attachCSRF(rmReq, csrfCookie, csrfToken)
	srv.Router.ServeHTTP(httptest.NewRecorder(), rmReq.WithContext(adminCtx))
	afterRm, _ := srv.Repo.GetArticleByID(context.Background(), art.ID)
	if afterRm.CoverImage != "" {
		t.Errorf("expected cover image cleared on remove_cover=true, got %q", afterRm.CoverImage)
	}

	// 4. Trash, list trash (?view=trash), restore, trash again, and empty trash
	trashReq := httptest.NewRequest(http.MethodPost, "/client/articles/trash/"+art.ID, nil)
	attachCSRF(trashReq, csrfCookie, csrfToken)
	srv.Router.ServeHTTP(httptest.NewRecorder(), trashReq.WithContext(adminCtx))

	trashTabRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(trashTabRR, httptest.NewRequest(http.MethodGet, "/admin/tab/articles?view=trash", nil).WithContext(adminCtx))
	if !strings.Contains(trashTabRR.Body.String(), "Обновлённый заголовок") {
		t.Errorf("expected trashed article in ?view=trash")
	}

	restoreReq := httptest.NewRequest(http.MethodPost, "/client/articles/restore/"+art.ID, nil)
	attachCSRF(restoreReq, csrfCookie, csrfToken)
	srv.Router.ServeHTTP(httptest.NewRecorder(), restoreReq.WithContext(adminCtx))

	restored, err := srv.Repo.GetArticleByID(context.Background(), art.ID)
	if err != nil || restored.IsDeleted {
		t.Fatalf("expected restored article, err=%v deleted=%v", err, restored.IsDeleted)
	}

	// Trash and empty trash
	trashReq2 := httptest.NewRequest(http.MethodPost, "/admin/articles/trash/"+art.ID, nil)
	attachCSRF(trashReq2, csrfCookie, csrfToken)
	srv.Router.ServeHTTP(httptest.NewRecorder(), trashReq2.WithContext(adminCtx))

	emptyReq := httptest.NewRequest(http.MethodPost, "/client/articles/trash/empty", nil)
	attachCSRF(emptyReq, csrfCookie, csrfToken)
	emptyRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(emptyRR, emptyReq.WithContext(adminCtx))
	if emptyRR.Code != http.StatusOK {
		t.Fatalf("empty articles trash failed: %d", emptyRR.Code)
	}

	trashedAfterEmpty, _ := srv.Repo.GetTrashedArticles(context.Background())
	if len(trashedAfterEmpty) != 0 {
		t.Errorf("expected 0 trashed articles after empty, got %d", len(trashedAfterEmpty))
	}
}

func TestP1_1_AdminServicesCRUD_FiltersReorderStockZeroAndTrash(t *testing.T) {
	srv, conn := setupTestServer(t)
	defer conn.Close()

	adminCtx, csrfCookie, csrfToken := newAdminSessionAndCSRF(t, srv)

	// 1. Save active service with stock_count=0 and hidden service with is_preorder=true via /client/services/save
	f1 := url.Values{
		"title":       {"Диагностика ЭБУ"},
		"description": {"Полная проверка"},
		"price":       {"1 500 ₽"},
		"order":       {"1"},
		"stock_count": {"0"},
		"active":      {"true"},
	}
	req1 := httptest.NewRequest(http.MethodPost, "/client/services/save", strings.NewReader(f1.Encode()))
	req1.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	attachCSRF(req1, csrfCookie, csrfToken)
	rr1 := httptest.NewRecorder()
	srv.Router.ServeHTTP(rr1, req1.WithContext(adminCtx))
	if rr1.Code != http.StatusOK {
		t.Fatalf("save service 1 failed: %d", rr1.Code)
	}

	f2 := url.Values{
		"title":       {"Заказная деталь"},
		"price":       {"4 200 ₽"},
		"order":       {"2"},
		"stock_count": {"-1"},
		"is_preorder": {"true"},
	}
	req2 := httptest.NewRequest(http.MethodPost, "/admin/services/save", strings.NewReader(f2.Encode()))
	req2.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	attachCSRF(req2, csrfCookie, csrfToken)
	srv.Router.ServeHTTP(httptest.NewRecorder(), req2.WithContext(adminCtx))

	allSvcs, _ := srv.Repo.GetAllServices(context.Background())
	if len(allSvcs) != 2 {
		t.Fatalf("expected 2 services, got %d", len(allSvcs))
	}
	if allSvcs[0].StockCount != 0 {
		t.Errorf("expected stock_count=0 preserved, got %d", allSvcs[0].StockCount)
	}
	if allSvcs[1].Active || !allSvcs[1].IsPreorder {
		t.Errorf("expected hidden preorder service, got active=%v preorder=%v", allSvcs[1].Active, allSvcs[1].IsPreorder)
	}

	// 2. Verify ?filter=active / hidden / all
	actRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(actRR, httptest.NewRequest(http.MethodGet, "/admin/tab/services?filter=active", nil).WithContext(adminCtx))
	if !strings.Contains(actRR.Body.String(), "Диагностика ЭБУ") || strings.Contains(actRR.Body.String(), "Заказная деталь") {
		t.Errorf("expected ?filter=active to show only active service")
	}

	hidRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(hidRR, httptest.NewRequest(http.MethodGet, "/admin/tab/services?filter=hidden", nil).WithContext(adminCtx))
	if !strings.Contains(hidRR.Body.String(), "Заказная деталь") || strings.Contains(hidRR.Body.String(), "Диагностика ЭБУ") {
		t.Errorf("expected ?filter=hidden to show only hidden service")
	}

	// 3. Reorder service 2 up via /client/services/{id}/reorder?dir=up
	reorderReq := httptest.NewRequest(http.MethodPost, "/client/services/"+allSvcs[1].ID+"/reorder?dir=up", nil)
	attachCSRF(reorderReq, csrfCookie, csrfToken)
	srv.Router.ServeHTTP(httptest.NewRecorder(), reorderReq.WithContext(adminCtx))

	reordered, _ := srv.Repo.GetAllServices(context.Background())
	if reordered[0].ID != allSvcs[1].ID {
		t.Errorf("expected second service to move to position 0 after dir=up, got %s", reordered[0].Title)
	}

	// 4. Trash, ?filter=trash, restore, trash again, permanent delete, and empty trash
	trReq := httptest.NewRequest(http.MethodPost, "/client/services/"+allSvcs[0].ID+"/trash", nil)
	attachCSRF(trReq, csrfCookie, csrfToken)
	srv.Router.ServeHTTP(httptest.NewRecorder(), trReq.WithContext(adminCtx))

	trTabRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(trTabRR, httptest.NewRequest(http.MethodGet, "/admin/tab/services?filter=trash", nil).WithContext(adminCtx))
	if !strings.Contains(trTabRR.Body.String(), allSvcs[0].Title) {
		t.Errorf("expected trashed service in ?filter=trash")
	}

	restReq := httptest.NewRequest(http.MethodPost, "/client/services/"+allSvcs[0].ID+"/restore", nil)
	attachCSRF(restReq, csrfCookie, csrfToken)
	srv.Router.ServeHTTP(httptest.NewRecorder(), restReq.WithContext(adminCtx))

	trReq2 := httptest.NewRequest(http.MethodPost, "/admin/services/"+allSvcs[0].ID+"/trash", nil)
	attachCSRF(trReq2, csrfCookie, csrfToken)
	srv.Router.ServeHTTP(httptest.NewRecorder(), trReq2.WithContext(adminCtx))

	permReq := httptest.NewRequest(http.MethodDelete, "/client/services/"+allSvcs[0].ID+"/permanent", nil)
	attachCSRF(permReq, csrfCookie, csrfToken)
	srv.Router.ServeHTTP(httptest.NewRecorder(), permReq.WithContext(adminCtx))

	trAfterPerm, _ := srv.Repo.GetTrashedServices(context.Background())
	if len(trAfterPerm) != 0 {
		t.Errorf("expected 0 trashed services after permanent delete, got %d", len(trAfterPerm))
	}

	// Trash remaining service and empty trash
	trReq3 := httptest.NewRequest(http.MethodPost, "/admin/services/"+allSvcs[1].ID+"/trash", nil)
	attachCSRF(trReq3, csrfCookie, csrfToken)
	srv.Router.ServeHTTP(httptest.NewRecorder(), trReq3.WithContext(adminCtx))

	emptyReq := httptest.NewRequest(http.MethodPost, "/client/services/trash/empty", nil)
	attachCSRF(emptyReq, csrfCookie, csrfToken)
	srv.Router.ServeHTTP(httptest.NewRecorder(), emptyReq.WithContext(adminCtx))

	remaining, _ := srv.Repo.GetAllServices(context.Background())
	trashedFinal, _ := srv.Repo.GetTrashedServices(context.Background())
	if len(remaining) != 0 || len(trashedFinal) != 0 {
		t.Errorf("expected 0 services remaining and trashed, got %d / %d", len(remaining), len(trashedFinal))
	}
}

func TestP1_1_MediaScanDirAndAdminToast(t *testing.T) {
	srv, conn := setupTestServer(t)
	defer conn.Close()

	adminCtx, csrfCookie, csrfToken := newAdminSessionAndCSRF(t, srv)

	// Write a custom file directly inside s.Media.OriginalsDir() (isolated temp dir, not data/uploads/originals)
	customFile := "custom-tenant-logo.png"
	if err := os.WriteFile(filepath.Join(srv.Media.OriginalsDir(), customFile), makeTinyPNG(t), 0600); err != nil {
		t.Fatalf("write file to OriginalsDir: %v", err)
	}

	mediaRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(mediaRR, httptest.NewRequest(http.MethodGet, "/admin/tab/media", nil).WithContext(adminCtx))
	if mediaRR.Code != http.StatusOK || !strings.Contains(mediaRR.Body.String(), customFile) {
		t.Errorf("expected /admin/tab/media to scan s.Media.OriginalsDir() and include %s", customFile)
	}

	// Verify HandleAdminChangePassword emits admin-toast (kebab-case) matching client_admin.templ
	passForm := url.Values{
		"current_password": {"admin123"},
		"new_password":     {"newSecurePass99"},
		"confirm_password": {"newSecurePass99"},
	}
	passReq := httptest.NewRequest(http.MethodPost, "/admin/security/password", strings.NewReader(passForm.Encode()))
	passReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	attachCSRF(passReq, csrfCookie, csrfToken)
	passRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(passRR, passReq.WithContext(adminCtx))
	if passRR.Code != http.StatusOK {
		t.Fatalf("password change failed: %d", passRR.Code)
	}
	hxTrigger := passRR.Header().Get("HX-Trigger-After-Settle")
	if !strings.Contains(hxTrigger, `"admin-toast"`) {
		t.Errorf("expected HX-Trigger-After-Settle to emit 'admin-toast', got %q", hxTrigger)
	}
}

func TestP1_3_RecentActivityAndReviewsModeration(t *testing.T) {
	srv, conn := setupTestServer(t)
	defer conn.Close()

	ctx := context.Background()

	// 1. Empty state returns [] (no fabricated names)
	emptyRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(emptyRR, httptest.NewRequest(http.MethodGet, "/api/recent-activity", nil))
	if emptyRR.Code != http.StatusOK {
		t.Fatalf("GET /api/recent-activity failed: %d", emptyRR.Code)
	}
	if strings.TrimSpace(emptyRR.Body.String()) != "[]" {
		t.Errorf("expected empty JSON array [], got %s", emptyRR.Body.String())
	}

	// Create real lead and real branch
	_, _ = srv.Queries.CreateBranch(ctx, db.CreateBranchParams{
		ID:      "br-1",
		Name:    "Центр",
		City:    "Казань",
		Address: "ул. Баумана, 1",
		Phone:   "+7 843 000-00-00",
		IsMain:  1,
		Active:  1,
	})
	_, _ = srv.Repo.CreateLead(ctx, models.Lead{
		Name:        "Александр Пушкин",
		Phone:       "+79991112233",
		BookingDate: "2026-12-10",
		BookingTime: "11:00",
	})

	actRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(actRR, httptest.NewRequest(http.MethodGet, "/api/recent-activity", nil))
	body := actRR.Body.String()
	if !strings.Contains(body, `"Александр"`) || strings.Contains(body, "Пушкин") || strings.Contains(body, "9991112233") {
		t.Errorf("expected depersonalized first name only, got: %s", body)
	}
	if !strings.Contains(body, `"Казань"`) {
		t.Errorf("expected branch city Казань, got: %s", body)
	}
	if _, ok := srv.Repo.Cache().GetRecentActivity(); !ok {
		t.Errorf("expected recent activity cached in cache.Store")
	}

	// 2. Submit review: invalid rating -> 422, valid rating 4 -> saved as IsPublished=0 (moderation queue)
	badRev := url.Values{
		"author_name": {"Дмитрий"},
		"comment":     {"Хороший сервис, всё понравилось"},
		"rating":      {"6"},
	}
	badReq := httptest.NewRequest(http.MethodPost, "/api/reviews", strings.NewReader(badRev.Encode()))
	badReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	badRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(badRR, badReq)
	if badRR.Code != http.StatusUnprocessableEntity {
		t.Errorf("expected 422 for rating=6, got %d", badRR.Code)
	}

	okRev := url.Values{
		"author_name": {"Дмитрий"},
		"comment":     {"Быстро выполнили диагностику"},
		"rating":      {"4"},
		"order_code":  {"ORD-4455"},
	}
	okReq := httptest.NewRequest(http.MethodPost, "/api/reviews", strings.NewReader(okRev.Encode()))
	okReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	okRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(okRR, okReq)
	if okRR.Code != http.StatusOK {
		t.Fatalf("expected 200 on review submit, got %d: %s", okRR.Code, okRR.Body.String())
	}

	publishedRevs, _ := srv.Repo.GetReviews(ctx)
	if len(publishedRevs) != 0 {
		t.Errorf("expected 0 published reviews before moderation, got %d", len(publishedRevs))
	}
	allRevs, _ := srv.Repo.GetAllReviews(ctx)
	if len(allRevs) != 1 || allRevs[0].Rating != 4 || allRevs[0].IsPublished || allRevs[0].OrderID != "ORD-4455" {
		t.Fatalf("unexpected review in moderation queue: %+v", allRevs)
	}

	adminCtx, _, _ := newAdminSessionAndCSRF(t, srv)
	revTabRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(revTabRR, httptest.NewRequest(http.MethodGet, "/admin/tab/reviews", nil).WithContext(adminCtx))
	if !strings.Contains(revTabRR.Body.String(), "На проверке") || !strings.Contains(revTabRR.Body.String(), "Быстро выполнили диагностику") {
		t.Errorf("expected pending review visible in admin reviews tab")
	}
}

func TestP1_3_CheckoutCouponsPaymentAndInvoice(t *testing.T) {
	srv, conn := setupTestServer(t)
	defer conn.Close()

	ctx := context.Background()
	settings, _ := srv.Repo.GetSiteSettings(ctx)
	settings.SiteName = "АвтоЦентр Профи"
	settings.LegalEntity = "ООО «Профи Сервис»"
	settings.INN = "7701234567"
	settings.KPP = "770101001"
	settings.OGRN = "1027700123456"
	settings.LegalAddress = "г. Москва, ул. Ленина, 10"
	settings.BankName = "ПАО Сбербанк"
	settings.BankBIK = "044525225"
	settings.BankAccount = "40702810900000000001"
	settings.BankCorr = "30101810400000000225"
	_ = srv.Repo.UpsertSiteSettings(ctx, settings)

	// Seed service and coupons
	svcID := "svc-checkout-1"
	_, err := srv.Queries.CreateService(ctx, db.CreateServiceParams{
		ID:         svcID,
		Title:      "ТО автомобиля",
		Price:      "1 500 ₽",
		OrderIndex: 1,
		Active:     1,
		StockCount: -1,
	})
	if err != nil {
		t.Fatalf("CreateService: %v", err)
	}

	_, _ = srv.Queries.CreateCoupon(ctx, db.CreateCouponParams{
		ID:             "cpn-ok",
		Code:           "SAVE20",
		DiscountType:   "percent",
		DiscountValue:  20,
		MinOrderAmount: 1000,
		ValidUntil:     time.Now().Add(48 * time.Hour).Format("2006-01-02"),
		UsageLimit:     2,
		UsedCount:      0,
		Active:         1,
	})
	_, _ = srv.Queries.CreateCoupon(ctx, db.CreateCouponParams{
		ID:            "cpn-exp",
		Code:          "OLD10",
		DiscountType:  "percent",
		DiscountValue: 10,
		ValidUntil:    "2020-01-01",
		Active:        1,
	})
	_, _ = srv.Queries.CreateCoupon(ctx, db.CreateCouponParams{
		ID:            "cpn-max",
		Code:          "MAXED",
		DiscountType:  "fixed",
		DiscountValue: 500,
		UsageLimit:    1,
		UsedCount:     1,
		Active:        1,
	})

	// 1. Validate coupon checks
	checkCoupon := func(code, subtotal string) string {
		f := url.Values{"code": {code}}
		if subtotal != "" {
			f.Set("subtotal", subtotal)
		}
		req := httptest.NewRequest(http.MethodPost, "/api/cart/validate-coupon", strings.NewReader(f.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rr := httptest.NewRecorder()
		srv.Router.ServeHTTP(rr, req)
		return rr.Body.String()
	}

	if msg := checkCoupon("OLD10", "2000"); !strings.Contains(msg, "истёк") {
		t.Errorf("expected expired coupon error, got: %s", msg)
	}
	if msg := checkCoupon("MAXED", "2000"); !strings.Contains(msg, "Лимит") {
		t.Errorf("expected exhausted coupon error, got: %s", msg)
	}
	if msg := checkCoupon("SAVE20", "500"); !strings.Contains(msg, "Минимальная сумма") {
		t.Errorf("expected min order amount error, got: %s", msg)
	}
	if msg := checkCoupon("SAVE20", "1500"); !strings.Contains(msg, "−300 ₽") {
		t.Errorf("expected valid coupon discount −300 ₽, got: %s", msg)
	}

	// 2. Checkout creates service_orders record, increments coupon usage, sets cart-cleared header
	cartJSON, _ := json.Marshal([]models.CartItem{
		{ID: svcID, Title: "ТО автомобиля", Price: 1, Qty: 2}, // tampered client price=1 overridden by server 1500
	})
	checkoutForm := url.Values{
		"name":          {"Иван Соколов"},
		"phone":         {"+79998887766"},
		"email":         {"ivan@example.com"},
		"delivery_type": {"courier"},
		"delivery_zone": {"city"},
		"code":          {"SAVE20"},
		"cart_payload":  {string(cartJSON)},
		"pay_online":    {"true"},
	}
	chkReq := httptest.NewRequest(http.MethodPost, "/api/cart/checkout", strings.NewReader(checkoutForm.Encode()))
	chkReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	chkRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(chkRR, chkReq)
	if chkRR.Code != http.StatusOK {
		t.Fatalf("checkout failed: %d %s", chkRR.Code, chkRR.Body.String())
	}
	if chkRR.Header().Get("HX-Trigger") != "cart-cleared" {
		t.Errorf("expected HX-Trigger=cart-cleared, got %q", chkRR.Header().Get("HX-Trigger"))
	}

	orders, err := srv.Queries.ListOrders(ctx)
	if err != nil || len(orders) != 1 {
		t.Fatalf("expected 1 created order, got %d (err=%v)", len(orders), err)
	}
	ord := orders[0]
	// 2 * 1500 = 3000 (free city delivery >= 2500), 20% off = 600 -> 2400
	if ord.TotalAmount != 2400 {
		t.Errorf("expected authoritative total 2400, got %.2f", ord.TotalAmount)
	}

	updatedCpn, _ := srv.Queries.GetCouponByCode(ctx, "SAVE20")
	if updatedCpn.UsedCount != 1 {
		t.Errorf("expected coupon used_count=1, got %d", updatedCpn.UsedCount)
	}

	// 3. Tracker query param & Payment modal
	trackRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(trackRR, httptest.NewRequest(http.MethodGet, "/track?code="+ord.OrderCode, nil))
	if trackRR.Code != http.StatusOK || !strings.Contains(trackRR.Body.String(), ord.OrderCode) {
		t.Errorf("expected /track?code=%s to display order", ord.OrderCode)
	}

	modalRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(modalRR, httptest.NewRequest(http.MethodGet, "/api/payment/modal?order_code="+ord.OrderCode, nil))
	if modalRR.Code != http.StatusOK || !strings.Contains(modalRR.Body.String(), "2400 ₽") {
		t.Errorf("expected payment modal with 2400 ₽, got code=%d", modalRR.Code)
	}

	// 4. Create payment binds authoritative order total & marks paid on succeeded provider
	prov := &staticPaymentProvider{status: "succeeded"}
	srv.SetPaymentProviderFactory(func(models.SiteSettings) modules.PaymentProvider { return prov })

	payForm := url.Values{
		"order_code": {ord.OrderCode},
		"amount":     {"1.00"}, // tampered client amount ignored
		"email":      {"ivan@example.com"},
		"phone":      {"+79998887766"},
	}
	payReq := httptest.NewRequest(http.MethodPost, "/api/payment/create", strings.NewReader(payForm.Encode()))
	payReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	payRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(payRR, payReq)
	if payRR.Code != http.StatusOK {
		t.Fatalf("POST /api/payment/create failed: %d %s", payRR.Code, payRR.Body.String())
	}

	prov.mu.Lock()
	reqCount := len(prov.requests)
	chargedAmount := 0.0
	if reqCount > 0 {
		chargedAmount = prov.requests[0].Amount
	}
	prov.mu.Unlock()

	if reqCount != 1 || chargedAmount != 2400 {
		t.Errorf("expected authoritative payment amount 2400, got count=%d amount=%.2f", reqCount, chargedAmount)
	}

	paidOrder, _ := srv.Queries.GetOrderByCode(ctx, ord.OrderCode)
	if paidOrder.IsPaid != 1 {
		t.Errorf("expected order is_paid=1 after succeeded payment")
	}

	// 5. Invoice endpoint renders real order and supplier details, and 404 on unknown code
	invRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(invRR, httptest.NewRequest(http.MethodGet, "/invoice/"+ord.OrderCode, nil))
	if invRR.Code != http.StatusOK {
		t.Fatalf("GET /invoice/%s failed: %d", ord.OrderCode, invRR.Code)
	}
	invHTML := invRR.Body.String()
	for _, want := range []string{"7701234567", "044525225", "40702810900000000001", "2400.00", "2400 руб. 00 коп.", "Иван С."} {
		if !strings.Contains(invHTML, want) {
			t.Errorf("invoice missing %q", want)
		}
	}
	if strings.Contains(invHTML, "Иван Соколов") {
		t.Errorf("guest invoice must mask customer surname")
	}

	inv404 := httptest.NewRecorder()
	srv.Router.ServeHTTP(inv404, httptest.NewRequest(http.MethodGet, "/invoice/NO-SUCH-ORDER", nil))
	if inv404.Code != http.StatusNotFound {
		t.Errorf("expected 404 for unknown invoice code, got %d", inv404.Code)
	}
}

func TestP1_3_Sitemap_ICS_SSE_And_Fleet(t *testing.T) {
	srv, conn := setupTestServer(t)
	defer conn.Close()

	ctx := context.Background()
	settings, _ := srv.Repo.GetSiteSettings(ctx)
	settings.SiteName = "Клиника Эксперт"
	settings.EnableBlog = true
	settings.EnableCareers = true
	settings.EnableTracker = true
	_ = srv.Repo.UpsertSiteSettings(ctx, settings)

	content, _ := srv.Repo.GetSiteContent(ctx)
	content.Address = "г. Санкт-Петербург, Невский пр., 10"
	_ = srv.Repo.UpsertSiteContent(ctx, content)

	// Seed published and draft articles
	_ = srv.Repo.SaveArticle(ctx, models.ArticleItem{
		ID:          "art-live",
		Title:       "Живая статья",
		Slug:        "live-post",
		PublishedAt: "2026-11-01",
		IsPublished: true,
	})
	_ = srv.Repo.SaveArticle(ctx, models.ArticleItem{
		ID:          "art-draft",
		Title:       "Черновик",
		Slug:        "hidden-draft",
		PublishedAt: "2026-11-01",
		IsPublished: false,
	})

	// 1. Dynamic sitemap.xml
	smReq := httptest.NewRequest(http.MethodGet, "https://sitecraft.example.ru/sitemap.xml", nil)
	smRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(smRR, smReq)
	if smRR.Code != http.StatusOK {
		t.Fatalf("GET /sitemap.xml failed: %d", smRR.Code)
	}
	smBody := smRR.Body.String()
	for _, want := range []string{
		"https://sitecraft.example.ru/shop",
		"https://sitecraft.example.ru/careers",
		"https://sitecraft.example.ru/track",
		"https://sitecraft.example.ru/blog/live-post",
		"<lastmod>2026-11-01</lastmod>",
	} {
		if !strings.Contains(smBody, want) {
			t.Errorf("sitemap missing %q:\n%s", want, smBody)
		}
	}
	if strings.Contains(smBody, "hidden-draft") {
		t.Errorf("sitemap must not leak draft articles")
	}

	// 2. RFC 5545 calendar.ics enriched from lead_id
	lead, _ := srv.Repo.CreateLead(ctx, models.Lead{
		Name:        "Мария",
		Phone:       "+79110001122",
		Source:      "Первичный прием",
		BookingDate: "2026-12-20",
		BookingTime: "15:30",
	})
	// Unsigned lead_id access must be forbidden to prevent IDOR/PII disclosure
	unsignedICSRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(unsignedICSRR, httptest.NewRequest(http.MethodGet, "/api/booking/calendar.ics?lead_id="+lead.ID, nil))
	if unsignedICSRR.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for unsigned calendar.ics?lead_id, got %d", unsignedICSRR.Code)
	}
	signedICSURL, err := srv.BuildBookingICSURL("", lead.ID, time.Hour)
	if err != nil {
		t.Fatalf("BuildBookingICSURL: %v", err)
	}
	icsRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(icsRR, httptest.NewRequest(http.MethodGet, signedICSURL, nil))
	if icsRR.Code != http.StatusOK {
		t.Fatalf("GET signed /api/booking/calendar.ics failed: %d", icsRR.Code)
	}
	icsBody := icsRR.Body.String()
	for _, want := range []string{
		"\r\n",
		"UID:lead-" + lead.ID + "@sitecraft.local",
		"DTSTART:",
		"DTEND:",
		"DTSTAMP:",
		"SUMMARY:Запись на прием — Мария",
	} {
		if !strings.Contains(icsBody, want) {
			t.Errorf("ICS missing %q:\n%s", want, icsBody)
		}
	}

	// 3. Real SSE streaming for chat and order tracker
	srv.SetSSEKeepaliveInterval(40 * time.Millisecond)
	ts := httptest.NewServer(srv.Router)
	defer ts.Close()

	chatCtx, chatCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer chatCancel()
	chatReq, _ := http.NewRequestWithContext(chatCtx, http.MethodGet, ts.URL+"/api/chat/sse", nil)
	chatResp, err := ts.Client().Do(chatReq)
	if err != nil {
		t.Fatalf("connect chat SSE: %v", err)
	}
	defer chatResp.Body.Close()

	var chatCookie *http.Cookie
	for _, c := range chatResp.Cookies() {
		if c.Name == "sitecraft_chat_sid" {
			chatCookie = c
			break
		}
	}
	if chatCookie == nil || !chatCookie.HttpOnly {
		t.Fatalf("expected HttpOnly sitecraft_chat_sid cookie from /api/chat/sse, got %+v", chatResp.Cookies())
	}

	chatReader := bufio.NewReader(chatResp.Body)
	readUntil := func(r *bufio.Reader, needle string) string {
		var collected strings.Builder
		for {
			line, err := r.ReadString('\n')
			collected.WriteString(line)
			if strings.Contains(collected.String(), needle) {
				return collected.String()
			}
			if err != nil {
				t.Fatalf("SSE read failed before finding %q (got %q): %v", needle, collected.String(), err)
			}
		}
	}

	_ = readUntil(chatReader, "data: connected")

	msgForm := url.Values{"message": {"Привет <script>x</script>"}}
	sendReq, err := http.NewRequestWithContext(ctx, http.MethodPost, ts.URL+"/api/chat/send", strings.NewReader(msgForm.Encode()))
	if err != nil {
		t.Fatalf("NewRequestWithContext /api/chat/send: %v", err)
	}
	sendReq.AddCookie(chatCookie)
	sendReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	sendResp, err := ts.Client().Do(sendReq)
	if err != nil {
		t.Fatalf("POST /api/chat/send: %v", err)
	}
	_ = sendResp.Body.Close()

	chatFrame := readUntil(chatReader, "&lt;script&gt;x&lt;/script&gt;")
	if !strings.Contains(chatFrame, "event: chat-message") {
		t.Errorf("expected chat-message SSE event, got: %s", chatFrame)
	}
	_ = readUntil(chatReader, ": keepalive")
	chatCancel()

	// Tracker SSE
	_, _ = srv.Queries.CreateOrder(ctx, db.CreateOrderParams{
		ID:           "ord-sse-id",
		OrderCode:    "ORD-SSE1",
		ClientName:   "Павел",
		ItemTitle:    "Ремонт",
		CurrentStage: "received",
		TotalAmount:  5000,
	})
	trkCtx, trkCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer trkCancel()
	trkReq, _ := http.NewRequestWithContext(trkCtx, http.MethodGet, ts.URL+"/api/track/sse/ORD-SSE1", nil)
	trkResp, err := ts.Client().Do(trkReq)
	if err != nil {
		t.Fatalf("connect track SSE: %v", err)
	}
	defer trkResp.Body.Close()

	trkReader := bufio.NewReader(trkResp.Body)
	_ = readUntil(trkReader, `"current_stage":"received"`)

	srv.EventBus.Publish(ctx, events.OrderUpdatedEvent{
		OrderCode:    "ORD-SSE1",
		CurrentStage: "ready",
		IsPaid:       true,
	})
	trkUpdate := readUntil(trkReader, `"current_stage":"ready"`)
	if !strings.Contains(trkUpdate, "event: order-update") {
		t.Errorf("expected order-update SSE event, got: %s", trkUpdate)
	}
	trkCancel()

	// 4. Protected /fleet dashboard with real fleet_sites directory data
	unauthFleet := httptest.NewRecorder()
	srv.Router.ServeHTTP(unauthFleet, httptest.NewRequest(http.MethodGet, "/fleet", nil))
	if unauthFleet.Code != http.StatusSeeOther || unauthFleet.Header().Get("Location") != "/admin/login" {
		t.Errorf("expected /fleet without auth to redirect 303 -> /admin/login, got %d (%s)", unauthFleet.Code, unauthFleet.Header().Get("Location"))
	}

	fleetDir := t.TempDir()
	t.Setenv("SITECRAFT_FLEET_DIR", fleetDir)

	site1Dir := filepath.Join(fleetDir, "alpha-law")
	site2Dir := filepath.Join(fleetDir, "beta-auto")
	_ = os.MkdirAll(site1Dir, 0o750)
	_ = os.MkdirAll(site2Dir, 0o750)
	_ = os.WriteFile(filepath.Join(site1Dir, "site.env"), []byte("SITE_ID=alpha-law\nPRESET=legal\nPORT=8091\nCREATED_AT=2026-11-30\n"), 0600)
	_ = os.WriteFile(filepath.Join(site1Dir, "app.pid"), []byte(strconv.Itoa(os.Getpid())+"\n"), 0600)
	_ = os.WriteFile(filepath.Join(site2Dir, "site.env"), []byte("SITE_ID=beta-auto\nPRESET=auto\nPORT=8092\nCREATED_AT=2026-11-30\n"), 0600)

	adminCtx, _, _ := newAdminSessionAndCSRF(t, srv)
	authFleet := httptest.NewRecorder()
	srv.Router.ServeHTTP(authFleet, httptest.NewRequest(http.MethodGet, "/fleet", nil).WithContext(adminCtx))
	if authFleet.Code != http.StatusOK {
		t.Fatalf("authenticated GET /fleet failed: %d", authFleet.Code)
	}
	fleetHTML := authFleet.Body.String()
	for _, want := range []string{"alpha-law", "beta-auto", "legal", "auto", "8091", "8092", "В сети"} {
		if !strings.Contains(fleetHTML, want) {
			t.Errorf("fleet dashboard missing %q", want)
		}
	}
}

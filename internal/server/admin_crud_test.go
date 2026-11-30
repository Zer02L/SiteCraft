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

	// Toggle publish
	toggleReq := httptest.NewRequest(http.MethodPost, "/admin/reviews/"+created.ID+"/toggle", nil)
	attachCSRF(toggleReq, csrfCookie, csrfToken)
	toggleRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(toggleRR, toggleReq.WithContext(adminCtx))
	if toggleRR.Code != http.StatusOK {
		t.Fatalf("expected 200 on review toggle, got %d: %s", toggleRR.Code, toggleRR.Body.String())
	}

	revs, err := srv.Queries.ListReviews(context.Background())
	if err != nil || len(revs) == 0 {
		t.Fatalf("expected published review in ListReviews, err=%v len=%d", err, len(revs))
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

	// Delete
	delReq := httptest.NewRequest(http.MethodDelete, "/admin/reviews/"+created.ID, nil)
	attachCSRF(delReq, csrfCookie, csrfToken)
	delRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(delRR, delReq.WithContext(adminCtx))
	if delRR.Code != http.StatusOK {
		t.Fatalf("expected 200 on review delete, got %d: %s", delRR.Code, delRR.Body.String())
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

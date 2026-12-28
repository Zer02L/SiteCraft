package server_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"sitecraft/internal/models"
	"sitecraft/internal/notifications"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestPhase4_LeadsABAnalyticsAndNotificationRetry(t *testing.T) {
	srv, sqlDB := setupTestServer(t)
	defer func() { _ = sqlDB.Close() }()
	adminCtx, csrfCookie, csrfToken := newAdminSessionAndCSRF(t, srv)
	ctx := context.Background()

	// Seed leads with A/B variants and UTM sources
	leadA, err := srv.Repo.CreateLead(ctx, models.Lead{
		Name:   "Анна",
		Phone:  "+79990001122",
		Status: "новая",
		Payload: map[string]interface{}{
			"ab_variant": "A",
			"utm_source": "yandex",
		},
	})
	if err != nil {
		t.Fatalf("create leadA: %v", err)
	}
	if _, err := srv.Repo.CreateLead(ctx, models.Lead{
		Name:   "Борис",
		Phone:  "+79990003344",
		Status: "новая",
		Payload: map[string]interface{}{
			"ab_variant": "B",
			"utm_source": "google",
		},
	}); err != nil {
		t.Fatalf("create leadB: %v", err)
	}

	// Verify A/B analytics and UTM stats appear in leads tab
	leadsRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(leadsRR, httptest.NewRequest(http.MethodGet, "/admin/tab/leads", nil).WithContext(adminCtx))
	leadsHTML := leadsRR.Body.String()
	if leadsRR.Code != http.StatusOK || !strings.Contains(leadsHTML, "A/B тест") || !strings.Contains(leadsHTML, "yandex") || !strings.Contains(leadsHTML, "google") {
		t.Fatalf("expected A/B and UTM analytics on /admin/tab/leads, code=%d", leadsRR.Code)
	}

	// Configure webhook pointing to a synthetic public HTTPS endpoint via mock transport
	var failFirst atomic.Bool
	failFirst.Store(true)
	mockClient := &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			code := http.StatusOK
			if failFirst.Load() {
				code = http.StatusInternalServerError
			}
			return &http.Response{
				StatusCode: code,
				Body:       http.NoBody,
				Header:     make(http.Header),
				Request:    req,
			}, nil
		}),
	}
	reset := notifications.SetHTTPClient(mockClient)
	defer reset()

	st, _ := srv.Repo.GetSiteSettings(ctx)
	st.WebhookURL = "https://crm.example.test/webhook"
	_ = srv.Repo.UpsertSiteSettings(ctx, st)

	if err := (&notifications.WebhookNotifier{Repo: srv.Repo}).NotifyLead(ctx, st, leadA); err == nil {
		t.Fatalf("expected initial webhook failure")
	}

	// Notification logs panel renders failed entry with retry button
	logsRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(logsRR, httptest.NewRequest(http.MethodGet, "/admin/notifications/logs", nil).WithContext(adminCtx))
	if logsRR.Code != http.StatusOK || !strings.Contains(logsRR.Body.String(), "Повторить отправку") {
		t.Fatalf("expected retry button in notification logs panel, code=%d body=%s", logsRR.Code, logsRR.Body.String())
	}

	logs, _ := srv.Repo.ListNotificationLogs(ctx, 5)
	if len(logs) == 0 || logs[0].Status != "error" {
		t.Fatalf("expected error notification log, got %+v", logs)
	}

	// Retry after webhook recovers -> records ok
	failFirst.Store(false)
	retryReq := httptest.NewRequest(http.MethodPost, "/admin/notifications/"+logs[0].ID+"/retry", nil)
	attachCSRF(retryReq, csrfCookie, csrfToken)
	retryRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(retryRR, retryReq.WithContext(adminCtx))
	if retryRR.Code != http.StatusOK {
		t.Fatalf("retry failed: %d", retryRR.Code)
	}
	logsAfter, _ := srv.Repo.ListNotificationLogs(ctx, 5)
	if len(logsAfter) < 2 || logsAfter[0].Status != "ok" {
		t.Fatalf("expected latest log status=ok after retry, got %+v", logsAfter)
	}
}

func TestAdminMediaTab_UsageIndexCountsPerRecord(t *testing.T) {
	srv, sqlDB := setupTestServer(t)
	defer func() { _ = sqlDB.Close() }()
	adminCtx, _, _ := newAdminSessionAndCSRF(t, srv)
	ctx := context.Background()

	imgName := "used-hero.png"
	if err := os.WriteFile(filepath.Join(srv.Media.OriginalsDir(), imgName), []byte("fake"), 0o600); err != nil {
		t.Fatalf("write test media: %v", err)
	}
	if err := srv.Repo.SaveArticle(ctx, models.ArticleItem{
		Title:       "Media Ref",
		Slug:        "media-ref",
		CoverImage:  "/media/raw/" + imgName,
		Content:     "<p>/media/raw/" + imgName + "</p>",
		IsPublished: true,
	}); err != nil {
		t.Fatalf("SaveArticle: %v", err)
	}
	if _, err := srv.Repo.CreatePageBlock(ctx, models.PageBlock{
		Type:    "hero",
		Title:   "Hero " + imgName,
		Content: "also " + imgName,
		Order:   1,
		Active:  true,
	}); err != nil {
		t.Fatalf("CreatePageBlock: %v", err)
	}

	rr := httptest.NewRecorder()
	srv.Router.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/admin/tab/media", nil).WithContext(adminCtx))
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rr.Code)
	}
	body := rr.Body.String()
	// 1 article + 1 block = 2 usages (not 4 from counting multiple fields on the same record).
	if !strings.Contains(body, imgName) || !strings.Contains(body, "Используется (2)") {
		t.Fatalf("expected %s with usage count 2 in media tab HTML, got snippet: %s", imgName, body)
	}
}

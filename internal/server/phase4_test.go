package server_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"sitecraft/internal/models"
	"sitecraft/internal/notifications"
)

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

	// Configure webhook pointing to mock server: first fails 500, retry succeeds 200
	var failFirst atomic.Bool
	failFirst.Store(true)
	hookSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if failFirst.Load() {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer hookSrv.Close()

	reset := notifications.SetHTTPClient(hookSrv.Client())
	defer reset()

	st, _ := srv.Repo.GetSiteSettings(ctx)
	st.WebhookURL = hookSrv.URL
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

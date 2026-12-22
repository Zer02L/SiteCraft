package notifications

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"sitecraft/internal/models"
	"sitecraft/internal/testutil"
)

func TestWebhookNotifier_LogsErrorAndPrunesTo100(t *testing.T) {
	repo, _, _ := testutil.NewTestRepo(t)
	ctx := context.Background()

	reset := SetHTTPClient(&http.Client{
		Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusInternalServerError,
				Body:       io.NopCloser(bytes.NewReader([]byte("boom"))),
				Header:     make(http.Header),
			}, nil
		}),
	})
	defer reset()

	wn := &WebhookNotifier{Repo: repo}
	err := wn.NotifyLead(ctx, models.SiteSettings{WebhookURL: "https://crm.example.test/hook"}, models.Lead{ID: "lead-1", Name: "Иван"})
	if err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatalf("expected 500 webhook error, got %v", err)
	}

	logs, err := repo.ListNotificationLogs(ctx, 20)
	if err != nil || len(logs) != 1 {
		t.Fatalf("expected 1 notification log, got %d (err=%v)", len(logs), err)
	}
	if logs[0].Channel != "webhook" || logs[0].Status != "error" || !strings.Contains(logs[0].ErrorMessage, "500") {
		t.Fatalf("unexpected notification log: %+v", logs[0])
	}

	// Ring buffer pruning caps rows at 100
	for i := range 115 {
		if _, err := repo.RecordNotificationLog(ctx, fmt.Sprintf("lead-%d", i), "webhook", "ok", ""); err != nil {
			t.Fatalf("RecordNotificationLog #%d: %v", i, err)
		}
	}
	allLogs, err := repo.ListNotificationLogs(ctx, 100)
	if err != nil {
		t.Fatalf("ListNotificationLogs: %v", err)
	}
	if len(allLogs) != 100 {
		t.Fatalf("expected ring buffer capped at 100 rows, got %d", len(allLogs))
	}
}

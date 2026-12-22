package data_test

import (
	"context"
	"path/filepath"
	"testing"

	"sitecraft/internal/data"
	"sitecraft/internal/db"
	"sitecraft/internal/models"
)

func TestLeadPayloadRoundTrip(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "leads_payload.db")
	sqlDB, queries, err := db.Open(dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = sqlDB.Close() }()

	repo := data.NewRepository(sqlDB, queries)
	ctx := context.Background()

	wantPayload := map[string]interface{}{
		"utm_source":   "yandex",
		"utm_campaign": "spring_sale",
		"ab_variant":   "B",
		"quiz_summary": map[string]interface{}{
			"estimated_price":   float64(15000),
			"preferred_contact": "Telegram",
		},
	}

	created, err := repo.CreateLead(ctx, models.Lead{
		Name:    "Анна",
		Phone:   "+79990001122",
		Source:  "quiz",
		Payload: wantPayload,
	})
	if err != nil {
		t.Fatalf("create lead: %v", err)
	}

	leads, err := repo.GetLeads(ctx)
	if err != nil {
		t.Fatalf("get leads: %v", err)
	}
	if len(leads) != 1 {
		t.Fatalf("expected 1 lead, got %d", len(leads))
	}
	got := leads[0]
	if got.ID != created.ID {
		t.Fatalf("expected ID %s, got %s", created.ID, got.ID)
	}
	if got.Payload["utm_source"] != "yandex" {
		t.Errorf("expected utm_source=yandex, got %v", got.Payload["utm_source"])
	}
	if got.Payload["utm_campaign"] != "spring_sale" {
		t.Errorf("expected utm_campaign=spring_sale, got %v", got.Payload["utm_campaign"])
	}
	if got.Payload["ab_variant"] != "B" {
		t.Errorf("expected ab_variant=B, got %v", got.Payload["ab_variant"])
	}
	qMap, ok := got.Payload["quiz_summary"].(map[string]interface{})
	if !ok || qMap["preferred_contact"] != "Telegram" {
		t.Errorf("expected quiz_summary with preferred_contact=Telegram, got %v", got.Payload["quiz_summary"])
	}
}

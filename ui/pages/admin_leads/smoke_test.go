package admin_leads_test

import (
	"bytes"
	"context"
	"testing"

	"sitecraft/internal/models"
	"sitecraft/ui/pages/admin_leads"
)

func TestAdminLeadsRenderAndHelpersSmoke(t *testing.T) {
	ctx := context.Background()

	if got := admin_leads.FormatPhoneMask("89991234567"); got != "+7 (999) 123-45-67" {
		t.Fatalf("FormatPhoneMask got %q", got)
	}
	if got := admin_leads.FormatPhoneMask("12345"); got != "12345" {
		t.Fatalf("FormatPhoneMask short got %q", got)
	}
	if got := admin_leads.FormatWhatsAppPhone("8 (999) 123-45-67"); got != "79991234567" {
		t.Fatalf("FormatWhatsAppPhone got %q", got)
	}
	if got := admin_leads.GetInitials("Иван Петров"); got != "ИП" {
		t.Fatalf("GetInitials two words got %q", got)
	}
	if got := admin_leads.GetInitials("А"); got != "А" {
		t.Fatalf("GetInitials single rune got %q", got)
	}
	if got := admin_leads.GetInitials(""); got != "ЛД" {
		t.Fatalf("GetInitials empty got %q", got)
	}

	dto := admin_leads.BuildLeadDetailDTO(models.Lead{
		ID:    "l1",
		Name:  "Анна Смирнова",
		Phone: "+79991112233",
		Payload: map[string]interface{}{
			"comment":      "Нужен расчёт",
			"utm_source":   "yandex",
			"utm_campaign": "spring",
			"quiz_summary": map[string]interface{}{"estimated_price": "15000"},
		},
	})
	if dto.Status != "новая" || dto.Initials != "АС" || dto.QuizPrice != "15000" {
		t.Fatalf("unexpected BuildLeadDetailDTO: %+v", dto)
	}
	if js := admin_leads.BuildLeadDetailJSON(models.Lead{ID: "l1", Name: "Анна"}); js == "" || js[0] != '{' {
		t.Fatalf("unexpected BuildLeadDetailJSON: %q", js)
	}

	var buf bytes.Buffer
	if err := admin_leads.LeadDetailDialog().Render(ctx, &buf); err != nil {
		t.Fatalf("LeadDetailDialog render: %v", err)
	}
	if buf.Len() == 0 {
		t.Fatal("LeadDetailDialog rendered empty HTML")
	}

	buf.Reset()
	leads := []models.Lead{{ID: "l1", Name: "Анна", Status: "новая"}}
	if err := admin_leads.LeadsToolbar(leads, 1, 2, 3).Render(ctx, &buf); err != nil {
		t.Fatalf("LeadsToolbar render: %v", err)
	}
	if buf.Len() == 0 {
		t.Fatal("LeadsToolbar rendered empty HTML")
	}
}

package sections_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"sitecraft/internal/models"
	"sitecraft/ui/sections"
)

func TestSectionsRender(t *testing.T) {
	ctx := context.Background()
	services := []models.ServiceItem{
		{ID: "s1", Title: "Ремонт", Price: "5000 ₽", Description: "Быстро"},
	}
	reviews := []models.ReviewItem{
		{ID: "r1", AuthorName: "Анна", Rating: 5, Comment: "Отлично"},
	}

	var buf bytes.Buffer
	if err := sections.Features("main", nil).Render(ctx, &buf); err != nil {
		t.Fatalf("Features render: %v", err)
	}
	buf.Reset()

	if err := sections.Services(services, models.SiteSettings{}).Render(ctx, &buf); err != nil {
		t.Fatalf("Services render: %v", err)
	}
	if !strings.Contains(buf.String(), "Ремонт") {
		t.Fatalf("expected service title in Services output")
	}
	buf.Reset()

	if err := sections.Reviews("main", reviews).Render(ctx, &buf); err != nil {
		t.Fatalf("Reviews render: %v", err)
	}
	if !strings.Contains(buf.String(), "Анна") {
		t.Fatalf("expected author name in Reviews output")
	}
	buf.Reset()

	if err := sections.MapFrame("https://yandex.ru/map-widget/v1/", "Карта").Render(ctx, &buf); err != nil {
		t.Fatalf("MapFrame render: %v", err)
	}
	if !strings.Contains(buf.String(), "iframe") {
		t.Fatalf("expected iframe in MapFrame output")
	}
}

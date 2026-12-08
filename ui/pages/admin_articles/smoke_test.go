package admin_articles_test

import (
	"bytes"
	"context"
	"testing"

	"sitecraft/internal/models"
	"sitecraft/ui/pages/admin_articles"
)

func TestSEOPreviewModalSmoke(t *testing.T) {
	ctx := context.Background()
	cases := []models.ArticleItem{
		{},
		{
			ID:             "a1",
			Title:          "Тестовая статья",
			Slug:           "testovaya-statya",
			Excerpt:        "Краткое описание",
			SEOTitle:       "SEO Заголовок",
			SEODescription: "SEO Описание",
			PublishedAt:    "2026-12-01",
			CoverImage:     "/media/raw/cover.webp",
		},
	}

	for i, item := range cases {
		var buf bytes.Buffer
		if err := admin_articles.SEOPreviewModal(item).Render(ctx, &buf); err != nil {
			t.Fatalf("case %d render failed: %v", i, err)
		}
		if buf.Len() == 0 {
			t.Fatalf("case %d rendered empty HTML", i)
		}
	}
}

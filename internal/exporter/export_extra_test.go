package exporter

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sitecraft/internal/models"
	"sitecraft/internal/testutil"
)

func TestExportStaticSite_WithArticlesAndAssets(t *testing.T) {
	repo, _, _ := testutil.NewTestRepo(t)
	ctx := context.Background()

	if err := repo.SaveArticle(ctx, models.ArticleItem{
		ID:          "art-export-1",
		Title:       "Экспортная статья",
		Slug:        "export-article",
		Excerpt:     "Краткое описание",
		Content:     "<p>Контент статьи для статики</p>",
		AuthorName:  "Редакция",
		PublishedAt: "2026-01-15",
		IsPublished: true,
	}); err != nil {
		t.Fatalf("SaveArticle: %v", err)
	}

	outDir := filepath.Join(t.TempDir(), "dist")
	if err := ExportStaticSite(repo, outDir); err != nil {
		t.Fatalf("ExportStaticSite failed: %v", err)
	}

	for _, rel := range []string{
		"index.html",
		"blog/index.html",
		"blog/export-article/index.html",
		"assets/styles.css",
	} {
		data, err := os.ReadFile(filepath.Join(outDir, rel))
		if err != nil {
			t.Fatalf("expected %s to exist: %v", rel, err)
		}
		if len(data) == 0 {
			t.Fatalf("expected %s to be non-empty", rel)
		}
	}

	artHTML, _ := os.ReadFile(filepath.Join(outDir, "blog/export-article/index.html"))
	if !strings.Contains(string(artHTML), "Экспортная статья") {
		t.Fatalf("expected article title in exported HTML")
	}
}

package exporter

import (
	"context"
	"encoding/xml"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sitecraft/internal/models"
	"sitecraft/internal/testutil"
)

func TestExportStaticSiteWithOptions_FullOutput(t *testing.T) {
	repo, _, _ := testutil.NewTestRepo(t)
	ctx := context.Background()

	st, _ := repo.GetSiteSettings(ctx)
	st.SiteName = "Export Pro"
	st.EnableBlog = true
	st.EnableCareers = true
	st.EnableTracker = true
	if err := repo.UpsertSiteSettings(ctx, st); err != nil {
		t.Fatalf("UpsertSiteSettings: %v", err)
	}

	if err := repo.SaveArticle(ctx, models.ArticleItem{
		ID:          "art-v2",
		Title:       "SSG Article",
		Slug:        "ssg-article",
		Content:     "<p>Body</p>",
		PublishedAt: "2026-01-10",
		IsPublished: true,
	}); err != nil {
		t.Fatalf("SaveArticle: %v", err)
	}

	pubPage, err := repo.CreatePage(ctx, "remont-akpp", "Ремонт АКПП", "Ремонт АКПП SEO", "Описание", 1)
	if err != nil {
		t.Fatalf("CreatePage pub: %v", err)
	}
	if _, err := repo.CreatePageBlock(ctx, models.PageBlock{
		PageID: pubPage.ID,
		Type:   "rich_text",
		Title:  "Контент",
		Active: true,
	}); err != nil {
		t.Fatalf("CreatePageBlock: %v", err)
	}
	if _, err := repo.CreatePage(ctx, "secret-draft", "Черновик", "", "", 0); err != nil {
		t.Fatalf("CreatePage draft: %v", err)
	}

	mediaDir := t.TempDir()
	origDir := filepath.Join(mediaDir, "originals")
	cacheSM := filepath.Join(mediaDir, "cache", "320x240")
	if err := os.MkdirAll(origDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(cacheSM, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(origDir, "photo.png"), []byte("ORIG"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cacheSM, "photo.png"), []byte("SM"), 0o600); err != nil {
		t.Fatal(err)
	}

	outDir := filepath.Join(t.TempDir(), "dist")
	if err := ExportStaticSiteWithOptions(repo, outDir, ExportOptions{
		BaseURL:  "https://example.ru",
		MediaDir: mediaDir,
	}); err != nil {
		t.Fatalf("ExportStaticSiteWithOptions: %v", err)
	}

	for _, rel := range []string{
		"index.html",
		"blog/index.html",
		"blog/ssg-article/index.html",
		"privacy/index.html",
		"terms/index.html",
		"careers/index.html",
		"shop/index.html",
		"remont-akpp/index.html",
		"sitemap.xml",
		"robots.txt",
		"assets/styles.css",
		"media/raw/photo.png",
		"media/sm/photo.png",
	} {
		data, err := os.ReadFile(filepath.Join(outDir, rel))
		if err != nil || len(data) == 0 {
			t.Errorf("expected non-empty %s (err=%v)", rel, err)
		}
	}

	if _, err := os.Stat(filepath.Join(outDir, "secret-draft", "index.html")); !os.IsNotExist(err) {
		t.Errorf("draft page must not be exported")
	}

	smBytes, err := os.ReadFile(filepath.Join(outDir, "sitemap.xml"))
	if err != nil {
		t.Fatalf("read sitemap: %v", err)
	}
	var parsed sitemapURLSet
	if err := xml.Unmarshal(smBytes, &parsed); err != nil {
		t.Fatalf("invalid sitemap XML: %v", err)
	}
	smText := string(smBytes)
	if !strings.Contains(smText, "https://example.ru/remont-akpp") || strings.Contains(smText, "secret-draft") {
		t.Errorf("unexpected sitemap contents: %s", smText)
	}

	robots, _ := os.ReadFile(filepath.Join(outDir, "robots.txt"))
	if !strings.Contains(string(robots), "Sitemap: https://example.ru/sitemap.xml") {
		t.Errorf("expected sitemap directive in robots.txt, got: %s", string(robots))
	}
}

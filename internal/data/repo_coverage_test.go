package data_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"sitecraft/internal/data"
	"sitecraft/internal/db"
	"sitecraft/internal/models"
)

func openCoverageRepo(t *testing.T) *data.Repository {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "cover.db")
	conn, queries, err := db.Open("file:" + dbPath + "?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() {
		_ = conn.Close()
	})
	return data.NewRepository(conn, queries)
}

func TestRepositoryCoverage_ArticlesServicesBlocksAndPresets(t *testing.T) {
	repo := openCoverageRepo(t)
	ctx := context.Background()

	// 1. Articles lifecycle (create, update, toggle, soft delete, trash, restore, permanent delete, empty trash)
	a1 := models.ArticleItem{
		ID:          "art-cov-1",
		Title:       "Статья 1",
		Slug:        "statya-1",
		Content:     "<p>Текст</p><script>evil()</script>",
		IsPublished: true,
		PublishedAt: "2026-01-01",
		Tags:        []string{"go", "web"},
	}
	if err := repo.SaveArticle(ctx, a1); err != nil {
		t.Fatalf("SaveArticle insert: %v", err)
	}
	a1.Title = "Статья 1 обновлённая"
	if err := repo.SaveArticle(ctx, a1); err != nil {
		t.Fatalf("SaveArticle update: %v", err)
	}
	if got, err := repo.GetArticleByID(ctx, a1.ID); err != nil || got.Title != a1.Title {
		t.Fatalf("GetArticleByID = (%+v, %v)", got, err)
	}
	if _, err := repo.GetArticles(ctx); err != nil {
		t.Fatalf("GetArticles: %v", err)
	}
	if _, err := repo.GetAllArticles(ctx); err != nil {
		t.Fatalf("GetAllArticles: %v", err)
	}
	if err := repo.ToggleArticle(ctx, a1.ID); err != nil {
		t.Fatalf("ToggleArticle: %v", err)
	}
	if err := repo.SoftDeleteArticle(ctx, a1.ID); err != nil {
		t.Fatalf("SoftDeleteArticle: %v", err)
	}
	if trashed, err := repo.GetTrashedArticles(ctx); err != nil || len(trashed) == 0 {
		t.Fatalf("GetTrashedArticles = (%d, %v)", len(trashed), err)
	}
	if err := repo.RestoreArticle(ctx, a1.ID); err != nil {
		t.Fatalf("RestoreArticle: %v", err)
	}
	if err := repo.DeleteArticlePermanent(ctx, a1.ID); err != nil {
		t.Fatalf("DeleteArticlePermanent: %v", err)
	}
	_ = repo.SaveArticle(ctx, models.ArticleItem{ID: "art-cov-2", Title: "Trash", Slug: "trash-cov"})
	_ = repo.SoftDeleteArticle(ctx, "art-cov-2")
	if err := repo.EmptyArticlesTrash(ctx); err != nil {
		t.Fatalf("EmptyArticlesTrash: %v", err)
	}

	// 2. Services lifecycle (save with auto-ID, update, toggle, swap, soft delete, restore, permanent delete, empty trash)
	if err := repo.SaveService(ctx, models.ServiceItem{Title: "Услуга A", Price: "1000 ₽", Order: 1, Active: true}); err != nil {
		t.Fatalf("SaveService s1: %v", err)
	}
	if err := repo.SaveService(ctx, models.ServiceItem{Title: "Услуга B", Price: "2000 ₽", Order: 2, Active: true}); err != nil {
		t.Fatalf("SaveService s2: %v", err)
	}
	allSvc, err := repo.GetAllServices(ctx)
	if err != nil || len(allSvc) < 2 {
		t.Fatalf("GetAllServices = (%d, %v)", len(allSvc), err)
	}
	s1 := allSvc[len(allSvc)-2]
	s2 := allSvc[len(allSvc)-1]
	s1.Price = "1500 ₽"
	if err := repo.SaveService(ctx, s1); err != nil {
		t.Fatalf("SaveService update s1: %v", err)
	}
	if got, err := repo.GetServiceByID(ctx, s1.ID); err != nil || got.Price != "1500 ₽" {
		t.Fatalf("GetServiceByID = (%+v, %v)", got, err)
	}
	if _, err := repo.GetServices(ctx); err != nil {
		t.Fatalf("GetServices: %v", err)
	}
	if err := repo.ToggleService(ctx, s1.ID); err != nil {
		t.Fatalf("ToggleService: %v", err)
	}
	if err := repo.SwapServiceOrder(ctx, s1.ID, 1, s2.ID, 2); err != nil {
		t.Fatalf("SwapServiceOrder: %v", err)
	}
	if err := repo.SoftDeleteService(ctx, s1.ID); err != nil {
		t.Fatalf("SoftDeleteService: %v", err)
	}
	if trashed, err := repo.GetTrashedServices(ctx); err != nil || len(trashed) == 0 {
		t.Fatalf("GetTrashedServices = (%d, %v)", len(trashed), err)
	}
	if err := repo.RestoreService(ctx, s1.ID); err != nil {
		t.Fatalf("RestoreService: %v", err)
	}
	if err := repo.DeleteServicePermanent(ctx, s1.ID); err != nil {
		t.Fatalf("DeleteServicePermanent: %v", err)
	}
	_ = repo.SoftDeleteService(ctx, s2.ID)
	if err := repo.EmptyServicesTrash(ctx); err != nil {
		t.Fatalf("EmptyServicesTrash: %v", err)
	}

	// 3. Page & Blocks lifecycle + sanitization + order swap/reorder
	if _, err := repo.CreatePage(ctx, "promo", "Промо", "SEO", "Desc", 1); err != nil {
		t.Fatalf("CreatePage: %v", err)
	}
	b1, err := repo.CreatePageBlock(ctx, models.PageBlock{
		ID:      "blk-cov-1",
		Type:    "html",
		Title:   "Custom HTML",
		Content: `<p>Safe</p><script>alert(1)</script>`,
		Order:   1,
		Active:  true,
		Payload: map[string]interface{}{"variant": "default"},
	})
	if err != nil {
		t.Fatalf("CreatePageBlock b1: %v", err)
	}
	if strings.Contains(strings.ToLower(b1.Content), "<script") {
		t.Fatalf("CreatePageBlock did not sanitize HTML block content: %q", b1.Content)
	}
	b2, err := repo.CreatePageBlock(ctx, models.PageBlock{
		ID:     "blk-cov-2",
		Type:   "features",
		Title:  "Features",
		Order:  2,
		Active: true,
	})
	if err != nil {
		t.Fatalf("CreatePageBlock b2: %v", err)
	}
	b1.Content = `<p>Updated</p><iframe src="https://evil.test"></iframe>`
	if err := repo.UpdatePageBlock(ctx, b1); err != nil {
		t.Fatalf("UpdatePageBlock: %v", err)
	}
	gotBlk, err := repo.GetPageBlockByID(ctx, b1.ID)
	if err != nil || strings.Contains(strings.ToLower(gotBlk.Content), "<iframe") {
		t.Fatalf("GetPageBlockByID / sanitization failed: (%+v, %v)", gotBlk, err)
	}
	if err := repo.TogglePageBlock(ctx, b1.ID); err != nil {
		t.Fatalf("TogglePageBlock: %v", err)
	}
	if err := repo.SwapPageBlockOrder(ctx, b1.ID, 1, b2.ID, 2); err != nil {
		t.Fatalf("SwapPageBlockOrder: %v", err)
	}
	if err := repo.ReorderPageBlocks(ctx, []string{b2.ID, b1.ID}); err != nil {
		t.Fatalf("ReorderPageBlocks: %v", err)
	}
	if _, err := repo.GetPageBlocks(ctx); err != nil {
		t.Fatalf("GetPageBlocks: %v", err)
	}
	if _, err := repo.GetAllPageBlocks(ctx); err != nil {
		t.Fatalf("GetAllPageBlocks: %v", err)
	}
	if err := repo.DeletePageBlock(ctx, b1.ID); err != nil {
		t.Fatalf("DeletePageBlock: %v", err)
	}

	// 4. Leads, Reviews, Settings, Content & Preset application
	lead, err := repo.CreateLead(ctx, models.Lead{
		ID:     "lead-cov-1",
		Name:   "Олег",
		Phone:  "+79990001122",
		Source: "form",
	})
	if err != nil {
		t.Fatalf("CreateLead: %v", err)
	}
	if err := repo.UpdateLeadStatus(ctx, lead.ID, "выполнена"); err != nil {
		t.Fatalf("UpdateLeadStatus: %v", err)
	}
	if leads, err := repo.GetLeads(ctx); err != nil || len(leads) == 0 {
		t.Fatalf("GetLeads = (%d, %v)", len(leads), err)
	}
	if _, err := repo.GetAllReviews(ctx); err != nil {
		t.Fatalf("GetAllReviews: %v", err)
	}
	if err := repo.UpsertSiteSettings(ctx, models.SiteSettings{
		SiteName: "SiteCraft Cover", Theme: "tech", EnableBlog: true, EnableCart: true,
	}); err != nil {
		t.Fatalf("UpsertSiteSettings: %v", err)
	}
	if err := repo.UpdateSiteTheme(ctx, "medical"); err != nil {
		t.Fatalf("UpdateSiteTheme: %v", err)
	}
	if _, err := repo.GetSiteSettings(ctx); err != nil {
		t.Fatalf("GetSiteSettings: %v", err)
	}
	if err := repo.UpsertSiteContent(ctx, models.SiteContent{
		HeroTitle: "Cover Title", HeroSubtitle: "Cover Sub", Phone1: "+7 495 000-00-00",
	}); err != nil {
		t.Fatalf("UpsertSiteContent: %v", err)
	}
	if _, err := repo.GetSiteContent(ctx); err != nil {
		t.Fatalf("GetSiteContent: %v", err)
	}
	if err := repo.ApplyPreset(ctx, "presets/b2c_auto.json"); err != nil {
		t.Fatalf("ApplyPreset(presets/b2c_auto.json): %v", err)
	}

	// 5. Redirects, Booking metadata & Reviews coverage
	if got := data.NormalizeRedirectPath("https://example.com/old-page/?utm_source=x"); got == "" {
		t.Fatal("NormalizeRedirectPath returned empty")
	}
	if p := data.NewArticleHTMLPolicy(); p == nil {
		t.Fatal("NewArticleHTMLPolicy returned nil")
	}
	redir, err := repo.CreateRedirect(ctx, models.RedirectRule{
		ID:         "redir-cov-1",
		SourcePath: "/old-cov",
		TargetPath: "/new-cov",
		StatusCode: 301,
	})
	if err != nil {
		t.Fatalf("CreateRedirect: %v", err)
	}
	if _, err := repo.UpsertRedirect(ctx, models.RedirectRule{
		SourcePath: "/old-cov-2",
		TargetPath: "/new-cov-2",
		StatusCode: 302,
	}); err != nil {
		t.Fatalf("UpsertRedirect: %v", err)
	}
	if _, err := repo.GetRedirectByID(ctx, redir.ID); err != nil {
		t.Fatalf("GetRedirectByID: %v", err)
	}
	if list, err := repo.ListRedirects(ctx); err != nil || len(list) == 0 {
		t.Fatalf("ListRedirects = (%d, %v)", len(list), err)
	}
	if cnt, err := repo.CountRedirects(ctx); err != nil || cnt < 2 {
		t.Fatalf("CountRedirects = (%d, %v)", cnt, err)
	}
	if m, err := repo.GetRedirectsMap(ctx); err != nil || len(m) == 0 {
		t.Fatalf("GetRedirectsMap = (%d, %v)", len(m), err)
	}
	if found, ok := repo.FindRedirect(ctx, "/old-cov", "/old-cov"); !ok || found.TargetPath != "/new-cov" {
		t.Fatalf("FindRedirect = (%+v, %v)", found, ok)
	}
	if err := repo.DeleteRedirect(ctx, redir.ID); err != nil {
		t.Fatalf("DeleteRedirect: %v", err)
	}
	if _, err := repo.GetResources(ctx); err != nil {
		t.Fatalf("GetResources: %v", err)
	}
	if _, err := repo.GetBranches(ctx); err != nil {
		t.Fatalf("GetBranches: %v", err)
	}
	if _, err := repo.GetVacancies(ctx); err != nil {
		t.Fatalf("GetVacancies: %v", err)
	}
	if _, err := repo.GetBookedSlots(ctx); err != nil {
		t.Fatalf("GetBookedSlots: %v", err)
	}
	if _, err := repo.GetReviews(ctx); err != nil {
		t.Fatalf("GetReviews: %v", err)
	}
}

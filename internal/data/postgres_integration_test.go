package data_test

import (
	"context"
	"os"
	"strings"
	"testing"

	"sitecraft/internal/data"
	"sitecraft/internal/db"
	"sitecraft/internal/models"
)

func postgresTestDSN(t *testing.T) string {
	t.Helper()
	for _, key := range []string{"TEST_POSTGRES_DSN", "DATABASE_URL"} {
		if val := strings.TrimSpace(os.Getenv(key)); val != "" && db.IsPostgresDSN(val) {
			return val
		}
	}
	t.Skip("skipping live PostgreSQL integration test: TEST_POSTGRES_DSN / PostgreSQL DATABASE_URL not set")
	return ""
}

func TestPostgresIntegration_RepositoryCRUDParity(t *testing.T) {
	dsn := postgresTestDSN(t)

	conn, queries, err := db.Open(dsn)
	if err != nil {
		t.Fatalf("db.Open(postgres) failed: %v", err)
	}
	defer conn.Close()

	repo := data.NewRepository(conn, queries)
	ctx := context.Background()

	const (
		artID   = "pg-art-1"
		artSlug = "pg-integration-article"
		svc1ID  = "pg-svc-1"
		svc2ID  = "pg-svc-2"
		blkID   = "pg-blk-1"
		revID   = "pg-rev-1"
		leadID  = "pg-repo-lead-1"
		redirID = "pg-repo-redir-1"
	)

	cleanup := func() {
		_, _ = conn.ExecContext(context.Background(), "DELETE FROM articles WHERE id = $1 OR slug = $2", artID, artSlug)
		_, _ = conn.ExecContext(context.Background(), "DELETE FROM services WHERE id IN ($1, $2)", svc1ID, svc2ID)
		_, _ = conn.ExecContext(context.Background(), "DELETE FROM page_blocks WHERE id = $1", blkID)
		_, _ = conn.ExecContext(context.Background(), "DELETE FROM reviews WHERE id = $1", revID)
		_, _ = conn.ExecContext(context.Background(), "DELETE FROM leads WHERE id = $1", leadID)
		_, _ = conn.ExecContext(context.Background(), "DELETE FROM redirects WHERE id = $1 OR source_path = $2", redirID, "/pg-repo-old")
	}
	cleanup()
	t.Cleanup(cleanup)

	// 1. Settings & Theme
	settings, err := repo.GetSiteSettings(ctx)
	if err != nil {
		t.Fatalf("GetSiteSettings failed: %v", err)
	}
	settings.SiteName = "PG Integration Site"
	settings.Theme = "legal"
	if err := repo.UpsertSiteSettings(ctx, settings); err != nil {
		t.Fatalf("UpsertSiteSettings failed: %v", err)
	}
	if err := repo.UpdateSiteTheme(ctx, "swiss"); err != nil {
		t.Fatalf("UpdateSiteTheme failed: %v", err)
	}
	repo.Cache().InvalidateSettings()
	gotSettings, err := repo.GetSiteSettings(ctx)
	if err != nil {
		t.Fatalf("GetSiteSettings after update failed: %v", err)
	}
	if gotSettings.Theme != "swiss" {
		t.Fatalf("Theme = %q, want swiss", gotSettings.Theme)
	}

	// 2. PageBlocks CRUD
	blk, err := repo.CreatePageBlock(ctx, models.PageBlock{
		ID:      blkID,
		Type:    "rich_text",
		Title:   "PG Block",
		Content: "<p>Safe</p><script>bad()</script>",
		Order:   10,
		Active:  true,
	})
	if err != nil {
		t.Fatalf("CreatePageBlock failed: %v", err)
	}
	if strings.Contains(blk.Content, "<script") {
		t.Fatalf("CreatePageBlock did not sanitize HTML: %q", blk.Content)
	}
	if err := repo.TogglePageBlock(ctx, blkID); err != nil {
		t.Fatalf("TogglePageBlock failed: %v", err)
	}
	if err := repo.DeletePageBlock(ctx, blkID); err != nil {
		t.Fatalf("DeletePageBlock failed: %v", err)
	}

	// 3. Articles CRUD + Trash/Restore
	err = repo.SaveArticle(ctx, models.ArticleItem{
		ID:          artID,
		Title:       "PG Article",
		Slug:        artSlug,
		Content:     "<p>Body</p>",
		IsPublished: true,
	})
	if err != nil {
		t.Fatalf("SaveArticle failed: %v", err)
	}
	if err := repo.SoftDeleteArticle(ctx, artID); err != nil {
		t.Fatalf("SoftDeleteArticle failed: %v", err)
	}
	trashed, err := repo.GetTrashedArticles(ctx)
	if err != nil {
		t.Fatalf("GetTrashedArticles failed: %v", err)
	}
	if len(trashed) == 0 {
		t.Fatalf("expected at least 1 trashed article")
	}
	if err := repo.RestoreArticle(ctx, artID); err != nil {
		t.Fatalf("RestoreArticle failed: %v", err)
	}
	allArts, err := repo.GetAllArticles(ctx)
	if err != nil {
		t.Fatalf("GetAllArticles failed: %v", err)
	}
	if len(allArts) == 0 {
		t.Fatalf("expected restored article in GetAllArticles")
	}

	// 4. Services + SwapOrder
	if _, err := queries.CreateService(ctx, db.CreateServiceParams{
		ID: svc1ID, Title: "Svc 1", Price: "1000", OrderIndex: 1, Active: 1,
	}); err != nil {
		t.Fatalf("CreateService 1 failed: %v", err)
	}
	if _, err := queries.CreateService(ctx, db.CreateServiceParams{
		ID: svc2ID, Title: "Svc 2", Price: "2000", OrderIndex: 2, Active: 1,
	}); err != nil {
		t.Fatalf("CreateService 2 failed: %v", err)
	}
	if err := repo.SwapServiceOrder(ctx, svc1ID, 1, svc2ID, 2); err != nil {
		t.Fatalf("SwapServiceOrder failed: %v", err)
	}

	// 5. Leads
	if _, err := repo.CreateLead(ctx, models.Lead{
		ID: leadID, Name: "PG Lead", Phone: "+79991112233",
	}); err != nil {
		t.Fatalf("CreateLead failed: %v", err)
	}
	leads, err := repo.GetLeads(ctx)
	if err != nil || len(leads) == 0 {
		t.Fatalf("GetLeads failed: err=%v len=%d", err, len(leads))
	}

	// 6. Reviews
	if _, err := queries.CreateReview(ctx, db.CreateReviewParams{
		ID: revID, AuthorName: "PG Reviewer", Rating: 5, Comment: "Great", IsPublished: 1,
	}); err != nil {
		t.Fatalf("CreateReview failed: %v", err)
	}
	if err := repo.ToggleReview(ctx, revID); err != nil {
		t.Fatalf("ToggleReview failed: %v", err)
	}
	if err := repo.DeleteReview(ctx, revID); err != nil {
		t.Fatalf("DeleteReview failed: %v", err)
	}

	// 7. Redirects
	if _, err := repo.CreateRedirect(ctx, models.RedirectRule{
		ID: redirID, SourcePath: "/pg-repo-old", TargetPath: "/pg-repo-new", StatusCode: 301,
	}); err != nil {
		t.Fatalf("CreateRedirect failed: %v", err)
	}
	if rule, ok := repo.FindRedirect(ctx, "/pg-repo-old", "/pg-repo-old"); !ok || rule.TargetPath != "/pg-repo-new" {
		t.Fatalf("FindRedirect failed: ok=%v rule=%+v", ok, rule)
	}
}

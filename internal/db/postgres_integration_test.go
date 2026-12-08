package db_test

import (
	"context"
	"os"
	"strings"
	"testing"

	"sitecraft/internal/db"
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

func TestPostgresIntegration_OpenAndQueries(t *testing.T) {
	dsn := postgresTestDSN(t)

	conn, q, err := db.Open(dsn)
	if err != nil {
		t.Fatalf("db.Open(postgres) failed: %v", err)
	}
	defer conn.Close()

	// Verify idempotent second Open on already-migrated DB
	conn2, _, err := db.Open(dsn)
	if err != nil {
		t.Fatalf("second db.Open(postgres) failed: %v", err)
	}
	_ = conn2.Close()

	ctx := context.Background()

	const pageID = "pg-test-page-1"
	const pageSlug = "pg-int-home"
	const leadID = "pg-test-lead-1"
	const redirID = "pg-test-redir-1"

	t.Cleanup(func() {
		_, _ = conn.ExecContext(context.Background(), "DELETE FROM pages WHERE id = $1", pageID)
		_, _ = conn.ExecContext(context.Background(), "DELETE FROM leads WHERE id = $1", leadID)
		_, _ = conn.ExecContext(context.Background(), "DELETE FROM redirects WHERE id = $1", redirID)
	})

	_, _ = conn.ExecContext(ctx, "DELETE FROM pages WHERE id = $1 OR slug = $2", pageID, pageSlug)
	_, _ = conn.ExecContext(ctx, "DELETE FROM leads WHERE id = $1", leadID)
	_, _ = conn.ExecContext(ctx, "DELETE FROM redirects WHERE id = $1 OR source_path = $2", redirID, "/pg-old")

	page, err := q.CreatePage(ctx, db.CreatePageParams{
		ID:             pageID,
		Slug:           pageSlug,
		Title:          "PG Home",
		SeoTitle:       "PG SEO",
		SeoDescription: "PG Desc",
		IsPublished:    1,
	})
	if err != nil {
		t.Fatalf("CreatePage failed: %v", err)
	}
	fetched, err := q.GetPageBySlug(ctx, pageSlug)
	if err != nil {
		t.Fatalf("GetPageBySlug failed: %v", err)
	}
	if fetched.ID != page.ID {
		t.Fatalf("GetPageBySlug ID = %q, want %q", fetched.ID, page.ID)
	}

	// Verify WithTxAware rollback + commit
	txRollback, err := conn.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("BeginTx rollback test: %v", err)
	}
	qRollback := q.WithTxAware(txRollback)
	if _, err := qRollback.CreateLead(ctx, db.CreateLeadParams{
		ID:      leadID,
		Name:    "Rollback User",
		Phone:   "+79990000001",
		Status:  "новая",
		Payload: "{}",
	}); err != nil {
		_ = txRollback.Rollback()
		t.Fatalf("txRollback CreateLead failed: %v", err)
	}
	_ = txRollback.Rollback()

	if _, err := q.GetLeadByID(ctx, leadID); err == nil {
		t.Fatalf("expected rolled-back lead %s not to exist", leadID)
	}

	txCommit, err := conn.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("BeginTx commit test: %v", err)
	}
	qCommit := q.WithTxAware(txCommit)
	if _, err := qCommit.CreateLead(ctx, db.CreateLeadParams{
		ID:      leadID,
		Name:    "Committed User",
		Phone:   "+79990000002",
		Status:  "новая",
		Payload: "{}",
	}); err != nil {
		_ = txCommit.Rollback()
		t.Fatalf("txCommit CreateLead failed: %v", err)
	}
	if err := txCommit.Commit(); err != nil {
		t.Fatalf("txCommit.Commit failed: %v", err)
	}

	gotLead, err := q.GetLeadByID(ctx, leadID)
	if err != nil {
		t.Fatalf("GetLeadByID after commit failed: %v", err)
	}
	if gotLead.Name != "Committed User" {
		t.Fatalf("gotLead.Name = %q, want Committed User", gotLead.Name)
	}

	if _, err := q.CreateRedirect(ctx, db.CreateRedirectParams{
		ID:         redirID,
		SourcePath: "/pg-old",
		TargetPath: "/pg-new",
		StatusCode: 301,
	}); err != nil {
		t.Fatalf("CreateRedirect failed: %v", err)
	}
	rGot, err := q.GetRedirectBySource(ctx, "/pg-old")
	if err != nil {
		t.Fatalf("GetRedirectBySource failed: %v", err)
	}
	if rGot.TargetPath != "/pg-new" {
		t.Fatalf("redirect target = %q, want /pg-new", rGot.TargetPath)
	}
}

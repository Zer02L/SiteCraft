package testutil

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"

	"sitecraft/internal/auth"
	"sitecraft/internal/data"
	"sitecraft/internal/db"

	"github.com/alexedwards/scs/v2"
)

// NewTestRepo creates an isolated SQLite DB in a temp directory with all migrations applied.
func NewTestRepo(t *testing.T) (*data.Repository, *sql.DB, *db.Queries) {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "test.db")
	sqlDB, queries, err := db.Open(fmt.Sprintf("file:%s?_pragma=busy_timeout(5000)", dbPath))
	if err != nil {
		t.Fatalf("failed to open test db: %v", err)
	}
	t.Cleanup(func() {
		_ = sqlDB.Close()
	})
	repo := data.NewRepository(sqlDB, queries)
	return repo, sqlDB, queries
}

// NewTestSessionManager creates an SCS session manager backed by SQLStore
// and registers t.Cleanup to stop its background cleanup goroutine.
func NewTestSessionManager(t *testing.T, sqlDB *sql.DB) *scs.SessionManager {
	t.Helper()
	sm := auth.NewSessionManager(sqlDB, false)
	t.Cleanup(func() {
		auth.CloseSessionManager(sm)
	})
	return sm
}

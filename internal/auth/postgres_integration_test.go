package auth_test

import (
	"os"
	"strings"
	"testing"
	"time"

	"sitecraft/internal/auth"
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

func TestPostgresIntegration_SQLStoreSessions(t *testing.T) {
	dsn := postgresTestDSN(t)

	conn, _, err := db.Open(dsn)
	if err != nil {
		t.Fatalf("db.Open(postgres) failed: %v", err)
	}
	defer conn.Close()

	store := auth.NewSQLStore(conn, true)
	defer store.Close()

	const tok = "pg-sess-token-1"
	t.Cleanup(func() {
		_ = store.Delete(tok)
	})

	payload := []byte("session-payload-bytes")
	if err := store.Commit(tok, payload, time.Now().Add(15*time.Minute)); err != nil {
		t.Fatalf("Commit failed: %v", err)
	}

	got, found, err := store.Find(tok)
	if err != nil {
		t.Fatalf("Find failed: %v", err)
	}
	if !found || string(got) != string(payload) {
		t.Fatalf("Find got=(%q, %v), want (%q, true)", string(got), found, string(payload))
	}

	if err := store.Delete(tok); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}
	_, foundAfter, err := store.Find(tok)
	if err != nil {
		t.Fatalf("Find after delete failed: %v", err)
	}
	if foundAfter {
		t.Fatalf("expected deleted session token not to be found")
	}
}

package db_test

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"sitecraft/internal/db"
	"sitecraft/sql/migrations"
)

func TestRebindPostgres(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "basic sequential placeholders",
			in:   "SELECT * FROM articles WHERE slug = ? AND is_deleted = ? LIMIT ?",
			want: "SELECT * FROM articles WHERE slug = $1 AND is_deleted = $2 LIMIT $3",
		},
		{
			name: "preserves literals identifiers comments and dollar quotes",
			in: `SELECT 'what?', "col?name", $$dollar?$$ -- line?
/* block ? */
FROM t WHERE id = ? AND status = ?`,
			want: `SELECT 'what?', "col?name", $$dollar?$$ -- line?
/* block ? */
FROM t WHERE id = $1 AND status = $2`,
		},
		{
			name: "handles escaped single quotes",
			in:   "UPDATE reviews SET comment = 'it''s ok?' WHERE id = ?",
			want: "UPDATE reviews SET comment = 'it''s ok?' WHERE id = $1",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := db.RebindPostgres(tc.in)
			if got != tc.want {
				t.Errorf("RebindPostgres mismatch:\ngot:  %q\nwant: %q", got, tc.want)
			}
		})
	}
}

func TestResolveAndIsPostgresDSN(t *testing.T) {
	const pgDSN = "postgres://localhost:5432/sitecraft?sslmode=disable"
	t.Setenv("DATABASE_URL", pgDSN)
	if !db.IsPostgresDSN("") {
		t.Errorf("expected IsPostgresDSN(\"\") to inspect DATABASE_URL and return true")
	}
	if db.ResolveDSN("") != pgDSN {
		t.Errorf("unexpected ResolveDSN: %s", db.ResolveDSN(""))
	}
	if !db.IsPostgresDSN("POSTGRESQL://db.internal/app") {
		t.Errorf("expected case-insensitive postgresql:// prefix match")
	}
	if db.IsPostgresDSN("file:test.db") {
		t.Errorf("expected SQLite file DSN not to be detected as Postgres")
	}
	t.Setenv("DATABASE_URL", "")
	if db.ResolveDSN("") != "data/sitecraft.db" {
		t.Errorf("expected default SQLite path data/sitecraft.db, got %q", db.ResolveDSN(""))
	}
}

type recordedCall struct {
	method string
	query  string
	args   []interface{}
}

type mockDBTX struct {
	calls []recordedCall
}

func (m *mockDBTX) ExecContext(_ context.Context, query string, args ...interface{}) (sql.Result, error) {
	m.calls = append(m.calls, recordedCall{method: "ExecContext", query: query, args: args})
	return nil, nil
}

func (m *mockDBTX) PrepareContext(_ context.Context, query string) (*sql.Stmt, error) {
	m.calls = append(m.calls, recordedCall{method: "PrepareContext", query: query})
	return nil, nil
}

func (m *mockDBTX) QueryContext(_ context.Context, query string, args ...interface{}) (*sql.Rows, error) {
	m.calls = append(m.calls, recordedCall{method: "QueryContext", query: query, args: args})
	return nil, context.Canceled // return immediately without touching nil *sql.Rows
}

func (m *mockDBTX) QueryRowContext(_ context.Context, query string, args ...interface{}) *sql.Row {
	m.calls = append(m.calls, recordedCall{method: "QueryRowContext", query: query, args: args})
	return nil
}

func TestPostgresDBTX_ExecQueriesRebound(t *testing.T) {
	rec := &mockDBTX{}
	q := db.New(db.NewPostgresDBTX(rec))
	ctx := context.Background()

	if err := q.ToggleReview(ctx, "rev-1"); err != nil {
		t.Fatalf("ToggleReview: %v", err)
	}
	if err := q.DeleteReview(ctx, "rev-2"); err != nil {
		t.Fatalf("DeleteReview: %v", err)
	}
	if err := q.UpdateSiteTheme(ctx, "luxury_editorial"); err != nil {
		t.Fatalf("UpdateSiteTheme: %v", err)
	}
	if err := q.UpdateServiceOrder(ctx, db.UpdateServiceOrderParams{OrderIndex: 3, ID: "svc-1"}); err != nil {
		t.Fatalf("UpdateServiceOrder: %v", err)
	}
	if err := q.RestoreArticle(ctx, "art-1"); err != nil {
		t.Fatalf("RestoreArticle: %v", err)
	}
	if err := q.RestoreService(ctx, "svc-1"); err != nil {
		t.Fatalf("RestoreService: %v", err)
	}
	_, _ = q.ListDeletedArticles(ctx)
	_, _ = q.ListDeletedServices(ctx)

	if len(rec.calls) != 8 {
		t.Fatalf("expected 8 recorded DB calls, got %d", len(rec.calls))
	}
	for i, c := range rec.calls {
		if strings.Contains(c.query, "?") {
			t.Errorf("call %d (%s) still contains raw '?': %s", i, c.method, c.query)
		}
	}
	if !strings.Contains(rec.calls[0].query, "WHERE id = $1") {
		t.Errorf("expected $1 in ToggleReview, got: %s", rec.calls[0].query)
	}
	if !strings.Contains(rec.calls[3].query, "SET order_index = $1") || !strings.Contains(rec.calls[3].query, "WHERE id = $2") {
		t.Errorf("expected $1 and $2 in UpdateServiceOrder, got: %s", rec.calls[3].query)
	}
}

func extractTableColumns(sqlText string) map[string][]string {
	tables := make(map[string][]string)
	createRe := regexp.MustCompile(`(?is)CREATE TABLE IF NOT EXISTS\s+([a-z_]+)\s*\((.*?)\);`)
	matches := createRe.FindAllStringSubmatch(sqlText, -1)
	for _, m := range matches {
		tbl := m[1]
		body := m[2]
		var cols []string
		for _, line := range strings.Split(body, "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "--") {
				continue
			}
			fields := strings.Fields(line)
			if len(fields) == 0 {
				continue
			}
			col := strings.TrimSuffix(fields[0], ",")
			upper := strings.ToUpper(col)
			if upper == "PRIMARY" || upper == "CONSTRAINT" || upper == "UNIQUE" || upper == "FOREIGN" {
				continue
			}
			cols = append(cols, col)
		}
		tables[tbl] = cols
	}
	return tables
}

func TestPostgresAndSQLiteMigrationsParity(t *testing.T) {
	sqliteFiles, err := fs.Glob(migrations.SQLiteFS, "sqlite/*.sql")
	if err != nil {
		t.Fatalf("glob sqlite migrations: %v", err)
	}
	pgFiles, err := fs.Glob(migrations.PostgresFS, "postgres/*.sql")
	if err != nil {
		t.Fatalf("glob postgres migrations: %v", err)
	}
	if len(sqliteFiles) == 0 || len(sqliteFiles) != len(pgFiles) {
		t.Fatalf("migration count mismatch: sqlite=%d postgres=%d", len(sqliteFiles), len(pgFiles))
	}

	for i := range sqliteFiles {
		if filepath.Base(sqliteFiles[i]) != filepath.Base(pgFiles[i]) {
			t.Errorf("migration filename mismatch: %s vs %s", sqliteFiles[i], pgFiles[i])
		}
	}

	sqliteInit, err := fs.ReadFile(migrations.SQLiteFS, "sqlite/00001_init.sql")
	if err != nil {
		t.Fatalf("read sqlite 00001: %v", err)
	}
	pgInit, err := fs.ReadFile(migrations.PostgresFS, "postgres/00001_init.sql")
	if err != nil {
		t.Fatalf("read postgres 00001: %v", err)
	}

	if regexp.MustCompile(`(?i)\bBOOLEAN\b`).Match(pgInit) {
		t.Errorf("postgres/00001_init.sql still uses BOOLEAN columns incompatible with '= 1' / '= 0' predicates")
	}

	sqliteTables := extractTableColumns(string(sqliteInit))
	pgTables := extractTableColumns(string(pgInit))
	for tbl, sCols := range sqliteTables {
		pCols, ok := pgTables[tbl]
		if !ok {
			t.Errorf("postgres migration missing table %q", tbl)
			continue
		}
		if len(sCols) != len(pCols) {
			t.Errorf("table %s column count mismatch: sqlite=%d postgres=%d", tbl, len(sCols), len(pCols))
			continue
		}
		for i := range sCols {
			if sCols[i] != pCols[i] {
				t.Errorf("table %s column %d mismatch: sqlite=%q postgres=%q", tbl, i, sCols[i], pCols[i])
			}
		}
	}
}

func TestSQLQueriesPostgresCompatibility(t *testing.T) {
	queryFiles, err := filepath.Glob(filepath.Join("..", "..", "sql", "queries", "*.sql"))
	if err != nil || len(queryFiles) == 0 {
		t.Fatalf("failed to list sql/queries/*.sql: %v (count=%d)", err, len(queryFiles))
	}

	paramRe := regexp.MustCompile(`\$(\d+)`)
	for _, path := range queryFiles {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}

		blocks := strings.Split(string(raw), "-- name:")
		for _, blk := range blocks[1:] {
			lines := strings.SplitN(blk, "\n", 2)
			name := strings.TrimSpace(lines[0])
			if len(lines) < 2 {
				continue
			}
			sqlBody := strings.TrimSpace(lines[1])
			rebound := db.RebindPostgres(sqlBody)

			if strings.Contains(rebound, "?") {
				t.Errorf("%s [%s]: rebound query still contains '?':\n%s", filepath.Base(path), name, rebound)
			}
			upper := strings.ToUpper(rebound)
			for _, sqliteOnly := range []string{"UNIXEPOCH(", "PRAGMA ", "AUTOINCREMENT", "INSERT OR REPLACE"} {
				if strings.Contains(upper, sqliteOnly) {
					t.Errorf("%s [%s]: contains SQLite-only syntax %q", filepath.Base(path), name, sqliteOnly)
				}
			}

			matches := paramRe.FindAllStringSubmatch(rebound, -1)
			seen := make(map[string]bool)
			for _, m := range matches {
				seen[m[1]] = true
			}
			for n := 1; n <= len(seen); n++ {
				if !seen[fmt.Sprintf("%d", n)] {
					t.Errorf("%s [%s]: missing positional parameter $%d in rebound query:\n%s", filepath.Base(path), name, n, rebound)
				}
			}
		}
	}
}

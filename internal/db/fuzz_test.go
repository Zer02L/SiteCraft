package db

import (
	"strings"
	"testing"
)

func FuzzRebindPostgres(f *testing.F) {
	seeds := []string{
		"",
		"SELECT * FROM leads WHERE id = ?",
		"SELECT ?, ?, ?",
		"SELECT 'why?' AS q, id FROM t WHERE id = ?",
		`SELECT "col?" FROM t WHERE val = 'it''s ?' AND x = ?`,
		"-- comment with ?\nSELECT * FROM t WHERE x = ?",
		"/* block ? comment */ SELECT ?",
		"SELECT $$dollar ? quote$$, ?",
		"INSERT INTO t (a, b, c) VALUES (?, '?', ?)",
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, query string) {
		out := RebindPostgres(query)
		if !strings.ContainsRune(query, '?') && out != query {
			t.Fatalf("query without '?' modified: got %q want %q", out, query)
		}
		if !strings.ContainsAny(query, `'"`) &&
			!strings.Contains(query, "--") &&
			!strings.Contains(query, "/*") &&
			!strings.Contains(query, "$$") {
			if strings.ContainsRune(out, '?') {
				t.Fatalf("unquoted '?' remained in rebound query %q -> %q", query, out)
			}
		}
	})
}

package db

import (
	"context"
	"database/sql"
	"os"
	"strconv"
	"strings"
)

// ResolveDSN returns the effective database DSN from explicit argument, DATABASE_URL, or default SQLite path.
// Defaults to data/sitecraft.db with a soft fallback to legacy pb_data/sitecraft.db if it already exists.
func ResolveDSN(dsn string) string {
	dsn = strings.TrimSpace(dsn)
	if dsn == "" {
		dsn = strings.TrimSpace(os.Getenv("DATABASE_URL"))
	}
	if dsn == "" {
		if _, err := os.Stat("data/sitecraft.db"); err == nil {
			return "data/sitecraft.db"
		}
		if _, err := os.Stat("pb_data/sitecraft.db"); err == nil {
			return "pb_data/sitecraft.db"
		}
		return "data/sitecraft.db"
	}
	return dsn
}

// IsPostgresDSN reports whether the resolved DSN targets PostgreSQL.
func IsPostgresDSN(dsn string) bool {
	resolved := strings.ToLower(ResolveDSN(dsn))
	return strings.HasPrefix(resolved, "postgres://") || strings.HasPrefix(resolved, "postgresql://")
}

// RebindPostgres rewrites unquoted '?' bind placeholders to positional PostgreSQL '$1', '$2', ... parameters.
// Question marks inside single-quoted string literals, double-quoted identifiers, dollar-quoted blocks,
// line comments (--), or block comments (/* ... */) are preserved untouched.
func RebindPostgres(query string) string {
	if !strings.ContainsRune(query, '?') {
		return query
	}

	var b strings.Builder
	b.Grow(len(query) + 16)

	paramIdx := 1
	n := len(query)
	for i := 0; i < n; i++ {
		ch := query[i]
		switch {
		case ch == '\'':
			b.WriteByte(ch)
			for i+1 < n {
				i++
				next := query[i]
				b.WriteByte(next)
				if next == '\'' {
					if i+1 < n && query[i+1] == '\'' {
						i++
						b.WriteByte('\'')
						continue
					}
					break
				}
			}
		case ch == '"':
			b.WriteByte(ch)
			for i+1 < n {
				i++
				next := query[i]
				b.WriteByte(next)
				if next == '"' {
					if i+1 < n && query[i+1] == '"' {
						i++
						b.WriteByte('"')
						continue
					}
					break
				}
			}
		case ch == '-' && i+1 < n && query[i+1] == '-':
			b.WriteString("--")
			i++
			for i+1 < n {
				i++
				b.WriteByte(query[i])
				if query[i] == '\n' {
					break
				}
			}
		case ch == '/' && i+1 < n && query[i+1] == '*':
			b.WriteString("/*")
			i++
			for i+1 < n {
				i++
				b.WriteByte(query[i])
				if query[i] == '*' && i+1 < n && query[i+1] == '/' {
					i++
					b.WriteByte('/')
					break
				}
			}
		case ch == '$' && i+1 < n && query[i+1] == '$':
			b.WriteString("$$")
			i++
			for i+1 < n {
				i++
				if query[i] == '$' && i+1 < n && query[i+1] == '$' {
					b.WriteString("$$")
					i++
					break
				}
				b.WriteByte(query[i])
			}
		case ch == '?':
			b.WriteByte('$')
			b.WriteString(strconv.Itoa(paramIdx))
			paramIdx++
		default:
			b.WriteByte(ch)
		}
	}
	return b.String()
}

// PostgresDBTX wraps a DBTX implementation and rewrites '?' placeholders to '$1..$N' for PostgreSQL/pgx.
type PostgresDBTX struct {
	inner DBTX
}

// NewPostgresDBTX creates a DBTX adapter for PostgreSQL queries.
func NewPostgresDBTX(inner DBTX) *PostgresDBTX {
	return &PostgresDBTX{inner: inner}
}

func (p *PostgresDBTX) ExecContext(ctx context.Context, query string, args ...interface{}) (sql.Result, error) {
	return p.inner.ExecContext(ctx, RebindPostgres(query), args...)
}

func (p *PostgresDBTX) PrepareContext(ctx context.Context, query string) (*sql.Stmt, error) {
	return p.inner.PrepareContext(ctx, RebindPostgres(query))
}

func (p *PostgresDBTX) QueryContext(ctx context.Context, query string, args ...interface{}) (*sql.Rows, error) {
	return p.inner.QueryContext(ctx, RebindPostgres(query), args...)
}

func (p *PostgresDBTX) QueryRowContext(ctx context.Context, query string, args ...interface{}) *sql.Row {
	return p.inner.QueryRowContext(ctx, RebindPostgres(query), args...)
}

// WithTxAware binds a transaction to Queries while preserving Postgres placeholder rewriting when active.
func (q *Queries) WithTxAware(tx *sql.Tx) *Queries {
	if _, ok := q.db.(*PostgresDBTX); ok {
		return New(NewPostgresDBTX(tx))
	}
	return q.WithTx(tx)
}

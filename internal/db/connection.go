package db

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"sitecraft/sql/migrations"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	_ "modernc.org/sqlite"
)

const postgresMigrationLockID int64 = 728194650

var migrationMu sync.Mutex

// Config holds DB connection settings
type Config struct {
	DSN          string
	MaxOpenConns int
	MaxIdleConns int
}

// Open initializes the database connection, configures connection pool,
// executes WAL and busy_timeout pragmas (for SQLite), and runs migrations.
func Open(dsn string) (*sql.DB, *Queries, error) {
	dsn = ResolveDSN(dsn)
	isPostgres := IsPostgresDSN(dsn)
	var db *sql.DB
	var err error

	if isPostgres {
		db, err = sql.Open("pgx", dsn)
		if err != nil {
			return nil, nil, fmt.Errorf("failed to open postgres database: %w", err)
		}

		maxConns := max(10, runtime.NumCPU()*2)
		db.SetMaxOpenConns(maxConns)
		db.SetMaxIdleConns(maxConns / 2)
		db.SetConnMaxLifetime(1 * time.Hour)
		db.SetConnMaxIdleTime(15 * time.Minute)

		pingCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := db.PingContext(pingCtx); err != nil {
			return nil, nil, fmt.Errorf("failed to ping postgres: %w", err)
		}

		lockConn, err := db.Conn(pingCtx)
		if err != nil {
			_ = db.Close()
			return nil, nil, fmt.Errorf("failed to acquire postgres migration connection: %w", err)
		}
		if _, err := lockConn.ExecContext(pingCtx, "SELECT pg_advisory_lock($1)", postgresMigrationLockID); err != nil {
			_ = lockConn.Close()
			_ = db.Close()
			return nil, nil, fmt.Errorf("failed to acquire postgres migration lock: %w", err)
		}
		unlockMigration := func() {
			_, _ = lockConn.ExecContext(context.Background(), "SELECT pg_advisory_unlock($1)", postgresMigrationLockID)
			_ = lockConn.Close()
		}

		migrationMu.Lock()
		goose.SetBaseFS(migrations.PostgresFS)
		if err := goose.SetDialect("postgres"); err != nil {
			migrationMu.Unlock()
			unlockMigration()
			_ = db.Close()
			return nil, nil, fmt.Errorf("failed to set goose postgres dialect: %w", err)
		}
		if err := goose.Up(db, "postgres"); err != nil {
			migrationMu.Unlock()
			unlockMigration()
			_ = db.Close()
			return nil, nil, fmt.Errorf("failed to run postgres migrations: %w", err)
		}
		migrationMu.Unlock()
		unlockMigration()
		slog.Info("Postgres connected and migrations applied successfully")
	} else {
		// SQLite driver (modernc.org/sqlite - CGO=0)
		hasMemoryMode := strings.Contains(strings.ToLower(dsn), "mode=memory")
		dbPath := dsn
		if idx := strings.Index(dbPath, "?"); idx != -1 {
			dbPath = dbPath[:idx]
		}
		dbPath = strings.TrimPrefix(dbPath, "file:")
		if dbPath != "" && dbPath != ":memory:" && !hasMemoryMode {
			if dir := filepath.Dir(dbPath); dir != "" && dir != "." {
				if err := os.MkdirAll(dir, 0o750); err != nil {
					return nil, nil, fmt.Errorf("failed to create db directory: %w", err)
				}
			}
		}

		pragmas := []string{
			"_pragma=busy_timeout(5000)",
			"_pragma=journal_mode(WAL)",
			"_pragma=synchronous(NORMAL)",
			"_pragma=foreign_keys(1)",
		}
		connStr := dsn
		if !strings.Contains(connStr, "?") {
			connStr += "?" + strings.Join(pragmas, "&")
		}

		db, err = sql.Open("sqlite", connStr)
		if err != nil {
			return nil, nil, fmt.Errorf("failed to open sqlite database: %w", err)
		}

		// Pool configuration for SQLite WAL mode:
		// WAL supports concurrent readers with serialized writers.
		maxConns := max(4, runtime.NumCPU())
		db.SetMaxOpenConns(maxConns)
		db.SetMaxIdleConns(max(2, maxConns/2))
		db.SetConnMaxLifetime(1 * time.Hour)

		pingCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := db.PingContext(pingCtx); err != nil {
			return nil, nil, fmt.Errorf("failed to ping sqlite: %w", err)
		}

		migrationMu.Lock()
		goose.SetBaseFS(migrations.SQLiteFS)
		if err := goose.SetDialect("sqlite3"); err != nil {
			migrationMu.Unlock()
			_ = db.Close()
			return nil, nil, fmt.Errorf("failed to set goose sqlite dialect: %w", err)
		}
		if err := goose.Up(db, "sqlite"); err != nil {
			migrationMu.Unlock()
			_ = db.Close()
			return nil, nil, fmt.Errorf("failed to run sqlite migrations: %w", err)
		}
		migrationMu.Unlock()
		slog.Info("SQLite (WAL mode) connected and migrations applied successfully", "path", dbPath)
	}

	var queries *Queries
	if isPostgres {
		queries = New(NewPostgresDBTX(db))
	} else {
		queries = New(db)
	}
	return db, queries, nil
}

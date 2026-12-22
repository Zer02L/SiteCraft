package cli

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"sitecraft/internal/db"

	"github.com/spf13/cobra"
	_ "modernc.org/sqlite"
)

// BackupSQLite creates an atomic hot SQLite snapshot via VACUUM INTO without mutating source schema.
func BackupSQLite(srcDB, outPath string) error {
	srcDB = strings.TrimSpace(srcDB)
	outPath = strings.TrimSpace(outPath)
	if srcDB == "" {
		srcDB = db.ResolveDSN("")
	}
	if db.IsPostgresDSN(srcDB) {
		return errors.New("backup command supports SQLite databases only; use pg_dump for PostgreSQL")
	}
	if strings.HasPrefix(srcDB, "file:") {
		srcDB = strings.TrimPrefix(srcDB, "file:")
		if base, _, hasQuery := strings.Cut(srcDB, "?"); hasQuery {
			srcDB = base
		}
	}
	srcClean := filepath.Clean(srcDB)
	if _, err := os.Stat(srcClean); err != nil { //nolint:gosec // G703: CLI-provided DB path
		return fmt.Errorf("source database not accessible: %w", err)
	}
	if outPath == "" {
		return errors.New("output path (--out) is required")
	}
	outClean := filepath.Clean(outPath)
	if err := os.MkdirAll(filepath.Dir(outClean), 0o750); err != nil { //nolint:gosec // G703: CLI-provided snapshot directory
		return fmt.Errorf("failed to create snapshot directory: %w", err)
	}

	tmpPath := outClean + ".tmp"
	_ = os.Remove(tmpPath)

	dsn := "file:" + srcClean + "?_pragma=busy_timeout(5000)"
	sqlDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		return fmt.Errorf("failed to open sqlite source: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if _, err := sqlDB.ExecContext(ctx, "VACUUM INTO ?", tmpPath); err != nil {
		_ = sqlDB.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf("sqlite VACUUM INTO failed: %w", err)
	}
	if err := sqlDB.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("failed to close sqlite source: %w", err)
	}
	if err := os.Rename(tmpPath, outClean); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("failed to finalize snapshot: %w", err)
	}
	return nil
}

// NewBackupCommand builds the `sitecraft backup` cobra command.
func NewBackupCommand(dbDSN, dirFlag *string) *cobra.Command {
	var outPath string
	cmd := &cobra.Command{
		Use:   "backup",
		Short: "Creates an atomic SQLite snapshot using VACUUM INTO (no external sqlite3 required)",
		RunE: func(cmd *cobra.Command, args []string) error {
			resolved, err := ResolveDBPath(*dbDSN, *dirFlag)
			if err != nil {
				return err
			}
			if outPath == "" {
				outPath = fmt.Sprintf("backup_%s.db", time.Now().Format("20060102_150405"))
			}
			if err := BackupSQLite(resolved, outPath); err != nil {
				return err
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "%s\n", outPath)
			return nil
		},
	}
	cmd.Flags().StringVar(&outPath, "out", "", "Destination snapshot file path")
	return cmd
}

package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"sitecraft/internal/auth"
	"sitecraft/internal/data"
	"sitecraft/internal/db"

	"github.com/spf13/cobra"
)

// ResolveDBPath picks dbDSN directly or derives <dir>/sitecraft.db when dirFlag is provided.
func ResolveDBPath(dbDSN, dirFlag string) (string, error) {
	if dbDSN != "" {
		return dbDSN, nil
	}
	if dirFlag != "" {
		cleanDir := filepath.Clean(dirFlag)
		if err := os.MkdirAll(cleanDir, 0o750); err != nil { //nolint:gosec // G703: CLI-configured data directory
			return "", fmt.Errorf("failed to create data directory: %w", err)
		}
		return filepath.Join(cleanDir, "sitecraft.db"), nil
	}
	return "", nil
}

// SetAdminPassword hashes password with bcrypt, persists it, and clears legacy plaintext password.
func SetAdminPassword(dbDSN, password string) error {
	password = strings.TrimSpace(password)
	if utf8.RuneCountInString(password) < 8 {
		return errors.New("password must be at least 8 characters long")
	}

	sqlDB, queries, err := db.Open(dbDSN)
	if err != nil {
		return fmt.Errorf("failed to open database: %w", err)
	}
	defer sqlDB.Close()

	hash, err := auth.HashPassword(password)
	if err != nil {
		return fmt.Errorf("failed to hash password: %w", err)
	}

	ctx := context.Background()
	repo := data.NewRepository(sqlDB, queries)
	settings, err := repo.GetSiteSettings(ctx)
	if err != nil {
		return fmt.Errorf("failed to load site settings: %w", err)
	}
	settings.ClientAdminPasswordHash = hash
	settings.ClientAdminPassword = ""
	if err := repo.UpsertSiteSettings(ctx, settings); err != nil {
		return fmt.Errorf("failed to save admin password: %w", err)
	}

	slog.Info("Admin password updated successfully")
	return nil
}

// NewAdminCommand builds the `sitecraft admin` cobra command group.
func NewAdminCommand(dbDSN, dirFlag *string) *cobra.Command {
	adminCmd := &cobra.Command{
		Use:   "admin",
		Short: "Administrative commands for managing a SiteCraft instance",
	}
	var adminPasswordFlag string
	var adminPasswordStdin bool
	setPasswordCmd := &cobra.Command{
		Use:   "set-password",
		Short: "Sets or rotates the admin panel password (bcrypt) in the database",
		RunE: func(cmd *cobra.Command, args []string) error {
			password := adminPasswordFlag
			if adminPasswordStdin {
				raw, err := io.ReadAll(io.LimitReader(os.Stdin, 4096))
				if err != nil {
					return fmt.Errorf("failed to read password from stdin: %w", err)
				}
				password = string(raw)
			}
			resolved, err := ResolveDBPath(*dbDSN, *dirFlag)
			if err != nil {
				return err
			}
			return SetAdminPassword(resolved, password)
		},
	}
	setPasswordCmd.Flags().StringVar(&adminPasswordFlag, "password", "", "New admin password (prefer --password-stdin to avoid shell history leaks)")
	setPasswordCmd.Flags().BoolVar(&adminPasswordStdin, "password-stdin", false, "Read new admin password from stdin")
	adminCmd.AddCommand(setPasswordCmd)
	return adminCmd
}

package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"sitecraft/internal/data"
	"sitecraft/internal/db"

	"github.com/spf13/cobra"
)

// InitOptions configures the interactive or scripted project initialization wizard.
type InitOptions struct {
	PresetsDir     string
	Preset         string
	Theme          string
	Port           string
	DBDSN          string
	Dir            string
	Password       string
	NonInteractive bool
	In             io.Reader
	Out            io.Writer
}

// ListPresets lists sorted preset names (without .json) from presetsDir.
func ListPresets(presetsDir string) ([]string, error) {
	if strings.TrimSpace(presetsDir) == "" {
		presetsDir = "presets"
	}
	entries, err := os.ReadDir(presetsDir)
	if err != nil {
		return nil, fmt.Errorf("failed to read presets directory %s: %w", presetsDir, err)
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		names = append(names, strings.TrimSuffix(e.Name(), ".json"))
	}
	sort.Strings(names)
	if len(names) == 0 {
		return nil, fmt.Errorf("no preset JSON files found in %s", presetsDir)
	}
	return names, nil
}

// RunInit initializes a SiteCraft database with preset, theme override, and optional bcrypt admin password.
func RunInit(opts InitOptions) error {
	if opts.In == nil {
		opts.In = os.Stdin
	}
	if opts.Out == nil {
		opts.Out = os.Stdout
	}
	if opts.PresetsDir == "" {
		opts.PresetsDir = "presets"
	}
	presets, err := ListPresets(opts.PresetsDir)
	if err != nil {
		return err
	}

	reader := bufio.NewReader(opts.In)
	preset := strings.TrimSpace(opts.Preset)
	if preset == "" {
		if opts.NonInteractive {
			preset = presets[0]
		} else {
			_, _ = fmt.Fprintln(opts.Out, "Выберите пресет ниши:")
			for i, name := range presets {
				_, _ = fmt.Fprintf(opts.Out, "  %d) %s\n", i+1, name)
			}
			_, _ = fmt.Fprintf(opts.Out, "Номер [1-%d] (по умолчанию 1): ", len(presets))
			line, _ := reader.ReadString('\n')
			line = strings.TrimSpace(line)
			idx, convErr := strconv.Atoi(line)
			if convErr == nil && idx >= 1 && idx <= len(presets) {
				preset = presets[idx-1]
			} else {
				preset = presets[0]
			}
		}
	}

	theme := strings.TrimSpace(opts.Theme)
	if theme == "" {
		theme = preset
	}

	password := strings.TrimSpace(opts.Password)
	if password == "" && !opts.NonInteractive {
		_, _ = fmt.Fprint(opts.Out, "Пароль администратора (минимум 8 символов, Enter чтобы пропустить): ")
		line, _ := reader.ReadString('\n')
		password = strings.TrimSpace(line)
	}

	dbPath, err := ResolveDBPath(opts.DBDSN, opts.Dir)
	if err != nil {
		return err
	}

	sqlDB, queries, err := db.Open(dbPath)
	if err != nil {
		return fmt.Errorf("failed to open database: %w", err)
	}
	defer sqlDB.Close()

	presetPath := preset
	if !strings.HasSuffix(presetPath, ".json") {
		presetPath = filepath.Join(opts.PresetsDir, presetPath+".json")
	}

	ctx := context.Background()
	repo := data.NewRepository(sqlDB, queries)
	if err := repo.ApplyPreset(ctx, presetPath); err != nil {
		return fmt.Errorf("failed to apply preset: %w", err)
	}
	if theme != "" {
		if err := repo.UpdateSiteTheme(ctx, theme); err != nil {
			return fmt.Errorf("failed to update theme: %w", err)
		}
	}
	if err := sqlDB.Close(); err != nil {
		return fmt.Errorf("failed to close database after preset init: %w", err)
	}

	if password != "" {
		if err := SetAdminPassword(dbPath, password); err != nil {
			return err
		}
	}

	port := strings.TrimSpace(opts.Port)
	if port == "" {
		port = "8090"
	}
	_, _ = fmt.Fprintf(opts.Out, "Initialized preset=%s theme=%s port=%s\n", preset, theme, port)
	return nil
}

// NewInitCommand builds the `sitecraft init` cobra command.
func NewInitCommand(dbDSN, dirFlag *string) *cobra.Command {
	var (
		opts          InitOptions
		passwordStdin bool
	)
	cmd := &cobra.Command{
		Use:   "init",
		Short: "Initializes a SiteCraft database with a niche preset, theme, and admin password",
		RunE: func(cmd *cobra.Command, args []string) error {
			if passwordStdin {
				raw, err := io.ReadAll(io.LimitReader(os.Stdin, 4096))
				if err != nil {
					return fmt.Errorf("failed to read password from stdin: %w", err)
				}
				opts.Password = strings.TrimSpace(string(raw))
			}
			opts.DBDSN = *dbDSN
			opts.Dir = *dirFlag
			opts.In = cmd.InOrStdin()
			opts.Out = cmd.OutOrStdout()
			if opts.NonInteractive && opts.Password != "" && len([]rune(opts.Password)) < 8 {
				return errors.New("password must be at least 8 characters long")
			}
			return RunInit(opts)
		},
	}
	cmd.Flags().StringVar(&opts.PresetsDir, "presets-dir", "presets", "Directory containing preset JSON files")
	cmd.Flags().StringVar(&opts.Preset, "preset", "", "Preset name or path")
	cmd.Flags().StringVar(&opts.Theme, "theme", "", "Theme override")
	cmd.Flags().StringVar(&opts.Port, "port", "8090", "HTTP port to report in summary")
	cmd.Flags().StringVar(&opts.Password, "admin-pass", "", "Admin password (prefer --admin-pass-stdin)")
	cmd.Flags().BoolVar(&passwordStdin, "admin-pass-stdin", false, "Read admin password from stdin")
	cmd.Flags().BoolVar(&opts.NonInteractive, "non-interactive", false, "Skip interactive prompts")
	return cmd
}

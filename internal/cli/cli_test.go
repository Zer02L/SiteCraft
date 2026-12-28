package cli

import (
	"bytes"
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sitecraft/internal/auth"
	"sitecraft/internal/data"
	"sitecraft/internal/db"
	"sitecraft/internal/models"

	_ "modernc.org/sqlite"
)

func TestBackupSQLiteAndAdminPasswordAndInit(t *testing.T) {
	tmp := t.TempDir()
	srcDB := filepath.Join(tmp, "sitecraft.db")

	if err := BackupSQLite("postgres://localhost/testdb", filepath.Join(tmp, "out.db")); err == nil {
		t.Fatalf("expected error for postgres DSN")
	}

	// Find repo presets dir relative to internal/cli
	presetsDir := filepath.Join("..", "..", "presets")
	var out bytes.Buffer
	if err := RunInit(InitOptions{
		PresetsDir:     presetsDir,
		Preset:         "b2b_legal",
		Theme:          "legal",
		Port:           "8095",
		DBDSN:          srcDB,
		Password:       "StrongPass123",
		NonInteractive: true,
		Out:            &out,
	}); err != nil {
		t.Fatalf("RunInit: %v", err)
	}

	// Verify bcrypt hash set and plaintext cleared
	sqlDB, q, err := db.Open(srcDB)
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	repo := data.NewRepository(sqlDB, q)
	st, err := repo.GetSiteSettings(context.Background())
	if err != nil {
		_ = sqlDB.Close()
		t.Fatalf("GetSiteSettings: %v", err)
	}
	if st.Theme != "legal" {
		t.Errorf("expected theme=legal, got %q", st.Theme)
	}
	if st.ClientAdminPassword != "" || !auth.CheckPassword("StrongPass123", st.ClientAdminPasswordHash) {
		t.Errorf("expected bcrypt hash without plaintext password")
	}
	_ = sqlDB.Close()

	// Reject short password
	if err := SetAdminPassword(srcDB, "short"); err == nil {
		t.Fatalf("expected error for <8 char password")
	}

	// Backup via VACUUM INTO
	snapPath := filepath.Join(tmp, "snapshots", "snap.db")
	if err := BackupSQLite(srcDB, snapPath); err != nil {
		t.Fatalf("BackupSQLite: %v", err)
	}
	snapDB, err := sql.Open("sqlite", "file:"+snapPath)
	if err != nil {
		t.Fatalf("open snapshot: %v", err)
	}
	defer snapDB.Close()
	var theme string
	if err := snapDB.QueryRowContext(context.Background(), "SELECT theme FROM site_settings LIMIT 1").Scan(&theme); err != nil {
		t.Fatalf("query snapshot: %v", err)
	}
	if theme != "legal" {
		t.Fatalf("expected theme=legal in snapshot, got %q", theme)
	}
}

func TestFleetRenderersAndCreateRollback(t *testing.T) {
	if err := ValidateSiteID("../escape"); err == nil {
		t.Fatalf("expected ValidateSiteID to reject traversal")
	}
	if err := ValidateSiteID("client-01"); err != nil {
		t.Fatalf("unexpected error for valid site id: %v", err)
	}

	cfg := FleetSiteConfig{
		SiteID:     "client-01",
		Preset:     "b2b_legal",
		Theme:      "legal",
		Port:       "8091",
		AdminEmail: "admin@client.ru",
		Domain:     "client.ru",
	}
	env := RenderSiteEnv(cfg)
	if strings.Contains(strings.ToLower(env), "password") {
		t.Fatalf("site.env must not contain password: %s", env)
	}
	caddy := RenderCaddyfile([]FleetSiteConfig{cfg})
	if !strings.Contains(caddy, "client.ru") || !strings.Contains(caddy, "reverse_proxy 127.0.0.1:8091") || !strings.Contains(caddy, "X-Content-Type-Options nosniff") || !strings.Contains(caddy, "Permissions-Policy") || !strings.Contains(caddy, "Strict-Transport-Security") {
		t.Fatalf("unexpected Caddyfile:\n%s", caddy)
	}
	unit := RenderSystemdUnit(cfg, "/opt/sitecraft", "/opt/sitecraft/bin/sitecraft")
	if !strings.Contains(unit, "ExecReload=/bin/kill -HUP $MAINPID") || !strings.Contains(unit, "User=sitecraft") || !strings.Contains(unit, "Environment=APP_ENV=production") {
		t.Fatalf("unexpected systemd unit:\n%s", unit)
	}

	// Fleet Create + Snapshot + Mutate + Rollback
	rootDir := t.TempDir()
	// Symlink repo presets into temp base dir
	absPresets, err := filepath.Abs(filepath.Join("..", "..", "presets"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(absPresets, filepath.Join(rootDir, "presets")); err != nil {
		t.Fatal(err)
	}
	fm := NewFleetManager(rootDir, filepath.Join(rootDir, "fleet_sites"), filepath.Join(rootDir, "bin", "sitecraft"), &bytes.Buffer{})
	badPort := cfg
	badPort.Port = "99999"
	if err := fm.Create(badPort, "FleetPass123"); err == nil {
		t.Fatalf("expected invalid port to be rejected")
	}
	badDomain := cfg
	badDomain.Domain = "evil.ru { respond 200 }"
	if err := fm.Create(badDomain, "FleetPass123"); err == nil {
		t.Fatalf("expected invalid domain to be rejected")
	}
	if err := fm.Create(cfg, "FleetPass123"); err != nil {
		t.Fatalf("FleetManager.Create: %v", err)
	}
	if _, err := fm.Snapshot(cfg.SiteID); err != nil {
		t.Fatalf("FleetManager.Snapshot: %v", err)
	}

	// Mutate DB theme and create stale WAL/SHM marker files
	dbPath := filepath.Join(rootDir, "fleet_sites", cfg.SiteID, "data", "sitecraft.db")
	sqlDB, q, err := db.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	repo := data.NewRepository(sqlDB, q)
	_ = repo.UpdateSiteTheme(context.Background(), "dark")
	_ = sqlDB.Close()
	_ = os.WriteFile(dbPath+"-wal", []byte("stale-wal"), 0o600)
	_ = os.WriteFile(dbPath+"-shm", []byte("stale-shm"), 0o600)

	if err := fm.Rollback(cfg.SiteID, false); err != nil {
		t.Fatalf("FleetManager.Rollback: %v", err)
	}
	if _, err := os.Stat(dbPath + "-wal"); !os.IsNotExist(err) {
		t.Errorf("expected stale -wal removed after rollback")
	}
	if _, err := os.Stat(dbPath + "-shm"); !os.IsNotExist(err) {
		t.Errorf("expected stale -shm removed after rollback")
	}
	restoredDB, rq, err := db.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer restoredDB.Close()
	restoredSettings, _ := data.NewRepository(restoredDB, rq).GetSiteSettings(context.Background())
	if restoredSettings.Theme != "legal" {
		t.Fatalf("expected rolled-back theme=legal, got %q", restoredSettings.Theme)
	}
	// Sanity reference to models package
	_ = models.SiteSettings{}
}

package server_test

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"sitecraft/internal/auth"
	"sitecraft/internal/cache"
	"sitecraft/internal/db"
	"sitecraft/internal/media"
	"sitecraft/internal/server"
)

func setupBenchServer(b *testing.B) *server.Server {
	b.Helper()
	prevLogger := slog.Default()
	slog.SetDefault(slog.New(slog.DiscardHandler))
	b.Cleanup(func() {
		slog.SetDefault(prevLogger)
	})
	cache.GetStore().InvalidateAll()

	dbPath := filepath.Join(b.TempDir(), "bench.db")
	conn, queries, err := db.Open(fmt.Sprintf("file:%s?_pragma=busy_timeout(5000)", dbPath))
	if err != nil {
		b.Fatalf("db.Open: %v", err)
	}
	b.Cleanup(func() {
		_ = conn.Close()
	})

	mediaSvc, err := media.NewService(b.TempDir())
	if err != nil {
		b.Fatalf("media.NewService: %v", err)
	}

	sm := auth.NewSessionManager(conn, false)
	b.Cleanup(func() {
		auth.CloseSessionManager(sm)
	})

	srv, err := server.New(conn, queries, mediaSvc, sm)
	if err != nil {
		b.Fatalf("server.New: %v", err)
	}
	srv.Repo.WithCache(&cache.Store{})
	return srv
}

func BenchmarkServer_Routes(b *testing.B) {
	srv := setupBenchServer(b)

	// Warm caches and handlers
	warm := httptest.NewRequest(http.MethodGet, "/", nil)
	warmRR := httptest.NewRecorder()
	srv.Router.ServeHTTP(warmRR, warm)
	if warmRR.Code != http.StatusOK {
		b.Fatalf("warmup GET / failed with %d", warmRR.Code)
	}

	routes := []struct {
		name string
		path string
	}{
		{"Health", "/health"},
		{"Home", "/"},
		{"Blog", "/blog"},
	}

	for _, rt := range routes {
		b.Run(rt.name, func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				req := httptest.NewRequest(http.MethodGet, rt.path, nil)
				rr := httptest.NewRecorder()
				srv.Router.ServeHTTP(rr, req)
				if rr.Code != http.StatusOK {
					b.Fatalf("GET %s status = %d, want 200", rt.path, rr.Code)
				}
			}
		})
	}
}

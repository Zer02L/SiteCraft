//go:build e2e

package e2e_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
)

var (
	repoRoot      string
	serverBinPath string
)

func TestMain(m *testing.M) {
	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(os.Stderr, "e2e: failed to get cwd: %v\n", err)
		os.Exit(1)
	}
	repoRoot = filepath.Clean(filepath.Join(cwd, ".."))

	var tmpBinDir string
	cleanup := func() {
		if tmpBinDir != "" {
			_ = os.RemoveAll(tmpBinDir)
		}
	}

	if envBin := strings.TrimSpace(os.Getenv("E2E_BIN")); envBin != "" {
		abs, err := filepath.Abs(envBin)
		if err != nil {
			fmt.Fprintf(os.Stderr, "e2e: invalid E2E_BIN %q: %v\n", envBin, err)
			os.Exit(1)
		}
		serverBinPath = abs
	} else {
		candidate := filepath.Join(repoRoot, "bin", "server")
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			serverBinPath = candidate
		} else {
			tmpBinDir, err = os.MkdirTemp("", "sitecraft-e2e-bin-*")
			if err != nil {
				fmt.Fprintf(os.Stderr, "e2e: failed to create temp bin dir: %v\n", err)
				os.Exit(1)
			}
			serverBinPath = filepath.Join(tmpBinDir, "server")
			buildCmd := exec.CommandContext(context.Background(), "go", "build", "-o", serverBinPath, ".") //nolint:gosec // G204: builds local package in TestMain
			buildCmd.Dir = repoRoot
			if out, err := buildCmd.CombinedOutput(); err != nil {
				fmt.Fprintf(os.Stderr, "e2e: failed to build server binary: %v\n%s\n", err, string(out))
				cleanup()
				os.Exit(1)
			}
		}
	}

	code := m.Run()
	cleanup()
	os.Exit(code)
}

func findChromeBinary(t *testing.T) string {
	t.Helper()

	for _, envVar := range []string{"CHROME_BIN", "CHROME_PATH"} {
		if p := strings.TrimSpace(os.Getenv(envVar)); p != "" {
			if info, err := os.Stat(p); err == nil && !info.IsDir() { //nolint:gosec // G703: operator-supplied CHROME_BIN/CHROME_PATH env var in E2E harness
				return p
			}
		}
	}

	for _, name := range []string{"chromium", "chromium-browser", "google-chrome", "google-chrome-stable"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}

	if nixMatches, err := filepath.Glob("/nix/store/*-chromium-*/bin/chromium"); err == nil && len(nixMatches) > 0 {
		sort.Strings(nixMatches)
		for i := len(nixMatches) - 1; i >= 0; i-- {
			candidate := nixMatches[i]
			if strings.Contains(candidate, "unwrapped") {
				continue
			}
			if info, statErr := os.Stat(candidate); statErr == nil && !info.IsDir() {
				return candidate
			}
		}
	}

	for _, name := range []string{"brave", "brave-browser"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}

	for _, p := range []string{
		"/usr/bin/chromium",
		"/usr/bin/chromium-browser",
		"/usr/bin/google-chrome",
		"/usr/bin/brave-browser",
	} {
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p
		}
	}

	if os.Getenv("E2E_ALLOW_SKIP") == "1" {
		t.Skip("Chromium/Chrome binary not found; skipping browser E2E test because E2E_ALLOW_SKIP=1")
	}
	t.Fatal("Chromium/Chrome binary not found (checked CHROME_BIN, CHROME_PATH, PATH, /nix/store, /usr/bin)")
	return ""
}

func freeLocalPort(t *testing.T) int {
	t.Helper()
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to allocate ephemeral port: %v", err)
	}
	defer ln.Close()
	addr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatalf("unexpected listener address type: %T", ln.Addr())
	}
	return addr.Port
}

func cleanEnvWithoutPort(extra ...string) []string {
	env := make([]string, 0, len(os.Environ())+len(extra))
	for _, entry := range os.Environ() {
		if strings.HasPrefix(entry, "PORT=") ||
			strings.HasPrefix(entry, "APP_ENV=") ||
			strings.HasPrefix(entry, "SITECRAFT_ENV=") ||
			strings.HasPrefix(entry, "ADMIN_PASSWORD=") ||
			strings.HasPrefix(entry, "UPLOADS_DIR=") ||
			strings.HasPrefix(entry, "SITECRAFT_DATA_DIR=") {
			continue
		}
		env = append(env, entry)
	}
	return append(env, extra...)
}

type e2eServer struct {
	BaseURL   string
	AdminPass string
	logBuf    *syncBuffer
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.String()
}

func startTestServer(t *testing.T, presetPath string) *e2eServer {
	t.Helper()

	port := freeLocalPort(t)
	tmpDir := t.TempDir()
	dataDir := filepath.Join(tmpDir, "data")
	uploadsDir := filepath.Join(tmpDir, "uploads")
	if err := os.MkdirAll(dataDir, 0o750); err != nil {
		t.Fatalf("mkdir dataDir: %v", err)
	}
	if err := os.MkdirAll(uploadsDir, 0o750); err != nil {
		t.Fatalf("mkdir uploadsDir: %v", err)
	}

	dbPath := filepath.Join(dataDir, "e2e.db")
	listenAddr := fmt.Sprintf("127.0.0.1:%d", port)
	baseURL := "http://" + listenAddr
	adminPass := fmt.Sprintf("e2e-%d-%d", port, time.Now().UnixNano())

	logBuf := &syncBuffer{}
	args := []string{
		"serve",
		"--http", listenAddr,
		"--dir", dataDir,
		"--db", dbPath,
	}
	if presetPath != "" {
		args = append(args, "--preset", presetPath)
	}

	cmd := exec.CommandContext(context.Background(), serverBinPath, args...) //nolint:gosec // G204: launches test server binary resolved in TestMain
	cmd.Dir = repoRoot
	cmd.Stdout = logBuf
	cmd.Stderr = logBuf
	cmd.Env = cleanEnvWithoutPort(
		"APP_ENV=development",
		"ADMIN_PASSWORD="+adminPass,
		"UPLOADS_DIR="+uploadsDir,
		"SITECRAFT_DATA_DIR="+dataDir,
	)

	if err := cmd.Start(); err != nil {
		t.Fatalf("failed to start server: %v", err)
	}

	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Signal(syscall.SIGINT)
			done := make(chan struct{})
			go func() {
				_ = cmd.Wait()
				close(done)
			}()
			select {
			case <-done:
			case <-time.After(3 * time.Second):
				_ = cmd.Process.Kill()
				<-done
			}
		}
		if t.Failed() {
			t.Logf("E2E server logs (%s):\n%s", baseURL, logBuf.String())
		}
	})

	client := &http.Client{Timeout: 2 * time.Second}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, baseURL+"/health", nil)
		if err == nil {
			resp, err := client.Do(req)
			if err == nil {
				_ = resp.Body.Close()
				if resp.StatusCode == http.StatusOK {
					return &e2eServer{BaseURL: baseURL, AdminPass: adminPass, logBuf: logBuf}
				}
			}
		}
		time.Sleep(100 * time.Millisecond)
	}

	t.Fatalf("server failed to become healthy within 10s; logs:\n%s", logBuf.String())
	return nil
}

type browserSession struct {
	Ctx      context.Context
	mu       sync.Mutex
	jsErrors []string
}

func (b *browserSession) recordJSError(msg string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.jsErrors = append(b.jsErrors, msg)
}

func (b *browserSession) JSErrors() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]string, len(b.jsErrors))
	copy(out, b.jsErrors)
	return out
}

func newBrowserTab(t *testing.T, width, height int, blockExternal bool) *browserSession {
	t.Helper()

	chromeBin := findChromeBinary(t)
	profileDir := t.TempDir()

	allocOpts := []chromedp.ExecAllocatorOption{
		chromedp.ExecPath(chromeBin),
		chromedp.UserDataDir(profileDir),
		chromedp.Headless,
		chromedp.NoSandbox,
		chromedp.DisableGPU,
		chromedp.NoFirstRun,
		chromedp.NoDefaultBrowserCheck,
		chromedp.Flag("disable-dev-shm-usage", true),
		chromedp.Flag("disable-background-networking", true),
		chromedp.Flag("disable-sync", true),
		chromedp.Flag("mute-audio", true),
		chromedp.WindowSize(width, height),
	}

	allocCtx, cancelAlloc := chromedp.NewExecAllocator(context.Background(), allocOpts...)
	t.Cleanup(cancelAlloc)

	tabCtx, cancelTab := chromedp.NewContext(allocCtx)
	t.Cleanup(cancelTab)

	runCtx, cancelRun := context.WithTimeout(tabCtx, 60*time.Second)
	t.Cleanup(cancelRun)

	sess := &browserSession{Ctx: runCtx}

	if err := chromedp.Do(runCtx, chromedp.Func(func(ctx context.Context, target *chromedp.Target) error {
		if _, err := cdp.Call(ctx, target, page.Enable, page.EnableParams{}); err != nil {
			return err
		}
		if _, err := cdp.Call(ctx, target, runtime.Enable, cdp.Empty{}); err != nil {
			return err
		}
		if blockExternal {
			if _, err := cdp.Call(ctx, target, network.Enable, network.EnableParams{}); err != nil {
				return err
			}
			_, err := cdp.Call(ctx, target, network.SetBlockedURLs, network.SetBlockedURLsParams{
				URLPatterns: []*network.BlockPattern{
					{URLPattern: "https://telegram.org/*", Block: true},
					{URLPattern: "https://images.unsplash.com/*", Block: true},
					{URLPattern: "https://yandex.ru/*", Block: true},
					{URLPattern: "https://mc.yandex.ru/*", Block: true},
					{URLPattern: "https://challenges.cloudflare.com/*", Block: true},
				},
			})
			return err
		}
		return nil
	})); err != nil {
		t.Fatalf("failed to initialize browser tab CDP domains: %v", err)
	}

	exceptions := chromedp.Events(runCtx, runtime.ExceptionThrown)
	go func() {
		for ev, err := range exceptions {
			if err != nil {
				return
			}
			if ev.ExceptionDetails != nil {
				msg := ev.ExceptionDetails.Text
				if ev.ExceptionDetails.Exception != nil && ev.ExceptionDetails.Exception.Description != "" {
					msg += ": " + ev.ExceptionDetails.Exception.Description
				}
				sess.recordJSError(msg)
			}
		}
	}()

	return sess
}

func enableAutoAcceptDialogs(t *testing.T, ctx context.Context) {
	t.Helper()
	opening := chromedp.Events(ctx, page.JavascriptDialogOpening)
	go func() {
		for _, err := range opening {
			if err != nil {
				return
			}
			go func() {
				if err := chromedp.Do(ctx, chromedp.Func(func(ctx context.Context, target *chromedp.Target) error {
					_, err := cdp.Call(ctx, target, page.HandleJavaScriptDialog, page.HandleJavaScriptDialogParams{
						Accept: true,
					})
					return err
				})); err != nil && !errors.Is(err, context.Canceled) {
					return
				}
			}()
		}
	}()
}

func evalBoolWithRetry(ctx context.Context, expr string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	var lastErr error
	for time.Now().Before(deadline) {
		ok, err := chromedp.Run(ctx, chromedp.Evaluate[bool](expr))
		if err == nil && ok {
			return nil
		}
		lastErr = err
		time.Sleep(100 * time.Millisecond)
	}
	if lastErr != nil {
		return fmt.Errorf("condition %q timed out: %w", expr, lastErr)
	}
	return fmt.Errorf("condition %q did not become true within %s", expr, timeout)
}

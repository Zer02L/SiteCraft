package media_test

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"sitecraft/internal/media"
)

func encodeTestPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{R: uint8(x % 256), G: uint8(y % 256), B: 180, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func TestThumbnail_WebPFallbackWithoutCWEBP(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	svc, err := media.NewService(t.TempDir())
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	fname := "sample.png"
	if err := os.WriteFile(filepath.Join(svc.OriginalsDir(), fname), encodeTestPNG(t, 400, 300), 0o600); err != nil {
		t.Fatalf("write original: %v", err)
	}
	thumbPath, err := svc.GetOrGenerateThumbnail("sm", fname)
	if err != nil {
		t.Fatalf("GetOrGenerateThumbnail: %v", err)
	}
	if _, err := os.Stat(thumbPath); err != nil {
		t.Fatalf("expected thumbnail at %s: %v", thumbPath, err)
	}
	webpPath := filepath.Join(filepath.Dir(thumbPath), "sample.webp")
	if _, err := os.Stat(webpPath); !os.IsNotExist(err) {
		t.Fatalf("expected no .webp sidecar without cwebp, got err=%v", err)
	}
}

func TestThumbnail_MockCWEBPServesWebPWhenSmaller(t *testing.T) {
	binDir := t.TempDir()
	mockScript := filepath.Join(binDir, "cwebp")
	script := "#!/bin/sh\nout=\"\"\nprev=\"\"\nfor arg in \"$@\"; do\n  if [ \"$prev\" = \"-o\" ]; then out=\"$arg\"; fi\n  prev=\"$arg\"\ndone\nprintf 'RIFFWEBPDATA' > \"$out\"\n"
	if err := os.WriteFile(mockScript, []byte(script), 0o700); err != nil { //nolint:gosec // G306: executable mock script in isolated test TempDir
		t.Fatalf("write mock cwebp: %v", err)
	}
	t.Setenv("PATH", binDir)

	svc, err := media.NewService(t.TempDir())
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	fname := "banner.png"
	if err := os.WriteFile(filepath.Join(svc.OriginalsDir(), fname), encodeTestPNG(t, 640, 480), 0o600); err != nil {
		t.Fatalf("write original: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/media/sm/"+fname, nil)
	req.Header.Set("Accept", "image/webp,*/*")
	rr := httptest.NewRecorder()
	svc.ServeMediaHandler().ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rr.Code)
	}
	if ct := rr.Header().Get("Content-Type"); ct != "image/webp" {
		t.Fatalf("expected Content-Type image/webp, got %q", ct)
	}
	if vary := rr.Header().Get("Vary"); vary != "Accept" {
		t.Fatalf("expected Vary: Accept, got %q", vary)
	}
	if rr.Body.String() != "RIFFWEBPDATA" {
		t.Fatalf("unexpected body: %q", rr.Body.String())
	}
}

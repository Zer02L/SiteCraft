package media_test

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"sitecraft/internal/media"
)

func TestMediaUploadAndThumbnail(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "sitecraft_media_test_*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	svc, err := media.NewService(tempDir)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	// Create test in-memory PNG
	img := image.NewRGBA(image.Rect(0, 0, 400, 300))
	for x := 0; x < 400; x++ {
		for y := 0; y < 300; y++ {
			img.Set(x, y, color.RGBA{R: 200, G: 100, B: 50, A: 255})
		}
	}
	var imgBuf bytes.Buffer
	if err := png.Encode(&imgBuf, img); err != nil {
		t.Fatalf("png encode failed: %v", err)
	}

	// Prepare multipart request
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	part, err := writer.CreateFormFile("file", "sample_image.png")
	if err != nil {
		t.Fatalf("CreateFormFile failed: %v", err)
	}
	_, _ = part.Write(imgBuf.Bytes())
	_ = writer.Close()

	req := httptest.NewRequest("POST", "/media/upload", body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	rr := httptest.NewRecorder()

	uploadHandler := svc.UploadHandler()
	uploadHandler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("upload handler failed with status %d: %s", rr.Code, rr.Body.String())
	}

	// Test serving thumbnail
	parts := bytes.Split(rr.Body.Bytes(), []byte(`"filename":"`))
	if len(parts) < 2 {
		t.Fatalf("unexpected JSON: %s", rr.Body.String())
	}
	filename := string(bytes.Split(parts[1], []byte(`"`))[0])

	thumbReq := httptest.NewRequest("GET", "/media/thumb/"+filename, nil)
	thumbRR := httptest.NewRecorder()
	serveHandler := svc.ServeMediaHandler()
	serveHandler.ServeHTTP(thumbRR, thumbReq)

	if thumbRR.Code != http.StatusOK {
		t.Fatalf("serve media failed with status %d", thumbRR.Code)
	}
	if cacheCtrl := thumbRR.Header().Get("Cache-Control"); cacheCtrl == "" {
		t.Errorf("expected Cache-Control header, got empty")
	}

	// Test serving with WebP content negotiation
	webpPath := tempDir + "/originals/" + filename[:len(filename)-4] + ".webp"
	_ = os.WriteFile(webpPath, []byte("fake-webp-content"), 0o600)

	rawReq := httptest.NewRequest("GET", "/media/raw/"+filename, nil)
	rawReq.Header.Set("Accept", "image/webp,image/apng,image/*,*/*;q=0.8")
	rawRR := httptest.NewRecorder()
	serveHandler.ServeHTTP(rawRR, rawReq)

	if rawRR.Code != http.StatusOK {
		t.Fatalf("serve media with webp accept failed with status %d", rawRR.Code)
	}
	if ct := rawRR.Header().Get("Content-Type"); ct != "image/webp" {
		t.Errorf("expected Content-Type image/webp, got %s", ct)
	}
	if vary := rawRR.Header().Get("Vary"); vary != "Accept" {
		t.Errorf("expected Vary: Accept, got %s", vary)
	}
}

func uploadTestMedia(t *testing.T, svc *media.Service, filename string, data []byte) (int, string) {
	t.Helper()
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		t.Fatalf("CreateFormFile: %v", err)
	}
	if _, err := part.Write(data); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/media/upload", body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	rr := httptest.NewRecorder()
	svc.UploadHandler().ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		return rr.Code, rr.Body.String()
	}
	var resp struct {
		Filename string `json:"filename"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode upload response: %v", err)
	}
	return rr.Code, resp.Filename
}

func TestParseDimensionsAllowlistAndMaxBounds(t *testing.T) {
	for _, valid := range []string{"thumb", "sm", "md", "lg", "xl", "raw", "150x150", "1920x1080", "2560x1440"} {
		w, h, ok := media.ParseAllowedDimensions(valid)
		if !ok {
			t.Errorf("expected %q to be allowed", valid)
		}
		if w > media.MaxThumbnailDimension || h > media.MaxThumbnailDimension {
			t.Errorf("%q exceeded MaxThumbnailDimension: %dx%d", valid, w, h)
		}
	}
	for _, invalid := range []string{"99999x99999", "3000x3000", "123x456", "../evil", "0x0", "-10x10"} {
		if _, _, ok := media.ParseAllowedDimensions(invalid); ok {
			t.Errorf("expected %q to be rejected by allowlist", invalid)
		}
	}

	svc, err := media.NewService(t.TempDir())
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 100, 100))
	var imgBuf bytes.Buffer
	_ = png.Encode(&imgBuf, img)
	code, saved := uploadTestMedia(t, svc, "box.png", imgBuf.Bytes())
	if code != http.StatusOK {
		t.Fatalf("upload failed: %d %s", code, saved)
	}

	req := httptest.NewRequest(http.MethodGet, "/media/99999x99999/"+saved, nil)
	rr := httptest.NewRecorder()
	svc.ServeMediaHandler().ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request for disallowed dimension, got %d", rr.Code)
	}
}

func TestThumbnailPreservesAspectRatio(t *testing.T) {
	svc, err := media.NewService(t.TempDir())
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	// 400x200 (2:1 landscape) scaled into thumb (150x150 max box) must produce 150x75, not stretched 150x150.
	img := image.NewRGBA(image.Rect(0, 0, 400, 200))
	for x := 0; x < 400; x++ {
		for y := 0; y < 200; y++ {
			img.Set(x, y, color.RGBA{R: 50, G: 120, B: 220, A: 255})
		}
	}
	var imgBuf bytes.Buffer
	if err := png.Encode(&imgBuf, img); err != nil {
		t.Fatalf("png encode: %v", err)
	}
	code, saved := uploadTestMedia(t, svc, "wide.png", imgBuf.Bytes())
	if code != http.StatusOK {
		t.Fatalf("upload failed: %d %s", code, saved)
	}

	req := httptest.NewRequest(http.MethodGet, "/media/thumb/"+saved, nil)
	rr := httptest.NewRecorder()
	svc.ServeMediaHandler().ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("serve thumb failed: %d", rr.Code)
	}

	thumbImg, _, err := image.Decode(bytes.NewReader(rr.Body.Bytes()))
	if err != nil {
		t.Fatalf("decode thumb PNG: %v", err)
	}
	b := thumbImg.Bounds()
	if b.Dx() != 150 || b.Dy() != 75 {
		t.Errorf("expected aspect-ratio preserved thumbnail 150x75, got %dx%d", b.Dx(), b.Dy())
	}
}

func TestSVGServingSandboxHeadersAndValidation(t *testing.T) {
	svc, err := media.NewService(t.TempDir())
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	// Spoofed .svg.html or non-SVG content must be rejected
	badCode, _ := uploadTestMedia(t, svc, "evil.svg.html", []byte("<svg><script>alert(1)</script></svg>"))
	if badCode != http.StatusBadRequest {
		t.Errorf("expected 400 for .svg.html spoofed extension, got %d", badCode)
	}
	nonSVGCode, _ := uploadTestMedia(t, svc, "fake.svg", []byte("<html><script>alert(1)</script></html>"))
	if nonSVGCode != http.StatusBadRequest {
		t.Errorf("expected 400 for non-SVG payload with .svg extension, got %d", nonSVGCode)
	}

	// Valid SVG must be served with sandbox CSP and attachment disposition
	svgCode, savedSVG := uploadTestMedia(t, svc, "logo.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"><rect width="10" height="10"/></svg>`))
	if svgCode != http.StatusOK {
		t.Fatalf("expected 200 for valid SVG, got %d (%s)", svgCode, savedSVG)
	}

	req := httptest.NewRequest(http.MethodGet, "/media/raw/"+savedSVG, nil)
	rr := httptest.NewRecorder()
	svc.ServeMediaHandler().ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("serve SVG failed: %d", rr.Code)
	}
	if csp := rr.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "sandbox") {
		t.Errorf("expected sandbox CSP header on SVG, got %q", csp)
	}
	if disp := rr.Header().Get("Content-Disposition"); !strings.HasPrefix(disp, "attachment;") {
		t.Errorf("expected attachment Content-Disposition on SVG, got %q", disp)
	}
	if nosniff := rr.Header().Get("X-Content-Type-Options"); nosniff != "nosniff" {
		t.Errorf("expected X-Content-Type-Options: nosniff, got %q", nosniff)
	}
}

func TestSaveUpload_RejectsFakeWebP(t *testing.T) {
	svc, err := media.NewService(t.TempDir())
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	code, _ := uploadTestMedia(t, svc, "evil.webp", []byte("<html><script>alert(1)</script></html>"))
	if code != http.StatusBadRequest {
		t.Fatalf("expected 400 for HTML disguised as .webp, got %d", code)
	}
}

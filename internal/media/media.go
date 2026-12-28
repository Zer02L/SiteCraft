package media

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"golang.org/x/image/draw"
)

var allowedMIMEs = map[string]string{
	"image/jpeg":    ".jpg",
	"image/png":     ".png",
	"image/webp":    ".webp",
	"image/gif":     ".gif",
	"image/svg+xml": ".svg",
}

const (
	MaxUploadSize         = 25 << 20 // 25 MB
	MaxThumbnailDimension = 2560
	maxDecodeDimension    = 16384
	maxDecodePixels       = 50_000_000
)

// ErrInvalidDimensions is returned when requested thumbnail dimensions are not in the allowlist.
var ErrInvalidDimensions = errors.New("unsupported thumbnail dimensions")

var allowedExplicitDimensions = map[string][2]int{
	"150x150":   {150, 150},
	"320x240":   {320, 240},
	"400x300":   {400, 300},
	"640x480":   {640, 480},
	"800x600":   {800, 600},
	"1024x768":  {1024, 768},
	"1200x800":  {1200, 800},
	"1280x720":  {1280, 720},
	"1600x900":  {1600, 900},
	"1920x1080": {1920, 1080},
	"2560x1440": {2560, 1440},
}

// Service manages uploads, image conversions, resizing and cached thumbnail serving.
type Service struct {
	baseDir    string
	origDir    string
	cacheDir   string
	resizeLock sync.Mutex
}

// NewService creates a new media service with base directory (default "/data/uploads" or "pb_data/uploads").
func NewService(baseDir string) (*Service, error) {
	if baseDir == "" {
		baseDir = os.Getenv("UPLOADS_DIR")
	}
	if baseDir == "" {
		baseDir = "data/uploads"
	}

	origDir := filepath.Join(filepath.Clean(baseDir), "originals")
	cacheDir := filepath.Join(filepath.Clean(baseDir), "cache")

	if err := os.MkdirAll(origDir, 0o750); err != nil { //nolint:gosec // G703: baseDir is server-configured upload root
		return nil, fmt.Errorf("failed to create originals dir: %w", err)
	}
	if err := os.MkdirAll(cacheDir, 0o750); err != nil { //nolint:gosec // G703: baseDir is server-configured upload root
		return nil, fmt.Errorf("failed to create cache dir: %w", err)
	}

	return &Service{
		baseDir:  baseDir,
		origDir:  origDir,
		cacheDir: cacheDir,
	}, nil
}

// BaseDir returns the configured uploads root directory.
func (s *Service) BaseDir() string {
	return s.baseDir
}

// OriginalsDir returns the configured directory for original uploaded files.
func (s *Service) OriginalsDir() string {
	return s.origDir
}

// CacheDir returns the configured directory for cached thumbnails.
func (s *Service) CacheDir() string {
	return s.cacheDir
}

// DeleteFile removes an uploaded original file and all of its cached thumbnails safely via os.OpenRoot.
func (s *Service) DeleteFile(filename string) error {
	raw := strings.TrimSpace(filename)
	if raw == "" || strings.ContainsAny(raw, `/\`) || raw == "." || raw == ".." {
		return os.ErrInvalid
	}
	base := filepath.Base(raw)
	if base != raw || base == "" || base == "." || base == ".." {
		return os.ErrInvalid
	}

	origRoot, err := os.OpenRoot(s.origDir)
	if err != nil {
		return fmt.Errorf("failed to open originals root: %w", err)
	}
	defer origRoot.Close()

	if err := origRoot.Remove(base); err != nil {
		return err
	}

	// Best-effort cleanup of cached thumbnails across all size subdirectories (and sidecar .webp).
	webpName := strings.TrimSuffix(base, filepath.Ext(base)) + ".webp"
	entries, err := os.ReadDir(s.cacheDir)
	if err == nil {
		cacheRoot, rootErr := os.OpenRoot(s.cacheDir)
		if rootErr == nil {
			defer cacheRoot.Close()
			for _, e := range entries {
				if !e.IsDir() {
					continue
				}
				sizeDir := e.Name()
				if sizeRoot, err := cacheRoot.OpenRoot(sizeDir); err == nil {
					_ = sizeRoot.Remove(base)
					if webpName != base {
						_ = sizeRoot.Remove(webpName)
					}
					_ = sizeRoot.Close()
				}
			}
		}
	}
	return nil
}

// SaveUpload validates size & MIME type and stores file into originals directory.
func (s *Service) SaveUpload(file io.Reader, header *multipart.FileHeader) (string, error) {
	if header.Size > MaxUploadSize {
		return "", fmt.Errorf("file size %d exceeds max %d bytes", header.Size, MaxUploadSize)
	}

	// Read first 512 bytes for MIME detection
	buf := make([]byte, 512)
	n, err := io.ReadFull(file, buf)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return "", fmt.Errorf("failed to read file header: %w", err)
	}
	mimeType := http.DetectContentType(buf[:n])
	if baseMIME, _, hasParam := strings.Cut(mimeType, ";"); hasParam {
		mimeType = strings.TrimSpace(baseMIME)
	}

	// Fallback to header content type if detection is generic octet-stream
	if mimeType == "application/octet-stream" && header.Header.Get("Content-Type") != "" {
		hdrType := header.Header.Get("Content-Type")
		if baseMIME, _, hasParam := strings.Cut(hdrType, ";"); hasParam {
			hdrType = strings.TrimSpace(baseMIME)
		}
		mimeType = hdrType
	}

	// Normalize and validate SVG strictly by suffix and <svg root marker
	isSVGExt := strings.EqualFold(filepath.Ext(header.Filename), ".svg")
	hasSVGTag := strings.Contains(strings.ToLower(string(buf[:n])), "<svg")
	if isSVGExt {
		if !hasSVGTag {
			return "", errors.New("invalid SVG content: missing <svg root element")
		}
		mimeType = "image/svg+xml"
	} else if mimeType == "image/svg+xml" && !hasSVGTag {
		return "", errors.New("invalid SVG content: missing <svg root element")
	}

	ext, ok := allowedMIMEs[mimeType]
	if !ok {
		// Allow webp by extension only when RIFF/WEBP magic bytes match.
		if strings.EqualFold(filepath.Ext(header.Filename), ".webp") &&
			n >= 12 && string(buf[:4]) == "RIFF" && string(buf[8:12]) == "WEBP" {
			ext = ".webp"
		} else {
			return "", fmt.Errorf("unsupported image format: %s", mimeType)
		}
	}

	rawName := strings.TrimSuffix(filepath.Base(header.Filename), filepath.Ext(header.Filename))
	cleanName := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, rawName)

	filename := fmt.Sprintf("%s_%s%s", uuid.New().String()[:8], cleanName, ext)
	root, err := os.OpenRoot(s.origDir)
	if err != nil {
		return "", fmt.Errorf("failed to open originals root: %w", err)
	}
	defer root.Close()

	dst, err := root.Create(filename)
	if err != nil {
		return "", fmt.Errorf("failed to create destination file: %w", err)
	}

	if _, err := dst.Write(buf[:n]); err != nil {
		_ = dst.Close()
		_ = root.Remove(filename)
		return "", err
	}
	remainingLimit := MaxUploadSize - int64(n)
	written, err := io.Copy(dst, io.LimitReader(file, remainingLimit+1))
	if err != nil {
		_ = dst.Close()
		_ = root.Remove(filename)
		return "", err
	}
	if written > remainingLimit {
		_ = dst.Close()
		_ = root.Remove(filename)
		return "", fmt.Errorf("file size exceeds max %d bytes", MaxUploadSize)
	}
	if err := dst.Close(); err != nil {
		_ = root.Remove(filename)
		return "", err
	}

	return filename, nil
}

// ParseAllowedDimensions validates size aliases or allowlisted WxH strings (bounded by MaxThumbnailDimension).
func ParseAllowedDimensions(sizeStr string) (int, int, bool) {
	switch strings.ToLower(strings.TrimSpace(sizeStr)) {
	case "thumb", "avatar":
		return 150, 150, true
	case "sm":
		return 320, 240, true
	case "md":
		return 640, 480, true
	case "lg":
		return 1200, 800, true
	case "xl":
		return 1920, 1280, true
	case "raw", "original":
		return 0, 0, true
	}

	if dims, ok := allowedExplicitDimensions[strings.ToLower(strings.TrimSpace(sizeStr))]; ok {
		if dims[0] > 0 && dims[1] > 0 && dims[0] <= MaxThumbnailDimension && dims[1] <= MaxThumbnailDimension {
			return dims[0], dims[1], true
		}
	}
	return 0, 0, false
}

// ParseDimensions parses standard size aliases or allowlisted WxH strings.
func ParseDimensions(sizeStr string) (int, int) {
	w, h, ok := ParseAllowedDimensions(sizeStr)
	if !ok {
		return 0, 0
	}
	return w, h
}

func fitWithinBounds(srcW, srcH, maxW, maxH int) (int, int) {
	if srcW <= 0 || srcH <= 0 {
		return maxW, maxH
	}
	if srcW <= maxW && srcH <= maxH {
		return srcW, srcH
	}
	scale := math.Min(float64(maxW)/float64(srcW), float64(maxH)/float64(srcH))
	dstW := max(1, int(math.Round(float64(srcW)*scale)))
	dstH := max(1, int(math.Round(float64(srcH)*scale)))
	return dstW, dstH
}

// GetOrGenerateThumbnail returns path to cached thumbnail or original image.
func (s *Service) GetOrGenerateThumbnail(sizeStr, filename string) (string, error) {
	width, height, ok := ParseAllowedDimensions(sizeStr)
	if !ok {
		return "", ErrInvalidDimensions
	}

	filename = filepath.Base(filename)
	if filename == "" || filename == "." || filename == ".." {
		return "", os.ErrNotExist
	}
	origPath := filepath.Join(s.origDir, filename)

	// If original not found in originals, check public/ or ui/assets as fallback
	if _, err := os.Stat(origPath); err != nil {
		fallbackPath := filepath.Join("public", filename)
		if _, err2 := os.Stat(fallbackPath); err2 == nil {
			origPath = fallbackPath
		} else {
			return "", os.ErrNotExist
		}
	}

	if width == 0 && height == 0 {
		return origPath, nil
	}
	if strings.EqualFold(filepath.Ext(origPath), ".svg") {
		return origPath, nil
	}

	canonicalSize := fmt.Sprintf("%dx%d", width, height)
	cachedFile := filepath.Join(s.cacheDir, canonicalSize, filename)
	if _, err := os.Stat(cachedFile); err == nil {
		return cachedFile, nil
	}

	s.resizeLock.Lock()
	defer s.resizeLock.Unlock()

	// Double check under lock
	if _, err := os.Stat(cachedFile); err == nil {
		return cachedFile, nil
	}

	// Generate resized thumbnail
	f, err := os.Open(origPath)
	if err != nil {
		return origPath, nil
	}
	defer f.Close()

	cfg, _, err := image.DecodeConfig(f)
	if err != nil {
		// If decoding failed (e.g. raw webp), return original
		return origPath, nil
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxDecodeDimension || cfg.Height > maxDecodeDimension || int64(cfg.Width)*int64(cfg.Height) > maxDecodePixels {
		return "", ErrInvalidDimensions
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return origPath, nil
	}

	srcImg, format, err := image.Decode(f)
	if err != nil {
		// If decoding failed (e.g. raw webp), return original
		return origPath, nil
	}

	srcBounds := srcImg.Bounds()
	dstW, dstH := fitWithinBounds(srcBounds.Dx(), srcBounds.Dy(), width, height)
	dstImg := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	draw.BiLinear.Scale(dstImg, dstImg.Bounds(), srcImg, srcBounds, draw.Over, nil)

	if err := os.MkdirAll(filepath.Dir(cachedFile), 0o750); err != nil {
		return origPath, nil
	}

	tmpFile := cachedFile + ".tmp"
	out, err := os.Create(tmpFile)
	if err != nil {
		return origPath, nil
	}

	var encErr error
	switch format {
	case "png":
		encErr = png.Encode(out, dstImg)
	case "gif":
		encErr = gif.Encode(out, dstImg, nil)
	default:
		encErr = jpeg.Encode(out, dstImg, &jpeg.Options{Quality: 85})
	}
	closeErr := out.Close()
	if encErr != nil || closeErr != nil {
		_ = os.Remove(tmpFile)
		return origPath, nil
	}
	if err := os.Rename(tmpFile, cachedFile); err != nil {
		_ = os.Remove(tmpFile)
		return origPath, nil
	}
	tryGenerateWebP(cachedFile)

	return cachedFile, nil
}

// tryGenerateWebP creates a sidecar .webp file next to srcPath when cwebp is installed
// and keeps it only if it is smaller than the encoded source thumbnail.
func tryGenerateWebP(srcPath string) {
	cwebpBin, err := exec.LookPath("cwebp")
	if err != nil {
		return
	}
	srcInfo, err := os.Stat(srcPath)
	if err != nil || srcInfo.IsDir() {
		return
	}
	webpPath := strings.TrimSuffix(srcPath, filepath.Ext(srcPath)) + ".webp"
	tmpPath := webpPath + ".tmp"
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, cwebpBin, "-quiet", "-q", "82", srcPath, "-o", tmpPath) //nolint:gosec // G204: binary resolved via LookPath, paths controlled by media service
	if err := cmd.Run(); err != nil {
		_ = os.Remove(tmpPath)
		return
	}
	tmpInfo, err := os.Stat(tmpPath)
	if err != nil || tmpInfo.Size() == 0 || tmpInfo.Size() >= srcInfo.Size() {
		_ = os.Remove(tmpPath)
		return
	}
	if err := os.Rename(tmpPath, webpPath); err != nil {
		_ = os.Remove(tmpPath)
	}
}

// ServeMediaHandler returns an http.HandlerFunc that streams the requested media file with long-term cache headers.
func (s *Service) ServeMediaHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/media/"), "/")
		if len(parts) < 2 {
			http.NotFound(w, r)
			return
		}

		sizeStr := parts[0]
		filename := filepath.Base(strings.Join(parts[1:], "/"))

		filePath, err := s.GetOrGenerateThumbnail(sizeStr, filename)
		if err != nil {
			if errors.Is(err, ErrInvalidDimensions) {
				http.Error(w, "Invalid media dimensions", http.StatusBadRequest)
				return
			}
			http.NotFound(w, r)
			return
		}

		w.Header().Set("X-Content-Type-Options", "nosniff")
		// Set long-term immutable cache headers
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")

		// Serve SVG strictly sandboxed as attachment to prevent inline script execution.
		if strings.EqualFold(filepath.Ext(filePath), ".svg") {
			w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
			w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filepath.Base(filePath)))
			w.Header().Set("Content-Type", "image/svg+xml")
			http.ServeFile(w, r, filePath)
			return
		}

		// Automatic WebP content negotiation: if client supports WebP,
		// serve the WebP duplicate if available, saving bandwidth.
		if strings.Contains(r.Header.Get("Accept"), "image/webp") {
			webpPath := strings.TrimSuffix(filePath, filepath.Ext(filePath)) + ".webp"
			if fi, err := os.Stat(webpPath); err == nil && !fi.IsDir() {
				w.Header().Set("Vary", "Accept")
				w.Header().Set("Content-Type", "image/webp")
				http.ServeFile(w, r, webpPath)
				return
			}
		}

		http.ServeFile(w, r, filePath)
	}
}

// UploadHandler processes multipart form upload and returns JSON response with generated paths.
func (s *Service) UploadHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, MaxUploadSize+(1<<20))
		if err := r.ParseMultipartForm(MaxUploadSize); err != nil { //nolint:gosec // G120: request body bounded via http.MaxBytesReader above
			http.Error(w, "Upload too large", http.StatusBadRequest)
			return
		}

		file, header, err := r.FormFile("file")
		if err != nil {
			http.Error(w, "Missing file parameter", http.StatusBadRequest)
			return
		}
		defer file.Close()

		savedName, err := s.SaveUpload(file, header)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		resp := map[string]interface{}{
			"success":   true,
			"filename":  savedName,
			"url":       "/media/raw/" + savedName,
			"thumb_url": "/media/thumb/" + savedName,
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}
}

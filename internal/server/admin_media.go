package server

import (
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"sitecraft/internal/db"
	"sitecraft/internal/media"
	"sitecraft/internal/models"
	"sitecraft/ui/pages"

	"github.com/go-chi/chi/v5"
)

func formatByteSize(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f МБ", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f КБ", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d Б", n)
	}
}

func readImageDimensions(fullPath string) string {
	f, err := os.Open(filepath.Clean(fullPath)) //nolint:gosec // G703: server-controlled media directory path
	if err != nil {
		return ""
	}
	defer f.Close()
	cfg, _, err := image.DecodeConfig(f)
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return ""
	}
	return fmt.Sprintf("%d×%d", cfg.Width, cfg.Height)
}

type mediaUsageIndex struct {
	articles  []models.ArticleItem
	trashed   []models.ArticleItem
	blocks    []db.PageBlock
	sitePhoto string
}

// loadMediaUsageIndex fetches all media-referencing records once to avoid N+1 scans per file.
func (s *Server) loadMediaUsageIndex(ctx context.Context) mediaUsageIndex {
	var idx mediaUsageIndex
	if s.Repo != nil {
		if articles, err := s.Repo.GetAllArticles(ctx); err == nil {
			idx.articles = articles
		}
		if trashed, err := s.Repo.GetTrashedArticles(ctx); err == nil {
			idx.trashed = trashed
		}
	}
	if s.Queries != nil {
		if blocks, err := s.Queries.ListAllPageBlocks(ctx); err == nil {
			idx.blocks = blocks
		}
		if content, err := s.Queries.GetSiteContent(ctx); err == nil {
			idx.sitePhoto = content.Photo
		}
	}
	return idx
}

func (idx mediaUsageIndex) count(filename string) int {
	count := 0
	for _, a := range idx.articles {
		if strings.Contains(a.CoverImage, filename) || strings.Contains(a.Content, filename) {
			count++
		}
	}
	for _, a := range idx.trashed {
		if strings.Contains(a.CoverImage, filename) || strings.Contains(a.Content, filename) {
			count++
		}
	}
	for _, b := range idx.blocks {
		if strings.Contains(b.Content, filename) || strings.Contains(b.Payload, filename) || strings.Contains(b.Title, filename) {
			count++
		}
	}
	if strings.Contains(idx.sitePhoto, filename) {
		count++
	}
	return count
}

func (s *Server) mediaUploadsDir() string {
	if s.Media != nil && s.Media.OriginalsDir() != "" {
		return s.Media.OriginalsDir()
	}
	return "data/uploads/originals"
}

func (s *Server) listMediaURLs() []string {
	var urls []string
	if entries, err := os.ReadDir(s.mediaUploadsDir()); err == nil {
		for _, e := range entries {
			if !e.IsDir() {
				urls = append(urls, "/media/raw/"+e.Name())
			}
		}
	}
	if pubEntries, err := os.ReadDir("public"); err == nil {
		for _, e := range pubEntries {
			if !e.IsDir() && (strings.HasSuffix(e.Name(), ".png") || strings.HasSuffix(e.Name(), ".jpg")) {
				urls = append(urls, "/media/raw/"+e.Name())
			}
		}
	}
	return urls
}

func (s *Server) HandleAdminTabMedia(w http.ResponseWriter, r *http.Request) {
	files := s.scanMediaFilesWithMeta(r.Context())
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pages.AdminMediaTab(files).Render(r.Context(), w)
}

func (s *Server) scanMediaFilesWithMeta(ctx context.Context) []pages.MediaFileItem {
	altMap := make(map[string]string)
	if s.Queries != nil {
		if metas, err := s.Queries.ListMediaMeta(ctx); err == nil {
			for _, m := range metas {
				altMap[m.Filename] = m.AltText
			}
		}
	}
	usageIdx := s.loadMediaUsageIndex(ctx)

	var items []pages.MediaFileItem
	uploadsDir := s.mediaUploadsDir()
	entries, err := os.ReadDir(uploadsDir)
	if err == nil {
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			name := e.Name()
			fullPath := filepath.Join(uploadsDir, name)
			var sizeStr string
			if info, statErr := e.Info(); statErr == nil {
				sizeStr = formatByteSize(info.Size())
			}
			items = append(items, pages.MediaFileItem{
				Filename:   name,
				URL:        "/media/raw/" + name,
				ThumbURL:   "/media/thumb/" + name,
				SizeStr:    sizeStr,
				Dimensions: readImageDimensions(fullPath),
				AltText:    altMap[name],
				UsageCount: usageIdx.count(name),
			})
		}
	}
	// Also fallback public/ images
	pubEntries, err := os.ReadDir("public")
	if err == nil {
		for _, e := range pubEntries {
			if !e.IsDir() && (strings.HasSuffix(e.Name(), ".png") || strings.HasSuffix(e.Name(), ".jpg")) {
				name := e.Name()
				items = append(items, pages.MediaFileItem{
					Filename: name,
					URL:      "/media/raw/" + name,
					ThumbURL: "/media/thumb/" + name,
					AltText:  altMap[name],
				})
			}
		}
	}
	return items
}

// HandleAdminUploadMedia handles media library file uploads.
func (s *Server) HandleAdminUploadMedia(w http.ResponseWriter, r *http.Request) {
	if s.Media == nil {
		http.Error(w, "Media service unavailable", http.StatusServiceUnavailable)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, media.MaxUploadSize+(1<<20))
	if err := r.ParseMultipartForm(media.MaxUploadSize); err != nil { //nolint:gosec // G120: request body bounded via http.MaxBytesReader above
		http.Error(w, "File too large", http.StatusBadRequest)
		return
	}

	file, header, err := r.FormFile("file")
	if err == nil {
		defer file.Close()
		if _, err := s.Media.SaveUpload(file, header); err != nil {
			slog.Warn("failed to upload media file", "error", err)
			w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Не удалось загрузить файл","tone":"error"}}`)
		} else {
			w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Файл загружен","tone":"success"}}`)
		}
	}

	s.HandleAdminTabMedia(w, r)
}

// HandleAdminSaveMediaMeta saves alt text metadata for a media file.
func (s *Server) HandleAdminSaveMediaMeta(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !parseFormSafe(w, r) {
		return
	}
	filename := strings.TrimSpace(chi.URLParam(r, "filename"))
	if filename == "" || strings.ContainsAny(filename, `/\`) || filename == "." || filename == ".." || strings.Contains(filename, "..") {
		http.Error(w, "invalid filename", http.StatusBadRequest)
		return
	}
	altText := strings.TrimSpace(r.FormValue("alt_text"))
	if _, err := s.Queries.UpsertMediaMeta(ctx, db.UpsertMediaMetaParams{
		Filename: filename,
		AltText:  altText,
	}); err != nil {
		slog.Error("failed to save media meta", "filename", filename, "error", err)
		http.Error(w, "failed to save media metadata", http.StatusInternalServerError)
		return
	}
	w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Alt-текст сохранён","tone":"success"}}`)
	s.HandleAdminTabMedia(w, r)
}

// HandleAdminDeleteMedia deletes an uploaded media file and all cached thumbnails.
func (s *Server) HandleAdminDeleteMedia(w http.ResponseWriter, r *http.Request) {
	if s.Media == nil {
		http.Error(w, "Media service unavailable", http.StatusServiceUnavailable)
		return
	}
	filename := strings.TrimSpace(chi.URLParam(r, "filename"))
	if err := s.Media.DeleteFile(filename); err != nil {
		switch {
		case errors.Is(err, os.ErrInvalid):
			http.Error(w, "invalid filename", http.StatusBadRequest)
		case errors.Is(err, os.ErrNotExist):
			http.NotFound(w, r)
		default:
			slog.Error("failed to delete media file", "filename", filename, "error", err)
			http.Error(w, "failed to delete media file", http.StatusInternalServerError)
		}
		return
	}
	_ = s.Queries.DeleteMediaMeta(r.Context(), filename)
	w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Файл удалён","tone":"success"}}`)
	s.HandleAdminTabMedia(w, r)
}

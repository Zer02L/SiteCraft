package server

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"sitecraft/internal/importer"
	"sitecraft/internal/media"
	"sitecraft/internal/models"
	"sitecraft/ui/pages"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

func (s *Server) renderArticlesTab(w http.ResponseWriter, r *http.Request, showTrash bool) {
	ctx := r.Context()
	articles, _ := s.Repo.GetAllArticles(ctx)
	trashArticles, _ := s.Repo.GetTrashedArticles(ctx)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pages.ClientArticlesTab(articles, trashArticles, showTrash).Render(ctx, w)
}

func (s *Server) HandleAdminTabArticles(w http.ResponseWriter, r *http.Request) {
	showTrash := r.URL.Query().Get("view") == "trash"
	s.renderArticlesTab(w, r, showTrash)
}

// Article CRUD
func (s *Server) HandleAdminNewArticleForm(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pages.ClientArticleForm(models.ArticleItem{}, true).Render(r.Context(), w)
}

func (s *Server) HandleAdminEditArticleForm(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := chi.URLParam(r, "id")
	item, err := s.Repo.GetArticleByID(ctx, id)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pages.ClientArticleForm(item, false).Render(ctx, w)
}

func parseArticleTags(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	seen := make(map[string]struct{})
	var out []string
	for _, part := range strings.Split(raw, ",") {
		tag := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(part), "#"))
		if tag == "" {
			continue
		}
		if _, exists := seen[tag]; exists {
			continue
		}
		seen[tag] = struct{}{}
		out = append(out, tag)
	}
	return out
}

func (s *Server) HandleAdminSaveArticle(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	ct := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.HasPrefix(ct, "multipart/form-data") {
		r.Body = http.MaxBytesReader(w, r.Body, media.MaxUploadSize+(1<<20))
		if err := r.ParseMultipartForm(media.MaxUploadSize); err != nil { //nolint:gosec // G120: request body bounded via http.MaxBytesReader above
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				http.Error(w, "Request body too large", http.StatusRequestEntityTooLarge)
				return
			}
			http.Error(w, "Invalid multipart payload", http.StatusBadRequest)
			return
		}
	} else if !parseFormSafe(w, r) {
		return
	}

	id := strings.TrimSpace(r.FormValue("id"))
	title := strings.TrimSpace(r.FormValue("title"))
	slug := strings.TrimSpace(r.FormValue("slug"))
	excerpt := strings.TrimSpace(r.FormValue("excerpt"))
	content := r.FormValue("content")
	author := strings.TrimSpace(r.FormValue("author_name"))
	date := strings.TrimSpace(r.FormValue("published_at"))
	isPubRaw := strings.TrimSpace(r.FormValue("is_published"))
	isPub := isPubRaw == "on" || isPubRaw == "true" || isPubRaw == "1"

	var coverImage string
	if id != "" {
		if existing, err := s.Repo.GetArticleByID(ctx, id); err == nil {
			coverImage = existing.CoverImage
		}
	}

	removeCover := strings.TrimSpace(r.FormValue("remove_cover"))
	if removeCover == "true" || removeCover == "1" {
		coverImage = ""
	}

	if r.MultipartForm != nil {
		if file, header, err := r.FormFile("cover_image"); err == nil {
			defer file.Close()
			if header != nil && header.Size > 0 && s.Media != nil {
				savedName, err := s.Media.SaveUpload(file, header)
				if err != nil {
					slog.Warn("failed to save article cover image", "error", err)
				} else {
					coverImage = "/media/raw/" + savedName
				}
			}
		}
	} else if coverVal := strings.TrimSpace(r.FormValue("cover_image")); coverVal != "" && models.IsSafeRedirectTarget(coverVal) {
		coverImage = coverVal
	}

	if slug == "" {
		if id != "" {
			slug = "post-" + id
		} else {
			slug = "post-" + uuid.NewString()[:8]
		}
	} else if strings.ContainsAny(slug, `/\ `) || strings.Contains(slug, "..") {
		slug = importer.Slugify(slug)
	}

	seoTitle := strings.TrimSpace(r.FormValue("seo_title"))
	if seoTitle == "" {
		seoTitle = title
	}
	seoDesc := strings.TrimSpace(r.FormValue("seo_description"))
	if seoDesc == "" {
		seoDesc = excerpt
	}

	tags := parseArticleTags(r.FormValue("tags"))

	item := models.ArticleItem{
		ID:             id,
		Title:          title,
		Slug:           slug,
		Excerpt:        excerpt,
		Content:        content,
		CoverImage:     coverImage,
		AuthorName:     author,
		PublishedAt:    date,
		IsPublished:    isPub,
		SEOTitle:       seoTitle,
		SEODescription: seoDesc,
		Tags:           tags,
	}

	if err := s.Repo.SaveArticle(ctx, item); err != nil {
		slog.Error("failed to save article", "error", err)
		w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Не удалось сохранить статью","tone":"error"}}`)
	} else {
		s.publishSiteMutated(ctx, "articles")
		w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Статья сохранена","tone":"success"}}`)
	}
	w.Header().Set("HX-Trigger", "refreshChecklist")
	s.renderArticlesTab(w, r, false)
}

func (s *Server) HandleAdminToggleArticle(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := chi.URLParam(r, "id")
	if err := s.Repo.ToggleArticle(ctx, id); err != nil {
		slog.Error("failed to toggle article", "id", id, "error", err)
		w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Не удалось обновить статус статьи","tone":"error"}}`)
	} else {
		s.publishSiteMutated(ctx, "articles")
		w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Статус статьи обновлён","tone":"success"}}`)
	}
	w.Header().Set("HX-Trigger", "refreshChecklist")
	s.renderArticlesTab(w, r, false)
}

func (s *Server) HandleAdminTrashArticle(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := chi.URLParam(r, "id")
	if err := s.Repo.SoftDeleteArticle(ctx, id); err != nil {
		slog.Error("failed to trash article", "id", id, "error", err)
		w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Не удалось переместить статью в корзину","tone":"error"}}`)
	} else {
		s.publishSiteMutated(ctx, "articles")
		w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Статья перемещена в корзину","tone":"success"}}`)
	}
	w.Header().Set("HX-Trigger", "refreshChecklist")
	s.renderArticlesTab(w, r, false)
}

func (s *Server) HandleAdminRestoreArticle(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := chi.URLParam(r, "id")
	if err := s.Repo.RestoreArticle(ctx, id); err != nil {
		slog.Error("failed to restore article", "id", id, "error", err)
		w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Не удалось восстановить статью","tone":"error"}}`)
	} else {
		s.publishSiteMutated(ctx, "articles")
		w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Статья восстановлена","tone":"success"}}`)
	}
	w.Header().Set("HX-Trigger", "refreshChecklist")
	s.renderArticlesTab(w, r, true)
}

func (s *Server) HandleAdminPermanentDeleteArticle(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := chi.URLParam(r, "id")
	if err := s.Repo.DeleteArticlePermanent(ctx, id); err != nil {
		slog.Error("failed to permanently delete article", "id", id, "error", err)
		w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Не удалось удалить статью","tone":"error"}}`)
	} else {
		s.publishSiteMutated(ctx, "articles")
		w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Статья удалена навсегда","tone":"success"}}`)
	}
	w.Header().Set("HX-Trigger", "refreshChecklist")
	s.renderArticlesTab(w, r, true)
}

func (s *Server) HandleAdminEmptyArticlesTrash(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if err := s.Repo.EmptyArticlesTrash(ctx); err != nil {
		slog.Error("failed to empty articles trash", "error", err)
		w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Не удалось очистить корзину","tone":"error"}}`)
	} else {
		s.publishSiteMutated(ctx, "articles")
		w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Корзина очищена","tone":"success"}}`)
	}
	w.Header().Set("HX-Trigger", "refreshChecklist")
	s.renderArticlesTab(w, r, true)
}

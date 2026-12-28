package server

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"regexp"
	"strings"

	"sitecraft/internal/data"
	"sitecraft/internal/models"
	"sitecraft/internal/typography"
	"sitecraft/ui/pages"
	"sitecraft/ui/pages/admin_blocks"

	"github.com/go-chi/chi/v5"
)

var validPageSlugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,79}$`)

func sanitizePayloadValue(v interface{}) interface{} {
	switch val := v.(type) {
	case string:
		if strings.ContainsAny(val, "<>") {
			return data.SanitizeArticleHTML(val)
		}
		return val
	case []interface{}:
		out := make([]interface{}, len(val))
		for i, item := range val {
			out[i] = sanitizePayloadValue(item)
		}
		return out
	case map[string]interface{}:
		out := make(map[string]interface{}, len(val))
		for k, item := range val {
			out[k] = sanitizePayloadValue(item)
		}
		return out
	default:
		return val
	}
}

func (s *Server) renderAdminBlocksTabForPage(w http.ResponseWriter, r *http.Request, pageID string) {
	ctx := r.Context()
	if pageID == "home" {
		pageID = ""
	}
	blocks, _ := s.Repo.GetAllPageBlocksByPageID(ctx, pageID)
	settings, _ := s.Repo.GetSiteSettings(ctx)
	pagesList, _ := s.Repo.ListPages(ctx)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pages.AdminBlocksTabWithPages(blocks, settings, pagesList, pageID).Render(ctx, w)
}

func (s *Server) mediaURLsForEditor() []string {
	return s.listMediaURLs()
}

func (s *Server) HandleAdminTabBlocks(w http.ResponseWriter, r *http.Request) {
	pageID := strings.TrimSpace(r.URL.Query().Get("page_id"))
	s.renderAdminBlocksTabForPage(w, r, pageID)
}

func (s *Server) HandleAdminBlockEditor(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := chi.URLParam(r, "id")
	block, err := s.Repo.GetPageBlockByID(ctx, id)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	revs, _ := s.Repo.ListBlockRevisions(ctx, id)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = admin_blocks.BlockEditorForm(block, revs, s.mediaURLsForEditor(), "").Render(ctx, w)
}

func (s *Server) HandleAdminBlockRevisions(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := chi.URLParam(r, "id")
	revs, err := s.Repo.ListBlockRevisions(ctx, id)
	if err != nil {
		http.Error(w, "failed to list revisions", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(revs)
}

func (s *Server) HandleAdminRevertBlock(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := chi.URLParam(r, "id")
	revID := chi.URLParam(r, "revID")
	updated, err := s.Repo.RevertBlockToRevision(ctx, id, revID)
	if err != nil {
		slog.Error("failed to revert block revision", "block_id", id, "rev_id", revID, "error", err)
		http.Error(w, "revision not found", http.StatusNotFound)
		return
	}
	s.publishSiteMutated(ctx, "blocks")
	w.Header().Set("HX-Trigger", "refreshChecklist")
	w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Версия блока восстановлена","tone":"success"}}`)
	if r.Header.Get("HX-Request") == "true" {
		s.renderAdminBlocksTabForPage(w, r, updated.PageID)
		return
	}
	http.Redirect(w, r, "/admin?tab=blocks", http.StatusSeeOther)
}

func (s *Server) HandleAdminCreateBlock(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !parseFormSafe(w, r) {
		return
	}
	blockType := r.FormValue("type")
	pageID := strings.TrimSpace(r.FormValue("page_id"))
	if pageID == "home" {
		pageID = ""
	}
	title := typography.Format(r.FormValue("title"))
	content := typography.Format(r.FormValue("content"))

	blocks, _ := s.Repo.GetAllPageBlocksByPageID(ctx, pageID)
	order := len(blocks) + 1

	_, err := s.Repo.CreatePageBlock(ctx, models.PageBlock{
		PageID:  pageID,
		Type:    blockType,
		Title:   title,
		Content: content,
		Order:   order,
		Active:  true,
		Payload: map[string]interface{}{},
	})
	if err != nil {
		slog.Error("failed to create page block", "error", err)
		w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Не удалось создать блок","tone":"error"}}`)
	} else {
		s.publishSiteMutated(ctx, "blocks")
		w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Блок добавлен","tone":"success"}}`)
	}

	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Trigger", "refreshChecklist")
		s.renderAdminBlocksTabForPage(w, r, pageID)
		return
	}
	http.Redirect(w, r, "/admin?tab=blocks", http.StatusSeeOther)
}

func (s *Server) HandleAdminUpdateBlock(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !parseFormSafe(w, r) {
		return
	}
	id := chi.URLParam(r, "id")
	if id == "" {
		id = r.FormValue("id")
	}
	title := r.FormValue("title")
	content := r.FormValue("content")
	blockType := r.FormValue("type")
	variant := r.FormValue("variant")
	rawPayload := strings.TrimSpace(r.FormValue("payload_json"))
	slog.Info("HandleAdminUpdateBlock called", "id", id, "title", title, "type", blockType, "variant", variant)

	var targetPageID string
	updatedOK := false
	if id != "" {
		block, err := s.Repo.GetPageBlockByID(ctx, id)
		if err == nil {
			targetPageID = block.PageID
			if title != "" {
				block.Title = typography.Format(title)
			}
			block.Content = typography.Format(content)
			if blockType != "" {
				block.Type = blockType
			}
			if rawPayload != "" {
				var parsed map[string]interface{}
				if err := json.Unmarshal([]byte(rawPayload), &parsed); err != nil || parsed == nil {
					w.Header().Set("Content-Type", "text/html; charset=utf-8")
					w.WriteHeader(http.StatusUnprocessableEntity)
					revs, _ := s.Repo.ListBlockRevisions(ctx, id)
					_ = admin_blocks.BlockEditorForm(block, revs, s.mediaURLsForEditor(), "Некорректный JSON в payload — ожидается валидный JSON-объект.").Render(ctx, w)
					return
				}
				if sanitized, ok := sanitizePayloadValue(parsed).(map[string]interface{}); ok {
					block.Payload = sanitized
				}
			}
			if variant != "" {
				if block.Payload == nil {
					block.Payload = make(map[string]interface{})
				}
				block.Payload["variant"] = variant
			}
			if err := s.Repo.UpdatePageBlock(ctx, block); err != nil {
				slog.Error("failed to update page block", "id", id, "error", err)
			} else {
				updatedOK = true
				s.publishSiteMutated(ctx, "blocks")
			}
		} else {
			slog.Error("page block not found for update", "id", id, "error", err)
		}
	}

	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Trigger", "refreshChecklist")
		if updatedOK {
			w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Блок сохранён","tone":"success"}}`)
		} else {
			w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Не удалось сохранить блок","tone":"error"}}`)
		}
		s.renderAdminBlocksTabForPage(w, r, targetPageID)
		return
	}
	http.Redirect(w, r, "/admin?tab=blocks", http.StatusSeeOther)
}

func (s *Server) lookupBlockPageID(ctx context.Context, id string) string {
	if blk, err := s.Repo.GetPageBlockByID(ctx, id); err == nil {
		return blk.PageID
	}
	return ""
}

func (s *Server) HandleAdminToggleBlock(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := chi.URLParam(r, "id")
	pageID := s.lookupBlockPageID(ctx, id)
	if err := s.Repo.TogglePageBlock(ctx, id); err != nil {
		slog.Error("failed to toggle page block", "id", id, "error", err)
		w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Не удалось обновить видимость блока","tone":"error"}}`)
	} else {
		s.publishSiteMutated(ctx, "blocks")
		w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Видимость блока обновлена","tone":"success"}}`)
	}
	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Trigger", "refreshChecklist")
		s.renderAdminBlocksTabForPage(w, r, pageID)
		return
	}
	http.Redirect(w, r, "/admin?tab=blocks", http.StatusSeeOther)
}

func (s *Server) HandleAdminMoveBlockUp(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := chi.URLParam(r, "id")
	pageID := s.lookupBlockPageID(ctx, id)
	blocks, _ := s.Repo.GetAllPageBlocksByPageID(ctx, pageID)
	for i, b := range blocks {
		if b.ID == id && i > 0 {
			prev := blocks[i-1]
			if err := s.Repo.SwapPageBlockOrder(ctx, b.ID, int64(b.Order), prev.ID, int64(prev.Order)); err != nil {
				slog.Error("failed to move block up", "id", id, "error", err)
				w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Не удалось изменить порядок блоков","tone":"error"}}`)
			} else {
				s.publishSiteMutated(ctx, "blocks")
				w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Порядок блоков обновлён","tone":"success"}}`)
			}
			break
		}
	}
	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Trigger", "refreshChecklist")
		s.renderAdminBlocksTabForPage(w, r, pageID)
		return
	}
	http.Redirect(w, r, "/admin?tab=blocks", http.StatusSeeOther)
}

func (s *Server) HandleAdminMoveBlockDown(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := chi.URLParam(r, "id")
	pageID := s.lookupBlockPageID(ctx, id)
	blocks, _ := s.Repo.GetAllPageBlocksByPageID(ctx, pageID)
	for i, b := range blocks {
		if b.ID == id && i < len(blocks)-1 {
			next := blocks[i+1]
			if err := s.Repo.SwapPageBlockOrder(ctx, b.ID, int64(b.Order), next.ID, int64(next.Order)); err != nil {
				slog.Error("failed to move block down", "id", id, "error", err)
				w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Не удалось изменить порядок блоков","tone":"error"}}`)
			} else {
				s.publishSiteMutated(ctx, "blocks")
				w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Порядок блоков обновлён","tone":"success"}}`)
			}
			break
		}
	}
	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Trigger", "refreshChecklist")
		s.renderAdminBlocksTabForPage(w, r, pageID)
		return
	}
	http.Redirect(w, r, "/admin?tab=blocks", http.StatusSeeOther)
}

func (s *Server) HandleAdminReorderBlocks(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var rawIDs []string

	ct := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
	if strings.HasPrefix(ct, "application/json") {
		var payload struct {
			IDs []string `json:"ids"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			http.Error(w, "invalid json payload", http.StatusBadRequest)
			return
		}
		rawIDs = payload.IDs
	} else {
		if !parseFormOrMultipart(w, r, 1<<20) {
			return
		}
		rawIDs = r.Form["ids"]
		if len(rawIDs) == 0 {
			if order := strings.TrimSpace(r.FormValue("order")); order != "" {
				rawIDs = strings.Split(order, ",")
			}
		}
	}

	ids := make([]string, 0, len(rawIDs))
	for _, id := range rawIDs {
		if trimmed := strings.TrimSpace(id); trimmed != "" {
			ids = append(ids, trimmed)
		}
	}
	if len(ids) == 0 {
		http.Error(w, "empty block order", http.StatusBadRequest)
		return
	}

	pageID := s.lookupBlockPageID(ctx, ids[0])
	if err := s.Repo.ReorderPageBlocks(ctx, ids); err != nil {
		slog.Error("failed to reorder page blocks", "error", err)
		http.Error(w, "failed to reorder blocks", http.StatusInternalServerError)
		return
	}

	s.publishSiteMutated(ctx, "blocks")
	w.Header().Set("HX-Trigger", "refreshChecklist")

	if r.Header.Get("HX-Request") == "true" || strings.Contains(r.Header.Get("Accept"), "text/html") {
		blocks, err := s.Repo.GetAllPageBlocksByPageID(ctx, pageID)
		if err != nil {
			slog.Error("failed to load page blocks after reorder", "error", err)
			http.Error(w, "failed to load blocks", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = admin_blocks.BlocksList(blocks).Render(ctx, w)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"status":"ok"}`))
}

func (s *Server) HandleAdminDeleteBlock(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := chi.URLParam(r, "id")
	pageID := s.lookupBlockPageID(ctx, id)
	if err := s.Repo.DeletePageBlock(ctx, id); err != nil {
		slog.Error("failed to delete page block", "id", id, "error", err)
		w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Не удалось удалить блок","tone":"error"}}`)
	} else {
		s.publishSiteMutated(ctx, "blocks")
		w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Блок удалён","tone":"success"}}`)
	}
	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Trigger", "refreshChecklist")
		s.renderAdminBlocksTabForPage(w, r, pageID)
		return
	}
	http.Redirect(w, r, "/admin?tab=blocks", http.StatusSeeOther)
}

func (s *Server) HandleAdminCreatePage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !parseFormSafe(w, r) {
		return
	}
	title := strings.TrimSpace(r.FormValue("title"))
	slug := strings.Trim(strings.ToLower(strings.TrimSpace(r.FormValue("slug"))), "/")
	seoTitle := strings.TrimSpace(r.FormValue("seo_title"))
	seoDesc := strings.TrimSpace(r.FormValue("seo_description"))
	isPub := parseBoolFormField(r, "is_published", false)

	if title == "" || !validPageSlugPattern.MatchString(slug) || models.IsReservedPageSlug(slug) {
		http.Error(w, "Некорректный или зарезервированный slug страницы", http.StatusUnprocessableEntity)
		return
	}
	var pubInt int64
	if isPub {
		pubInt = 1
	}
	created, err := s.Repo.CreatePage(ctx, slug, typography.Format(title), seoTitle, seoDesc, pubInt)
	if err != nil {
		slog.Error("failed to create custom page", "slug", slug, "error", err)
		http.Error(w, "Страница с таким slug уже существует или ошибка БД", http.StatusUnprocessableEntity)
		return
	}
	s.publishSiteMutated(ctx, "pages")
	w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Страница создана","tone":"success"}}`)
	if r.Header.Get("HX-Request") == "true" {
		s.renderAdminBlocksTabForPage(w, r, created.ID)
		return
	}
	http.Redirect(w, r, "/admin?tab=blocks", http.StatusSeeOther)
}

func (s *Server) HandleAdminUpdatePage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !parseFormSafe(w, r) {
		return
	}
	id := chi.URLParam(r, "id")
	existing, err := s.Repo.GetPageByID(ctx, id)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if v := strings.TrimSpace(r.FormValue("title")); v != "" {
		existing.Title = typography.Format(v)
	}
	if r.Form.Has("slug") {
		slug := strings.Trim(strings.ToLower(strings.TrimSpace(r.FormValue("slug"))), "/")
		if !validPageSlugPattern.MatchString(slug) || models.IsReservedPageSlug(slug) {
			http.Error(w, "Некорректный или зарезервированный slug страницы", http.StatusUnprocessableEntity)
			return
		}
		existing.Slug = slug
	}
	setStringIfPresent(r, "seo_title", &existing.SEOTitle)
	setStringIfPresent(r, "seo_description", &existing.SEODescription)
	existing.IsPublished = parseBoolFormField(r, "is_published", existing.IsPublished)

	if _, err := s.Repo.UpdatePage(ctx, existing); err != nil {
		slog.Error("failed to update custom page", "id", id, "error", err)
		http.Error(w, "failed to update page", http.StatusInternalServerError)
		return
	}
	s.publishSiteMutated(ctx, "pages")
	w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Страница обновлена","tone":"success"}}`)
	if r.Header.Get("HX-Request") == "true" {
		s.renderAdminBlocksTabForPage(w, r, existing.ID)
		return
	}
	http.Redirect(w, r, "/admin?tab=blocks", http.StatusSeeOther)
}

func (s *Server) HandleAdminDeletePage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := chi.URLParam(r, "id")
	if err := s.Repo.DeletePage(ctx, id); err != nil {
		slog.Error("failed to delete custom page", "id", id, "error", err)
		http.Error(w, "failed to delete page", http.StatusInternalServerError)
		return
	}
	s.publishSiteMutated(ctx, "pages")
	w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Страница удалена","tone":"success"}}`)
	if r.Header.Get("HX-Request") == "true" {
		s.renderAdminBlocksTabForPage(w, r, "")
		return
	}
	http.Redirect(w, r, "/admin?tab=blocks", http.StatusSeeOther)
}

package server

import (
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"sitecraft/internal/models"
	"sitecraft/ui/pages"

	"github.com/go-chi/chi/v5"
)

func normalizeServicesFilter(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "active", "hidden", "trash", "all":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return "all"
	}
}

func (s *Server) renderServicesTab(w http.ResponseWriter, r *http.Request, filter string) {
	ctx := r.Context()
	services, _ := s.Repo.GetAllServices(ctx)
	trashServices, _ := s.Repo.GetTrashedServices(ctx)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pages.ClientServicesTab(services, trashServices, normalizeServicesFilter(filter)).Render(ctx, w)
}

func (s *Server) HandleAdminTabServices(w http.ResponseWriter, r *http.Request) {
	s.renderServicesTab(w, r, r.URL.Query().Get("filter"))
}

// Service CRUD
func (s *Server) HandleAdminNewServiceForm(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pages.ClientServiceForm(models.ServiceItem{Active: true, StockCount: -1}, true).Render(r.Context(), w)
}

func (s *Server) HandleAdminEditServiceForm(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := chi.URLParam(r, "id")
	item, err := s.Repo.GetServiceByID(ctx, id)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pages.ClientServiceForm(item, false).Render(ctx, w)
}

func (s *Server) HandleAdminSaveService(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !parseFormSafe(w, r) {
		return
	}
	id := strings.TrimSpace(r.FormValue("id"))
	title := strings.TrimSpace(r.FormValue("title"))
	desc := strings.TrimSpace(r.FormValue("description"))
	price := strings.TrimSpace(r.FormValue("price"))
	order, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("order")))

	activeRaw := strings.TrimSpace(r.FormValue("active"))
	active := activeRaw == "on" || activeRaw == "true" || activeRaw == "1"

	stockCount := -1
	if rawStock := strings.TrimSpace(r.FormValue("stock_count")); rawStock != "" {
		if parsed, err := strconv.Atoi(rawStock); err == nil {
			stockCount = parsed
		}
	}

	preorderRaw := strings.TrimSpace(r.FormValue("is_preorder"))
	isPreorder := preorderRaw == "on" || preorderRaw == "true" || preorderRaw == "1"

	item := models.ServiceItem{
		ID:          id,
		Title:       title,
		Description: desc,
		Price:       price,
		Order:       order,
		Active:      active,
		StockCount:  stockCount,
		IsPreorder:  isPreorder,
	}

	if err := s.Repo.SaveService(ctx, item); err != nil {
		slog.Error("failed to save service", "error", err)
		w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Не удалось сохранить услугу","tone":"error"}}`)
	} else {
		s.publishSiteMutated(ctx, "services")
		w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Услуга сохранена","tone":"success"}}`)
	}
	w.Header().Set("HX-Trigger", "refreshChecklist")
	s.renderServicesTab(w, r, r.URL.Query().Get("filter"))
}

func (s *Server) HandleAdminToggleService(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := chi.URLParam(r, "id")
	if err := s.Repo.ToggleService(ctx, id); err != nil {
		slog.Error("failed to toggle service", "id", id, "error", err)
		w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Не удалось обновить статус услуги","tone":"error"}}`)
	} else {
		s.publishSiteMutated(ctx, "services")
		w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Статус услуги обновлён","tone":"success"}}`)
	}
	w.Header().Set("HX-Trigger", "refreshChecklist")
	s.renderServicesTab(w, r, r.URL.Query().Get("filter"))
}

func (s *Server) HandleAdminTrashService(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := chi.URLParam(r, "id")
	if err := s.Repo.SoftDeleteService(ctx, id); err != nil {
		slog.Error("failed to trash service", "id", id, "error", err)
		w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Не удалось переместить услугу в корзину","tone":"error"}}`)
	} else {
		s.publishSiteMutated(ctx, "services")
		w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Услуга перемещена в корзину","tone":"success"}}`)
	}
	w.Header().Set("HX-Trigger", "refreshChecklist")
	s.renderServicesTab(w, r, r.URL.Query().Get("filter"))
}

func (s *Server) HandleAdminRestoreService(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := chi.URLParam(r, "id")
	if err := s.Repo.RestoreService(ctx, id); err != nil {
		slog.Error("failed to restore service", "id", id, "error", err)
		w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Не удалось восстановить услугу","tone":"error"}}`)
	} else {
		s.publishSiteMutated(ctx, "services")
		w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Услуга восстановлена","tone":"success"}}`)
	}
	w.Header().Set("HX-Trigger", "refreshChecklist")
	s.renderServicesTab(w, r, "trash")
}

func (s *Server) HandleAdminPermanentDeleteService(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := chi.URLParam(r, "id")
	if err := s.Repo.DeleteServicePermanent(ctx, id); err != nil {
		slog.Error("failed to permanently delete service", "id", id, "error", err)
		w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Не удалось удалить услугу","tone":"error"}}`)
	} else {
		s.publishSiteMutated(ctx, "services")
		w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Услуга удалена навсегда","tone":"success"}}`)
	}
	w.Header().Set("HX-Trigger", "refreshChecklist")
	s.renderServicesTab(w, r, "trash")
}

func (s *Server) HandleAdminEmptyServicesTrash(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if err := s.Repo.EmptyServicesTrash(ctx); err != nil {
		slog.Error("failed to empty services trash", "error", err)
		w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Не удалось очистить корзину","tone":"error"}}`)
	} else {
		s.publishSiteMutated(ctx, "services")
		w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Корзина очищена","tone":"success"}}`)
	}
	w.Header().Set("HX-Trigger", "refreshChecklist")
	s.renderServicesTab(w, r, "trash")
}

func (s *Server) HandleAdminReorderService(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := chi.URLParam(r, "id")
	dir := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("dir")))

	services, err := s.Repo.GetAllServices(ctx)
	if err == nil {
		for i, svc := range services {
			if svc.ID != id {
				continue
			}
			swapIdx := -1
			if dir == "up" && i > 0 {
				swapIdx = i - 1
			} else if dir == "down" && i < len(services)-1 {
				swapIdx = i + 1
			}
			if swapIdx >= 0 {
				other := services[swapIdx]
				orderCur := int64(svc.Order)
				orderOther := int64(other.Order)
				if orderCur == orderOther {
					orderCur = int64(i + 1)
					orderOther = int64(swapIdx + 1)
				}
				if err := s.Repo.SwapServiceOrder(ctx, svc.ID, orderCur, other.ID, orderOther); err != nil {
					slog.Error("failed to reorder service", "id", id, "dir", dir, "error", err)
					w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Не удалось изменить порядок услуг","tone":"error"}}`)
				} else {
					s.publishSiteMutated(ctx, "services")
					w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Порядок услуг обновлён","tone":"success"}}`)
				}
			}
			break
		}
	}
	w.Header().Set("HX-Trigger", "refreshChecklist")
	s.renderServicesTab(w, r, r.URL.Query().Get("filter"))
}

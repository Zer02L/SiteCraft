package server

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"sitecraft/internal/db"
	"sitecraft/internal/models"
	"sitecraft/internal/typography"
	"sitecraft/ui/pages"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

func splitLinesJSON(raw string) string {
	var items []string
	for _, line := range strings.Split(raw, "\n") {
		if t := strings.TrimSpace(line); t != "" {
			items = append(items, t)
		}
	}
	if len(items) == 0 {
		return "[]"
	}
	b, _ := json.Marshal(items)
	return string(b)
}

// --- Vacancies (Careers module) ---

func (s *Server) HandleAdminTabCareers(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Queries.ListVacancies(r.Context())
	if err != nil {
		slog.Error("failed to list vacancies", "error", err)
	}
	items := make([]models.VacancyItem, len(rows))
	for i, row := range rows {
		items[i] = models.VacancyItem{
			ID:         row.ID,
			Title:      row.Title,
			Department: row.Department,
			Salary:     row.Salary,
			Experience: row.Experience,
			Schedule:   row.Schedule,
			Active:     row.Active == 1,
			Order:      int(row.OrderIndex),
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pages.ClientCareersAdminTab(items).Render(r.Context(), w)
}

func (s *Server) HandleAdminSaveVacancy(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !parseFormSafe(w, r) {
		return
	}
	id := strings.TrimSpace(r.FormValue("id"))
	title := typography.Format(strings.TrimSpace(r.FormValue("title")))
	if title == "" {
		http.Error(w, "Укажите название вакансии", http.StatusUnprocessableEntity)
		return
	}
	orderIdx, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("order_index")), 10, 64)
	active := int64(0)
	if parseBoolFormField(r, "active", true) {
		active = 1
	}
	resp := splitLinesJSON(r.FormValue("responsibilities"))
	req := splitLinesJSON(r.FormValue("requirements"))
	ben := splitLinesJSON(r.FormValue("benefits"))

	if id != "" {
		_, err := s.Queries.UpdateVacancy(ctx, db.UpdateVacancyParams{
			ID:               id,
			Title:            title,
			Department:       strings.TrimSpace(r.FormValue("department")),
			Salary:           strings.TrimSpace(r.FormValue("salary")),
			Experience:       strings.TrimSpace(r.FormValue("experience")),
			Schedule:         strings.TrimSpace(r.FormValue("schedule")),
			Responsibilities: resp,
			Requirements:     req,
			Benefits:         ben,
			Active:           active,
			OrderIndex:       orderIdx,
		})
		if err != nil {
			slog.Error("failed to update vacancy", "id", id, "error", err)
			http.Error(w, "failed to update vacancy", http.StatusInternalServerError)
			return
		}
	} else {
		_, err := s.Queries.CreateVacancy(ctx, db.CreateVacancyParams{
			ID:               uuid.New().String(),
			Title:            title,
			Department:       strings.TrimSpace(r.FormValue("department")),
			Salary:           strings.TrimSpace(r.FormValue("salary")),
			Experience:       strings.TrimSpace(r.FormValue("experience")),
			Schedule:         strings.TrimSpace(r.FormValue("schedule")),
			Responsibilities: resp,
			Requirements:     req,
			Benefits:         ben,
			Active:           active,
			OrderIndex:       orderIdx,
		})
		if err != nil {
			slog.Error("failed to create vacancy", "error", err)
			http.Error(w, "failed to create vacancy", http.StatusInternalServerError)
			return
		}
	}
	s.publishSiteMutated(ctx, "vacancies")
	w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Вакансия сохранена","tone":"success"}}`)
	s.HandleAdminTabCareers(w, r)
}

func (s *Server) HandleAdminToggleVacancy(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.Queries.ToggleVacancyActive(r.Context(), id); err != nil {
		slog.Error("failed to toggle vacancy", "id", id, "error", err)
		w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Не удалось обновить статус вакансии","tone":"error"}}`)
	} else {
		w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Статус вакансии обновлён","tone":"success"}}`)
	}
	s.publishSiteMutated(r.Context(), "vacancies")
	s.HandleAdminTabCareers(w, r)
}

func (s *Server) HandleAdminDeleteVacancy(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.Queries.DeleteVacancy(r.Context(), id); err != nil {
		slog.Error("failed to delete vacancy", "id", id, "error", err)
	}
	s.publishSiteMutated(r.Context(), "vacancies")
	w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Вакансия удалена","tone":"success"}}`)
	s.HandleAdminTabCareers(w, r)
}

// --- Resources (Specialists / Posts subtab inside Leads) ---

func (s *Server) HandleAdminListResources(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Queries.ListResources(r.Context())
	if err != nil {
		slog.Error("failed to list resources", "error", err)
	}
	items := make([]models.ResourceItem, len(rows))
	for i, row := range rows {
		items[i] = models.ResourceItem{
			ID:     row.ID,
			Name:   row.Name,
			Role:   row.Role,
			Avatar: row.Avatar,
			Active: row.Active == 1,
			Order:  int(row.OrderIndex),
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pages.AdminResourcesPanel(items).Render(r.Context(), w)
}

func (s *Server) HandleAdminSaveResource(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !parseFormSafe(w, r) {
		return
	}
	id := strings.TrimSpace(r.FormValue("id"))
	name := strings.TrimSpace(r.FormValue("name"))
	role := strings.TrimSpace(r.FormValue("role"))
	if name == "" || role == "" {
		http.Error(w, "Укажите имя и специализацию", http.StatusUnprocessableEntity)
		return
	}
	orderIdx, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("order_index")), 10, 64)
	active := int64(0)
	if parseBoolFormField(r, "active", true) {
		active = 1
	}

	if id != "" {
		if _, err := s.Queries.UpdateResource(ctx, db.UpdateResourceParams{
			ID:         id,
			Name:       name,
			Role:       role,
			Avatar:     strings.TrimSpace(r.FormValue("avatar")),
			Active:     active,
			OrderIndex: orderIdx,
			ServiceIds: strings.TrimSpace(r.FormValue("service_ids")),
		}); err != nil {
			slog.Error("failed to update resource", "id", id, "error", err)
			http.Error(w, "failed to update resource", http.StatusInternalServerError)
			return
		}
	} else {
		if _, err := s.Queries.CreateResource(ctx, db.CreateResourceParams{
			ID:         uuid.New().String(),
			Name:       name,
			Role:       role,
			Avatar:     strings.TrimSpace(r.FormValue("avatar")),
			Active:     active,
			OrderIndex: orderIdx,
			ServiceIds: strings.TrimSpace(r.FormValue("service_ids")),
		}); err != nil {
			slog.Error("failed to create resource", "error", err)
			http.Error(w, "failed to create resource", http.StatusInternalServerError)
			return
		}
	}
	w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Специалист сохранён","tone":"success"}}`)
	s.HandleAdminListResources(w, r)
}

func (s *Server) HandleAdminToggleResource(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.Queries.ToggleResourceActive(r.Context(), id); err != nil {
		slog.Error("failed to toggle resource", "id", id, "error", err)
		w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Не удалось обновить статус специалиста","tone":"error"}}`)
	} else {
		w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Статус специалиста обновлён","tone":"success"}}`)
	}
	s.HandleAdminListResources(w, r)
}

func (s *Server) HandleAdminDeleteResource(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.Queries.DeleteResource(r.Context(), id); err != nil {
		slog.Error("failed to delete resource", "id", id, "error", err)
	}
	w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Специалист удалён","tone":"success"}}`)
	s.HandleAdminListResources(w, r)
}

// --- Branches (subtab inside Contacts) ---

func (s *Server) HandleAdminListBranches(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Queries.ListBranches(r.Context())
	if err != nil {
		slog.Error("failed to list branches", "error", err)
	}
	items := make([]models.BranchItem, len(rows))
	for i, row := range rows {
		items[i] = models.BranchItem{
			ID:        row.ID,
			Name:      row.Name,
			City:      row.City,
			Address:   row.Address,
			Phone:     row.Phone,
			WorkHours: row.WorkHours,
			Lat:       row.Lat,
			Lng:       row.Lng,
			Metro:     row.Metro,
			IsMain:    row.IsMain == 1,
			Active:    row.Active == 1,
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pages.AdminBranchesPanel(items).Render(r.Context(), w)
}

func (s *Server) HandleAdminSaveBranch(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !parseFormSafe(w, r) {
		return
	}
	id := strings.TrimSpace(r.FormValue("id"))
	name := strings.TrimSpace(r.FormValue("name"))
	city := strings.TrimSpace(r.FormValue("city"))
	address := strings.TrimSpace(r.FormValue("address"))
	phone := strings.TrimSpace(r.FormValue("phone"))
	if name == "" || city == "" || address == "" {
		http.Error(w, "Укажите название, город и адрес филиала", http.StatusUnprocessableEntity)
		return
	}
	lat, _ := strconv.ParseFloat(strings.TrimSpace(r.FormValue("lat")), 64)
	lng, _ := strconv.ParseFloat(strings.TrimSpace(r.FormValue("lng")), 64)
	orderIdx, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("order_index")), 10, 64)
	isMain := int64(0)
	if parseBoolFormField(r, "is_main", false) {
		isMain = 1
	}
	active := int64(0)
	if parseBoolFormField(r, "active", true) {
		active = 1
	}

	if id != "" {
		if _, err := s.Queries.UpdateBranch(ctx, db.UpdateBranchParams{
			ID:         id,
			Name:       name,
			City:       city,
			Address:    address,
			Phone:      phone,
			WorkHours:  strings.TrimSpace(r.FormValue("work_hours")),
			Lat:        lat,
			Lng:        lng,
			Metro:      strings.TrimSpace(r.FormValue("metro")),
			Services:   strings.TrimSpace(r.FormValue("services")),
			IsMain:     isMain,
			Active:     active,
			OrderIndex: orderIdx,
		}); err != nil {
			slog.Error("failed to update branch", "id", id, "error", err)
			http.Error(w, "failed to update branch", http.StatusInternalServerError)
			return
		}
	} else {
		if _, err := s.Queries.CreateBranch(ctx, db.CreateBranchParams{
			ID:         uuid.New().String(),
			Name:       name,
			City:       city,
			Address:    address,
			Phone:      phone,
			WorkHours:  strings.TrimSpace(r.FormValue("work_hours")),
			Lat:        lat,
			Lng:        lng,
			Metro:      strings.TrimSpace(r.FormValue("metro")),
			Services:   strings.TrimSpace(r.FormValue("services")),
			IsMain:     isMain,
			Active:     active,
			OrderIndex: orderIdx,
		}); err != nil {
			slog.Error("failed to create branch", "error", err)
			http.Error(w, "failed to create branch", http.StatusInternalServerError)
			return
		}
	}
	w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Филиал сохранён","tone":"success"}}`)
	s.HandleAdminListBranches(w, r)
}

func (s *Server) HandleAdminToggleBranch(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.Queries.ToggleBranchActive(r.Context(), id); err != nil {
		slog.Error("failed to toggle branch", "id", id, "error", err)
		w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Не удалось обновить статус филиала","tone":"error"}}`)
	} else {
		w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Статус филиала обновлён","tone":"success"}}`)
	}
	s.HandleAdminListBranches(w, r)
}

func (s *Server) HandleAdminDeleteBranch(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.Queries.DeleteBranch(r.Context(), id); err != nil {
		slog.Error("failed to delete branch", "id", id, "error", err)
	}
	w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Филиал удалён","tone":"success"}}`)
	s.HandleAdminListBranches(w, r)
}

package server

import (
	"encoding/csv"
	"log/slog"
	"net/http"
	"strings"

	"sitecraft/ui/pages"

	"github.com/go-chi/chi/v5"
)

func (s *Server) HandleAdminTabLeads(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	leads, _ := s.Repo.GetLeads(ctx)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pages.ClientLeadsTab(leads).Render(ctx, w)
}

func (s *Server) HandleAdminUpdateLeadStatus(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := chi.URLParam(r, "id")
	if !parseFormSafe(w, r) {
		return
	}
	status := r.FormValue("status")

	if err := s.Repo.UpdateLeadStatus(ctx, id, status); err != nil {
		slog.Error("failed to update lead status", "id", id, "error", err)
	}
	// Refresh only the tab content. Replacing the root x-data element would make
	// Alpine evaluate the rows' x-show before their parent scope is available.
	leads, _ := s.Repo.GetLeads(ctx)
	w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Статус заявки обновлён","tone":"success"}}`)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pages.LeadsTabContent(leads).Render(ctx, w)
}

func sanitizeCSVCell(val string) string {
	if val == "" {
		return val
	}
	switch val[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + val
	}
	trimmed := strings.TrimLeft(val, " \t\r\n")
	if trimmed != "" {
		switch trimmed[0] {
		case '=', '+', '-', '@':
			return "'" + val
		}
	}
	return val
}

func (s *Server) HandleAdminExportLeadsCSV(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	leads, _ := s.Repo.GetLeads(ctx)

	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="leads.csv"`)
	w.Header().Set("X-Content-Type-Options", "nosniff")

	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"ID", "Name", "Phone", "Email", "Source", "BookingDate", "BookingTime", "Status", "Created"})
	for _, l := range leads {
		_ = cw.Write([]string{
			sanitizeCSVCell(l.ID),
			sanitizeCSVCell(l.Name),
			sanitizeCSVCell(l.Phone),
			sanitizeCSVCell(l.Email),
			sanitizeCSVCell(l.Source),
			sanitizeCSVCell(l.BookingDate),
			sanitizeCSVCell(l.BookingTime),
			sanitizeCSVCell(l.Status),
			sanitizeCSVCell(l.Created),
		})
	}
	cw.Flush()
}

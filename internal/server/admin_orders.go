package server

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"sitecraft/internal/db"
	"sitecraft/internal/events"
	"sitecraft/internal/models"
	"sitecraft/ui/pages"

	"github.com/go-chi/chi/v5"
)

var orderStageLabels = map[string]string{
	"received":      "Заказ принят",
	"diagnostics":   "Диагностика / проверка",
	"in_progress":   "В работе",
	"waiting_parts": "Ожидание комплектующих",
	"ready":         "Готов к выдаче",
	"completed":     "Завершён",
}

func (s *Server) HandleAdminTabOrders(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	stageFilter := strings.TrimSpace(r.URL.Query().Get("stage"))
	paidFilter := strings.TrimSpace(r.URL.Query().Get("paid"))

	rows, err := s.Queries.ListOrders(ctx)
	if err != nil {
		slog.Error("failed to list orders", "error", err)
	}

	orders := make([]models.ServiceOrder, 0, len(rows))
	for _, row := range rows {
		if stageFilter != "" && stageFilter != "all" && row.CurrentStage != stageFilter {
			continue
		}
		if paidFilter == "paid" && row.IsPaid != 1 {
			continue
		}
		if paidFilter == "unpaid" && row.IsPaid == 1 {
			continue
		}
		var history []models.OrderStageHistory
		if row.StagesHistory != "" {
			_ = json.Unmarshal([]byte(row.StagesHistory), &history)
		}
		orders = append(orders, models.ServiceOrder{
			ID:            row.ID,
			OrderCode:     row.OrderCode,
			ClientName:    row.ClientName,
			ClientPhone:   row.ClientPhone,
			ItemTitle:     row.ItemTitle,
			CurrentStage:  row.CurrentStage,
			TotalAmount:   row.TotalAmount,
			IsPaid:        row.IsPaid == 1,
			StagesHistory: history,
			Notes:         row.Notes,
			CreatedAt:     row.CreatedAt,
			UpdatedAt:     row.UpdatedAt,
		})
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pages.ClientOrdersTab(orders, stageFilter, paidFilter).Render(ctx, w)
}

func (s *Server) HandleAdminUpdateOrderStage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !parseFormSafe(w, r) {
		return
	}
	code := strings.TrimSpace(chi.URLParam(r, "code"))
	newStage := strings.TrimSpace(r.FormValue("stage"))
	comment := strings.TrimSpace(r.FormValue("comment"))
	label, ok := orderStageLabels[newStage]
	if !ok {
		http.Error(w, "invalid order stage", http.StatusUnprocessableEntity)
		return
	}

	order, err := s.Queries.GetOrderByCode(ctx, code)
	if err != nil {
		http.NotFound(w, r)
		return
	}

	var history []models.OrderStageHistory
	if order.StagesHistory != "" {
		_ = json.Unmarshal([]byte(order.StagesHistory), &history)
	}
	history = append(history, models.OrderStageHistory{
		Stage:     newStage,
		Title:     label,
		Timestamp: time.Now().Format("02.01 15:04"),
		Comment:   comment,
		Done:      true,
	})
	historyJSON, _ := json.Marshal(history)

	updated, err := s.Queries.UpdateOrderStatus(ctx, db.UpdateOrderStatusParams{
		CurrentStage:  newStage,
		StagesHistory: string(historyJSON),
		OrderCode:     order.OrderCode,
	})
	if err != nil {
		slog.Error("failed to update order stage", "order_code", code, "error", err)
		http.Error(w, "failed to update order stage", http.StatusInternalServerError)
		return
	}

	if s.EventBus != nil {
		s.EventBus.Publish(ctx, events.OrderUpdatedEvent{
			OrderCode:    updated.OrderCode,
			CurrentStage: updated.CurrentStage,
			IsPaid:       updated.IsPaid == 1,
		})
	}
	w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Стадия заказа обновлена","tone":"success"}}`)
	s.HandleAdminTabOrders(w, r)
}

func (s *Server) HandleAdminToggleOrderPaid(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	code := strings.TrimSpace(chi.URLParam(r, "code"))
	order, err := s.Queries.GetOrderByCode(ctx, code)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	nextPaid := int64(1)
	if order.IsPaid == 1 {
		nextPaid = 0
	}
	updated, err := s.Queries.UpdateOrderPayment(ctx, db.UpdateOrderPaymentParams{
		IsPaid:    nextPaid,
		OrderCode: order.OrderCode,
	})
	if err != nil {
		slog.Error("failed to toggle order payment", "order_code", code, "error", err)
		http.Error(w, "failed to update order payment", http.StatusInternalServerError)
		return
	}
	if s.EventBus != nil {
		if updated.IsPaid == 1 {
			s.EventBus.Publish(ctx, events.OrderPaidEvent{
				OrderCode: updated.OrderCode,
				Amount:    updated.TotalAmount,
			})
		}
		s.EventBus.Publish(ctx, events.OrderUpdatedEvent{
			OrderCode:    updated.OrderCode,
			CurrentStage: updated.CurrentStage,
			IsPaid:       updated.IsPaid == 1,
		})
	}
	w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Статус оплаты обновлён","tone":"success"}}`)
	s.HandleAdminTabOrders(w, r)
}

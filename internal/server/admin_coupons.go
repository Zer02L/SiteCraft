package server

import (
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"

	"sitecraft/internal/db"
	"sitecraft/internal/models"
	"sitecraft/ui/pages"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

func (s *Server) HandleAdminTabCoupons(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	rows, err := s.Queries.ListCoupons(ctx)
	if err != nil {
		slog.Error("failed to list coupons", "error", err)
	}
	coupons := make([]models.Coupon, len(rows))
	for i, c := range rows {
		coupons[i] = models.Coupon{
			ID:             c.ID,
			Code:           c.Code,
			DiscountType:   c.DiscountType,
			DiscountValue:  c.DiscountValue,
			MinOrderAmount: c.MinOrderAmount,
			ValidUntil:     c.ValidUntil,
			UsageLimit:     int(c.UsageLimit),
			UsedCount:      int(c.UsedCount),
			Active:         c.Active == 1,
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pages.ClientCouponsTab(coupons).Render(ctx, w)
}

func (s *Server) HandleAdminSaveCoupon(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !parseFormSafe(w, r) {
		return
	}
	id := strings.TrimSpace(r.FormValue("id"))
	code := strings.ToUpper(strings.TrimSpace(r.FormValue("code")))
	discountType := strings.ToLower(strings.TrimSpace(r.FormValue("discount_type")))
	if discountType != "fixed" {
		discountType = "percent"
	}
	discountValue, _ := strconv.ParseFloat(strings.TrimSpace(r.FormValue("discount_value")), 64)
	minOrderAmount, _ := strconv.ParseFloat(strings.TrimSpace(r.FormValue("min_order_amount")), 64)
	usageLimit, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("usage_limit")), 10, 64)
	validUntil := strings.TrimSpace(r.FormValue("valid_until"))
	active := int64(0)
	if parseBoolFormField(r, "active", true) {
		active = 1
	}

	if code == "" || math.IsNaN(discountValue) || math.IsInf(discountValue, 0) || discountValue <= 0 ||
		(discountType == "percent" && discountValue > 100) ||
		math.IsNaN(minOrderAmount) || math.IsInf(minOrderAmount, 0) || minOrderAmount < 0 ||
		usageLimit < 0 {
		http.Error(w, "Некорректные параметры промокода", http.StatusUnprocessableEntity)
		return
	}

	if id != "" {
		if _, err := s.Queries.UpdateCoupon(ctx, db.UpdateCouponParams{
			ID:             id,
			Code:           code,
			DiscountType:   discountType,
			DiscountValue:  discountValue,
			MinOrderAmount: minOrderAmount,
			ValidUntil:     validUntil,
			UsageLimit:     usageLimit,
			Active:         active,
		}); err != nil {
			slog.Error("failed to update coupon", "id", id, "error", err)
			http.Error(w, "failed to update coupon", http.StatusInternalServerError)
			return
		}
	} else {
		if _, err := s.Queries.CreateCoupon(ctx, db.CreateCouponParams{
			ID:             uuid.New().String(),
			Code:           code,
			DiscountType:   discountType,
			DiscountValue:  discountValue,
			MinOrderAmount: minOrderAmount,
			ValidUntil:     validUntil,
			UsageLimit:     usageLimit,
			UsedCount:      0,
			Active:         active,
		}); err != nil {
			slog.Error("failed to create coupon", "code", code, "error", err)
			http.Error(w, "Промокод с таким кодом уже существует", http.StatusUnprocessableEntity)
			return
		}
	}

	w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Промокод сохранён","tone":"success"}}`)
	s.HandleAdminTabCoupons(w, r)
}

func (s *Server) HandleAdminToggleCoupon(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.Queries.ToggleCouponActive(r.Context(), id); err != nil {
		slog.Error("failed to toggle coupon", "id", id, "error", err)
		w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Не удалось обновить статус промокода","tone":"error"}}`)
	} else {
		w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Статус промокода обновлён","tone":"success"}}`)
	}
	s.HandleAdminTabCoupons(w, r)
}

func (s *Server) HandleAdminDeleteCoupon(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.Queries.DeleteCoupon(r.Context(), id); err != nil {
		slog.Error("failed to delete coupon", "id", id, "error", err)
	}
	w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Промокод удалён","tone":"success"}}`)
	s.HandleAdminTabCoupons(w, r)
}

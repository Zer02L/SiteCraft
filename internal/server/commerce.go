package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/mail"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"sitecraft/internal/db"
	"sitecraft/internal/events"
	"sitecraft/internal/models"
	"sitecraft/ui/components"
	"sitecraft/ui/pages"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

var nonPriceNumberPattern = regexp.MustCompile(`[^0-9.,]`)

func (s *Server) requestBaseURL(r *http.Request) string {
	scheme := "http"
	if proto := strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")); proto != "" {
		scheme = strings.ToLower(strings.TrimSpace(strings.Split(proto, ",")[0]))
	} else if r.TLS != nil {
		scheme = "https"
	}
	host := strings.TrimSpace(r.Host)
	if host == "" {
		host = "localhost"
	}
	return scheme + "://" + host
}

func parsePriceFloat(raw string) float64 {
	cleaned := nonPriceNumberPattern.ReplaceAllString(strings.ReplaceAll(raw, " ", ""), "")
	cleaned = strings.ReplaceAll(cleaned, ",", ".")
	if cleaned == "" {
		return 0
	}
	// If multiple dots remain, keep only the last decimal separator.
	if strings.Count(cleaned, ".") > 1 {
		last := strings.LastIndex(cleaned, ".")
		cleaned = strings.ReplaceAll(cleaned[:last], ".", "") + cleaned[last:]
	}
	val, err := strconv.ParseFloat(cleaned, 64)
	if err != nil || math.IsNaN(val) || math.IsInf(val, 0) || val < 0 {
		return 0
	}
	return val
}

func parseCouponExpiry(raw string) time.Time {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}
	}
	if len(raw) == 10 {
		if t, err := time.ParseInLocation("2006-01-02", raw, time.Local); err == nil {
			return t.Add(23*time.Hour + 59*time.Minute + 59*time.Second)
		}
	}
	return models.ParsePublishDate(raw)
}

func (s *Server) validateCoupon(ctx context.Context, rawCode string, subtotal float64, checkMinAmount bool) (db.Coupon, float64, string, bool) {
	code := strings.ToUpper(strings.TrimSpace(rawCode))
	if code == "" {
		return db.Coupon{}, 0, "Введите промокод", false
	}

	coupon, err := s.Queries.GetCouponByCode(ctx, code)
	if err != nil {
		return db.Coupon{}, 0, "Промокод не найден или неактивен", false
	}

	if exp := parseCouponExpiry(coupon.ValidUntil); !exp.IsZero() && time.Now().After(exp) {
		return db.Coupon{}, 0, "Срок действия промокода истёк", false
	}

	if coupon.UsageLimit > 0 && coupon.UsedCount >= coupon.UsageLimit {
		return db.Coupon{}, 0, "Лимит использований промокода исчерпан", false
	}

	if checkMinAmount && coupon.MinOrderAmount > 0 && subtotal < coupon.MinOrderAmount {
		return db.Coupon{}, 0, fmt.Sprintf("Минимальная сумма заказа для промокода: %.0f ₽", coupon.MinOrderAmount), false
	}

	var discount float64
	if strings.EqualFold(coupon.DiscountType, "fixed") {
		discount = coupon.DiscountValue
	} else {
		discount = math.Round(subtotal*coupon.DiscountValue) / 100
	}
	if discount < 0 {
		discount = 0
	}
	if subtotal > 0 && discount > subtotal {
		discount = subtotal
	}
	return coupon, discount, "", true
}

// HandleValidateCoupon checks promo code validity, expiration, usage limit, min order amount, and calculates discount.
func (s *Server) HandleValidateCoupon(w http.ResponseWriter, r *http.Request) {
	if !parseFormSafe(w, r) {
		return
	}
	code := strings.ToUpper(strings.TrimSpace(r.FormValue("code")))
	rawSubtotal := strings.TrimSpace(r.FormValue("subtotal"))
	hasSubtotal := rawSubtotal != ""
	var subtotal float64
	if hasSubtotal {
		if v, err := strconv.ParseFloat(rawSubtotal, 64); err == nil && v >= 0 {
			subtotal = v
		}
	}

	ctx := r.Context()
	coupon, discount, errMsg, ok := s.validateCoupon(ctx, code, subtotal, hasSubtotal)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if !ok {
		_ = components.CouponValidationPartial(false, errMsg).Render(ctx, w)
		return
	}

	var msg string
	switch {
	case strings.EqualFold(coupon.DiscountType, "fixed"):
		msg = fmt.Sprintf("Промокод %s применен: скидка %.0f ₽", coupon.Code, coupon.DiscountValue)
	case subtotal > 0:
		msg = fmt.Sprintf("Промокод %s применен: скидка %.0f%% (−%.0f ₽)", coupon.Code, coupon.DiscountValue, discount)
	default:
		msg = fmt.Sprintf("Промокод %s применен: скидка %.0f%%", coupon.Code, coupon.DiscountValue)
	}
	_ = components.CouponValidationPartial(true, msg).Render(ctx, w)
}

// HandleCheckout processes e-commerce / cart orders, validates coupons, persists service_orders, and optionally starts online payment.
func (s *Server) HandleCheckout(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !parseFormSafe(w, r) {
		return
	}
	if isHoneypotFilled(r) {
		slog.Warn("honeypot triggered on checkout form", "ip", extractClientIP(r))
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("HX-Trigger", "cart-cleared")
		_ = components.FormFeedback(components.FeedbackSuccess, "Заказ успешно оформлен!").Render(ctx, w)
		return
	}

	settings, _ := s.Repo.GetSiteSettings(ctx)
	if !s.verifyTurnstile(ctx, settings, r) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_ = components.FormFeedback(components.FeedbackError, "Подтвердите, что вы не робот (проверка Turnstile не пройдена).").Render(ctx, w)
		return
	}
	commerceCfg := models.ParseCommerceConfig(settings.CommerceConfig)
	upsellMap := make(map[string]models.CrossSellOption, len(commerceCfg.Upsells))
	for _, u := range commerceCfg.Upsells {
		upsellMap[u.ID] = u
	}

	name := strings.TrimSpace(r.FormValue("name"))
	phone := strings.TrimSpace(r.FormValue("phone"))
	email := strings.TrimSpace(r.FormValue("email"))
	address := strings.TrimSpace(r.FormValue("address"))
	comment := strings.TrimSpace(r.FormValue("comment"))
	deliveryType := strings.TrimSpace(r.FormValue("delivery_type"))
	if deliveryType == "" {
		deliveryType = "pickup"
	}
	deliveryZone := strings.TrimSpace(r.FormValue("delivery_zone"))
	if deliveryZone == "" {
		deliveryZone = "city"
	}
	couponCode := strings.ToUpper(strings.TrimSpace(r.FormValue("code")))
	payOnline := strings.EqualFold(strings.TrimSpace(r.FormValue("pay_online")), "true")

	if utf8.RuneCountInString(name) < 2 || utf8.RuneCountInString(name) > 120 ||
		utf8.RuneCountInString(phone) < 6 || utf8.RuneCountInString(phone) > 40 {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_ = components.FormFeedback(components.FeedbackError, "Укажите корректное имя (2–120 символов) и телефон для оформления заказа.").Render(ctx, w)
		return
	}
	if email != "" {
		if _, err := mail.ParseAddress(email); err != nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusUnprocessableEntity)
			_ = components.FormFeedback(components.FeedbackError, "Укажите корректный email.").Render(ctx, w)
			return
		}
	}

	rawItems := strings.TrimSpace(r.FormValue("cart_payload"))
	if rawItems == "" {
		rawItems = strings.TrimSpace(r.FormValue("items"))
	}
	var cartItems []models.CartItem
	if rawItems == "" || json.Unmarshal([]byte(rawItems), &cartItems) != nil || len(cartItems) == 0 {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_ = components.FormFeedback(components.FeedbackError, "Корзина пуста или содержит некорректные позиции.").Render(ctx, w)
		return
	}

	var validItems []models.CartItem
	var subtotal float64
	stockDecrements := make(map[string]int64)
	for _, it := range cartItems {
		if it.Qty <= 0 {
			continue
		}
		unitPrice := it.Price
		title := strings.TrimSpace(it.Title)
		if upsell, ok := upsellMap[it.ID]; ok {
			unitPrice = upsell.Price
			if title == "" {
				title = upsell.Title
			}
		} else if it.ID != "" {
			if svc, err := s.Repo.GetServiceByID(ctx, it.ID); err == nil {
				if svc.Title != "" {
					title = svc.Title
				}
				if parsed := parsePriceFloat(svc.Price); parsed > 0 {
					unitPrice = parsed
				}
				if !svc.IsPreorder && svc.StockCount >= 0 {
					stockDecrements[svc.ID] += int64(it.Qty)
				}
			}
		}
		if unitPrice < 0 || math.IsNaN(unitPrice) || math.IsInf(unitPrice, 0) {
			unitPrice = 0
		}
		if title == "" {
			title = "Позиция заказа"
		}
		it.Title = title
		it.Price = unitPrice
		validItems = append(validItems, it)
		subtotal += unitPrice * float64(it.Qty)
	}

	if len(validItems) == 0 {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_ = components.FormFeedback(components.FeedbackError, "Выберите хотя бы одну позицию с корректным количеством.").Render(ctx, w)
		return
	}

	var deliveryFee float64
	if deliveryType == "courier" {
		var matchedZone *models.DeliveryZone
		for i := range commerceCfg.DeliveryZones {
			if commerceCfg.DeliveryZones[i].ID == deliveryZone {
				matchedZone = &commerceCfg.DeliveryZones[i]
				break
			}
		}
		if matchedZone == nil && len(commerceCfg.DeliveryZones) > 0 {
			matchedZone = &commerceCfg.DeliveryZones[0]
		}
		if matchedZone != nil {
			deliveryFee = matchedZone.Price
			if matchedZone.FreeFrom > 0 && subtotal >= matchedZone.FreeFrom {
				deliveryFee = 0
			}
		}
	}

	var appliedCoupon db.Coupon
	var discount float64
	var hasCoupon bool
	if couponCode != "" {
		var errMsg string
		appliedCoupon, discount, errMsg, hasCoupon = s.validateCoupon(ctx, couponCode, subtotal, true)
		if !hasCoupon {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusUnprocessableEntity)
			_ = components.FormFeedback(components.FeedbackError, errMsg).Render(ctx, w)
			return
		}
	}

	totalAmount := math.Max(0, subtotal-discount) + deliveryFee
	orderCode := "ORD-" + strings.ToUpper(strings.ReplaceAll(uuid.NewString(), "-", "")[:6])
	itemTitle := validItems[0].Title
	if len(validItems) > 1 {
		itemTitle = fmt.Sprintf("%s и ещё %d", validItems[0].Title, len(validItems)-1)
	}

	var noteParts []string
	var itemSummaries []string
	for _, it := range validItems {
		itemSummaries = append(itemSummaries, fmt.Sprintf("%s ×%d (%.0f ₽)", it.Title, it.Qty, it.Price*float64(it.Qty)))
	}
	noteParts = append(noteParts, "Состав: "+strings.Join(itemSummaries, ", "))
	if deliveryType == "courier" {
		noteParts = append(noteParts, fmt.Sprintf("Доставка (%s): %.0f ₽", deliveryZone, deliveryFee))
	} else {
		noteParts = append(noteParts, "Получение: самовывоз")
	}
	if address != "" {
		noteParts = append(noteParts, "Адрес: "+address)
	}
	if comment != "" {
		noteParts = append(noteParts, "Комментарий: "+comment)
	}
	if hasCoupon {
		noteParts = append(noteParts, fmt.Sprintf("Промокод %s (−%.0f ₽)", appliedCoupon.Code, discount))
	}
	notes := strings.Join(noteParts, " · ")

	historyJSON, _ := json.Marshal([]models.OrderStageHistory{
		{
			Stage:     "received",
			Title:     "Заказ оформлен на сайте",
			Timestamp: time.Now().Format("02.01 15:04"),
			Comment:   notes,
			Done:      true,
		},
	})

	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		slog.Error("failed to begin checkout transaction", "error", err)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusInternalServerError)
		_ = components.FormFeedback(components.FeedbackError, "Ошибка оформления заказа. Повторите попытку.").Render(ctx, w)
		return
	}
	defer func() { _ = tx.Rollback() }()
	qtx := s.Queries.WithTxAware(tx)

	for svcID, qty := range stockDecrements {
		affected, decErr := qtx.DecrementServiceStock(ctx, db.DecrementServiceStockParams{
			StockCount:   qty,
			ID:           svcID,
			StockCount_2: qty,
		})
		if decErr != nil {
			slog.Error("failed to decrement service stock", "service_id", svcID, "error", decErr)
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusInternalServerError)
			_ = components.FormFeedback(components.FeedbackError, "Ошибка проверки остатков товара.").Render(ctx, w)
			return
		}
		if affected == 0 {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusConflict)
			_ = components.FormFeedback(components.FeedbackError, "Недостаточно товара на складе для выбранного количества.").Render(ctx, w)
			return
		}
	}

	if _, err := qtx.CreateOrder(ctx, db.CreateOrderParams{
		ID:            uuid.New().String(),
		OrderCode:     orderCode,
		ClientName:    name,
		ClientPhone:   phone,
		ItemTitle:     itemTitle,
		CurrentStage:  "received",
		TotalAmount:   totalAmount,
		IsPaid:        0,
		StagesHistory: string(historyJSON),
		Notes:         notes,
	}); err != nil {
		slog.Error("failed to create checkout order", "error", err)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusInternalServerError)
		_ = components.FormFeedback(components.FeedbackError, "Ошибка оформления заказа. Повторите попытку.").Render(ctx, w)
		return
	}

	if hasCoupon {
		if err := qtx.IncrementCouponUsed(ctx, appliedCoupon.ID); err != nil {
			slog.Warn("failed to increment coupon usage", "coupon_id", appliedCoupon.ID, "error", err)
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusInternalServerError)
			_ = components.FormFeedback(components.FeedbackError, "Ошибка применения промокода.").Render(ctx, w)
			return
		}
	}

	if err := tx.Commit(); err != nil {
		slog.Error("failed to commit checkout transaction", "error", err)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusInternalServerError)
		_ = components.FormFeedback(components.FeedbackError, "Ошибка сохранения заказа. Повторите попытку.").Render(ctx, w)
		return
	}
	if len(stockDecrements) > 0 {
		s.Repo.Cache().InvalidateServices()
	}

	lead := models.Lead{
		Name:   name,
		Phone:  phone,
		Email:  email,
		Source: fmt.Sprintf("Заказ %s (%.0f ₽)", orderCode, totalAmount),
		Status: "новая",
	}
	if createdLead, err := s.Repo.CreateLead(ctx, lead); err == nil {
		s.Repo.Cache().InvalidateRecentActivity()
		if s.EventBus != nil {
			s.EventBus.Publish(ctx, events.LeadCreatedEvent{
				Settings: settings,
				Lead:     createdLead,
			})
		}
	}

	var paymentURL string
	if payOnline && totalAmount > 0 {
		payRes, err := s.newPaymentProvider(settings).CreatePayment(models.PaymentRequest{
			Amount:      totalAmount,
			Currency:    "RUB",
			Description: "Оплата заказа " + orderCode,
			ReturnURL:   s.requestBaseURL(r) + "/track/" + url.PathEscape(orderCode),
			Email:       email,
			Phone:       phone,
			OrderCode:   orderCode,
		})
		if err != nil {
			slog.Warn("failed to initiate online payment on checkout", "order_code", orderCode, "error", err)
		} else if payRes.PaymentURL != "" {
			paymentURL = payRes.PaymentURL
		}
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("HX-Trigger", "cart-cleared")
	_ = components.CheckoutSuccessPartial(orderCode, totalAmount, phone, paymentURL).Render(ctx, w)
}

// HandlePaymentModal renders quick payment modal HTML bound to an order or service.
func (s *Server) HandlePaymentModal(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	settings, _ := s.Repo.GetSiteSettings(ctx)

	orderCode := strings.TrimSpace(r.URL.Query().Get("order_code"))
	serviceID := strings.TrimSpace(r.URL.Query().Get("service_id"))

	var svc models.ServiceItem
	var fixedAmount float64

	if orderCode != "" {
		order, err := s.Queries.GetOrderByCode(ctx, orderCode)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		svc.Title = order.ItemTitle
		fixedAmount = order.TotalAmount
	} else if serviceID != "" {
		if found, err := s.Repo.GetServiceByID(ctx, serviceID); err == nil {
			svc = found
			fixedAmount = parsePriceFloat(found.Price)
		}
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = components.PaymentModal(settings, svc, fixedAmount, orderCode).Render(ctx, w)
}

// HandleCreatePayment initializes online payment via modules.PaymentProvider and validates server-side order amounts.
func (s *Server) HandleCreatePayment(w http.ResponseWriter, r *http.Request) {
	if !parseFormSafe(w, r) {
		return
	}
	isHTMX := r.Header.Get("HX-Request") == "true"

	ctx := r.Context()
	if isHoneypotFilled(r) {
		slog.Warn("honeypot triggered on payment form", "ip", extractClientIP(r))
		if isHTMX {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_ = components.FormFeedback(components.FeedbackSuccess, "Запрос принят").Render(ctx, w)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"success": true, "status": "pending"})
		return
	}

	settings, _ := s.Repo.GetSiteSettings(ctx)

	orderCode := strings.TrimSpace(r.FormValue("order_code"))
	serviceID := strings.TrimSpace(r.FormValue("service_id"))
	description := strings.TrimSpace(r.FormValue("description"))
	email := strings.TrimSpace(r.FormValue("email"))
	phone := strings.TrimSpace(r.FormValue("phone"))

	var amount float64
	if orderCode != "" {
		order, err := s.Queries.GetOrderByCode(ctx, orderCode)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		amount = order.TotalAmount
		if description == "" {
			description = "Оплата заказа " + order.OrderCode
		}
	} else {
		if rawAmt := strings.TrimSpace(r.FormValue("amount")); rawAmt != "" {
			if parsed, err := strconv.ParseFloat(strings.ReplaceAll(rawAmt, ",", "."), 64); err == nil {
				amount = parsed
			}
		}
		if amount <= 0 && serviceID != "" {
			if svc, err := s.Repo.GetServiceByID(ctx, serviceID); err == nil {
				amount = parsePriceFloat(svc.Price)
				if description == "" {
					description = svc.Title
				}
			}
		}
	}

	if amount < 1 || math.IsNaN(amount) || math.IsInf(amount, 0) {
		if isHTMX {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusUnprocessableEntity)
			_ = components.FormFeedback(components.FeedbackError, "Укажите корректную сумму оплаты (от 1 ₽).").Render(ctx, w)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "invalid amount"})
		return
	}

	if description == "" {
		description = "Оплата услуги — " + settings.SiteName
	}

	returnURL := s.requestBaseURL(r) + "/"
	if orderCode != "" {
		returnURL = s.requestBaseURL(r) + "/track/" + orderCode
	}

	res, err := s.newPaymentProvider(settings).CreatePayment(models.PaymentRequest{
		Amount:      amount,
		Currency:    "RUB",
		Description: description,
		ReturnURL:   returnURL,
		Email:       email,
		Phone:       phone,
		OrderCode:   orderCode,
	})
	if err != nil {
		slog.Error("payment creation failed", "error", err)
		if isHTMX {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadGateway)
			_ = components.FormFeedback(components.FeedbackError, "Не удалось создать платеж. Попробуйте позже.").Render(ctx, w)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": err.Error()})
		return
	}

	if orderCode != "" && res.Status == "succeeded" {
		if _, err := s.Queries.UpdateOrderPayment(ctx, db.UpdateOrderPaymentParams{
			IsPaid:    1,
			OrderCode: orderCode,
		}); err == nil && s.EventBus != nil {
			s.EventBus.Publish(ctx, events.OrderPaidEvent{
				OrderCode: orderCode,
				Amount:    amount,
				PaymentID: res.PaymentID,
			})
			s.EventBus.Publish(ctx, events.OrderUpdatedEvent{
				OrderCode: orderCode,
				IsPaid:    true,
			})
		}
	}

	if isHTMX {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = components.PaymentSuccessMessage(res).Render(ctx, w)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"success":     true,
		"payment_id":  res.PaymentID,
		"status":      res.Status,
		"payment_url": res.PaymentURL,
		"is_mock":     res.IsMock,
		"order_code":  orderCode,
		"amount":      amount,
	})
}

// markOrderPaidIdempotent marks an order as paid and emits payment/update events only once.
func (s *Server) markOrderPaidIdempotent(ctx context.Context, orderCode, paymentID string, amount float64) (bool, error) {
	order, err := s.Queries.GetOrderByCode(ctx, orderCode)
	if err != nil {
		return false, err
	}
	if order.IsPaid == 1 {
		return false, nil
	}
	if amount > 0 && math.Abs(order.TotalAmount-amount) > 0.01 {
		return false, fmt.Errorf("payment amount mismatch: expected %.2f, got %.2f", order.TotalAmount, amount)
	}
	if _, err := s.Queries.UpdateOrderPayment(ctx, db.UpdateOrderPaymentParams{
		IsPaid:    1,
		OrderCode: orderCode,
	}); err != nil {
		return false, err
	}
	if s.EventBus != nil {
		paidAmount := amount
		if paidAmount <= 0 {
			paidAmount = order.TotalAmount
		}
		s.EventBus.Publish(ctx, events.OrderPaidEvent{
			OrderCode: orderCode,
			Amount:    paidAmount,
			PaymentID: paymentID,
		})
		s.EventBus.Publish(ctx, events.OrderUpdatedEvent{
			OrderCode:    orderCode,
			CurrentStage: order.CurrentStage,
			IsPaid:       true,
		})
	}
	return true, nil
}

// HandlePaymentSuccess renders payment status after gateway redirect and back-verifies payment status.
func (s *Server) HandlePaymentSuccess(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	settings, _ := s.Repo.GetSiteSettings(ctx)
	content, _ := s.Repo.GetSiteContent(ctx)

	paymentID := strings.TrimSpace(r.URL.Query().Get("payment_id"))
	orderCode := strings.TrimSpace(r.URL.Query().Get("order_code"))
	amount, _ := strconv.ParseFloat(strings.TrimSpace(r.URL.Query().Get("amount")), 64)

	status := ""
	verified := false
	if paymentID != "" {
		ps, err := s.newPaymentProvider(settings).GetPaymentStatus(ctx, paymentID)
		if err != nil {
			slog.Warn("failed to verify payment status on return page", "payment_id", paymentID, "error", err)
			status = "pending"
		} else {
			status = ps.Status
			if ps.OrderCode != "" && orderCode == "" {
				orderCode = ps.OrderCode
			}
			if ps.Amount > 0 {
				amount = ps.Amount
			}
			if ps.Status == "succeeded" {
				verified = true
				if orderCode != "" {
					if _, markErr := s.markOrderPaidIdempotent(ctx, orderCode, ps.ID, ps.Amount); markErr != nil {
						slog.Warn("payment return could not mark order paid", "order_code", orderCode, "error", markErr)
						verified = false
					}
				}
			}
		}
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pages.PaymentSuccessPage(settings, content, paymentID, orderCode, status, amount, verified).Render(ctx, w)
}

// HandlePaymentWebhook handles payment gateway notifications and always back-verifies status via the API.
func (s *Server) HandlePaymentWebhook(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		http.Error(w, "failed to read body", http.StatusBadRequest)
		return
	}

	var payload struct {
		Event  string `json:"event"`
		Object struct {
			ID       string `json:"id"`
			Metadata struct {
				OrderCode string `json:"order_code"`
			} `json:"metadata"`
		} `json:"object"`
	}
	if err := json.Unmarshal(body, &payload); err != nil || strings.TrimSpace(payload.Object.ID) == "" {
		http.Error(w, "invalid webhook payload", http.StatusBadRequest)
		return
	}

	settings, _ := s.Repo.GetSiteSettings(ctx)
	ps, err := s.newPaymentProvider(settings).GetPaymentStatus(ctx, payload.Object.ID)
	if err != nil {
		slog.Warn("webhook payment verification failed", "payment_id", payload.Object.ID, "error", err)
		http.Error(w, "verification failed", http.StatusBadGateway)
		return
	}

	if ps.Status != "succeeded" {
		w.WriteHeader(http.StatusOK)
		return
	}

	orderCode := strings.TrimSpace(ps.OrderCode)
	if orderCode == "" {
		orderCode = strings.TrimSpace(payload.Object.Metadata.OrderCode)
	}
	if orderCode == "" {
		w.WriteHeader(http.StatusOK)
		return
	}

	if _, err := s.markOrderPaidIdempotent(ctx, orderCode, ps.ID, ps.Amount); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			w.WriteHeader(http.StatusOK)
			return
		}
		slog.Warn("webhook order payment update rejected", "order_code", orderCode, "error", err)
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}

	w.WriteHeader(http.StatusOK)
}

func nonEmptyOr(val, fallback string) string {
	if strings.TrimSpace(val) != "" {
		return strings.TrimSpace(val)
	}
	return fallback
}

func buildGOSTPaymentCode(sup models.InvoiceEntity, purpose string, amount float64) string {
	kopecks := int64(math.Round(amount * 100))
	return fmt.Sprintf(
		"ST00012|Name=%s|PersonalAcc=%s|BankName=%s|BIC=%s|CorrespAcc=%s|PayeeINN=%s|KPP=%s|Purpose=%s|Sum=%d",
		sup.Name, sup.BankAccount, sup.BankName, sup.BankBIK, sup.BankCorr, sup.INN, sup.KPP, purpose, kopecks,
	)
}

func formatRublesInWords(amount float64) string {
	if amount < 0 {
		amount = 0
	}
	totalKop := int64(math.Round(amount * 100))
	rub := totalKop / 100
	kop := totalKop % 100
	return fmt.Sprintf("%d руб. %02d коп.", rub, kop)
}

// HandleInvoice renders a B2B invoice from real order and supplier settings data.
func (s *Server) HandleInvoice(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	settings, _ := s.Repo.GetSiteSettings(ctx)
	content, _ := s.Repo.GetSiteContent(ctx)

	supplier := models.InvoiceEntity{
		Name:        nonEmptyOr(settings.LegalEntity, nonEmptyOr(settings.SiteName, "SiteCraft")),
		INN:         settings.INN,
		KPP:         settings.KPP,
		OGRN:        settings.OGRN,
		Address:     nonEmptyOr(settings.LegalAddress, content.Address),
		Phone:       nonEmptyOr(content.Phone1, content.Phone2),
		BankName:    settings.BankName,
		BankBIK:     settings.BankBIK,
		BankAccount: settings.BankAccount,
		BankCorr:    settings.BankCorr,
	}

	code := strings.TrimSpace(chi.URLParam(r, "code"))
	if code == "" {
		code = strings.TrimSpace(r.URL.Query().Get("code"))
	}

	inv := &models.InvoiceData{
		InvoiceDate: time.Now().Format("02.01.2006"),
		Supplier:    supplier,
		VATText:     "Без НДС (УСН)",
	}

	if code != "" {
		order, err := s.Queries.GetOrderByCode(ctx, code)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				http.NotFound(w, r)
				return
			}
			http.Error(w, "Failed to load invoice order", http.StatusInternalServerError)
			return
		}
		inv.OrderCode = order.OrderCode
		inv.InvoiceNumber = "СЧ-" + order.OrderCode
		inv.Customer = models.InvoiceEntity{
			Name:  nonEmptyOr(order.ClientName, "Клиент"),
			Phone: order.ClientPhone,
		}
		inv.Items = []models.InvoiceLineItem{
			{
				Index:    1,
				Title:    order.ItemTitle,
				Unit:     "усл.",
				Quantity: 1,
				Price:    order.TotalAmount,
				Amount:   order.TotalAmount,
			},
		}
		inv.TotalAmount = order.TotalAmount
		inv.Notes = order.Notes
	} else {
		inv.InvoiceNumber = "СЧ-ПРЕВЬЮ"
		inv.Customer = models.InvoiceEntity{
			Name: "Образец плательщика",
		}
		services, _ := s.Repo.GetServices(ctx)
		var total float64
		for _, svc := range services {
			if len(inv.Items) >= 3 {
				break
			}
			p := parsePriceFloat(svc.Price)
			if p <= 0 {
				continue
			}
			idx := len(inv.Items) + 1
			inv.Items = append(inv.Items, models.InvoiceLineItem{
				Index:    idx,
				Title:    svc.Title,
				Unit:     "усл.",
				Quantity: 1,
				Price:    p,
				Amount:   p,
			})
			total += p
		}
		if len(inv.Items) == 0 {
			inv.Items = []models.InvoiceLineItem{
				{Index: 1, Title: "Консультационные услуги", Unit: "усл.", Quantity: 1, Price: 0, Amount: 0},
			}
		}
		inv.TotalAmount = total
	}

	inv.TotalInWords = formatRublesInWords(inv.TotalAmount)
	inv.PaymentCode = buildGOSTPaymentCode(supplier, "Оплата по счету "+inv.InvoiceNumber, inv.TotalAmount)

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pages.InvoicePage(inv, settings).Render(ctx, w)
}

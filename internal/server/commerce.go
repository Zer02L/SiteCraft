package server

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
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
	"sitecraft/internal/modules"
	"sitecraft/internal/secrets"
	"sitecraft/ui/components"
	"sitecraft/ui/pages"

	"github.com/google/uuid"
)

var nonPriceNumberPattern = regexp.MustCompile(`[^0-9.,]`)

func (s *Server) requestBaseURL(r *http.Request) string {
	scheme := "http"
	if isHTTPS(r) {
		scheme = "https"
	}
	host := strings.TrimSpace(r.Host)
	if host == "" {
		host = "localhost"
	}
	return scheme + "://" + host
}

func isMockPaymentBlockedInProd(prov modules.PaymentProvider) bool {
	if !secrets.IsProductionEnv() {
		return false
	}
	_, isMock := prov.(*modules.MockPaymentProvider)
	return isMock
}

const (
	maxCartItems = 50
	maxCartQty   = 1000
)

type cartCalculation struct {
	Items           []models.CartItem
	StockDecrements map[string]int64
	Subtotal        float64
	DeliveryFee     float64
	Discount        float64
	TotalAmount     float64
	AppliedCoupon   db.Coupon
	HasCoupon       bool
}

func (s *Server) calculateCartTotals(
	ctx context.Context,
	cartItems []models.CartItem,
	commerceCfg models.CommerceConfig,
	deliveryType, deliveryZone, couponCode string,
) (*cartCalculation, int, string) {
	if len(cartItems) > maxCartItems {
		return nil, http.StatusUnprocessableEntity, "Слишком много позиций в корзине (макс. 50)."
	}

	upsellMap := make(map[string]models.CrossSellOption, len(commerceCfg.Upsells))
	for _, u := range commerceCfg.Upsells {
		upsellMap[u.ID] = u
	}

	calc := &cartCalculation{
		StockDecrements: make(map[string]int64),
	}

	for _, it := range cartItems {
		if it.Qty <= 0 {
			continue
		}
		if it.Qty > maxCartQty {
			return nil, http.StatusUnprocessableEntity, "Некорректное количество товара в корзине."
		}
		itemID := strings.TrimSpace(it.ID)
		if itemID == "" {
			return nil, http.StatusUnprocessableEntity, "Некорректная позиция в корзине."
		}
		var unitPrice float64
		title := strings.TrimSpace(it.Title)
		if upsell, ok := upsellMap[itemID]; ok {
			unitPrice = upsell.Price
			if title == "" {
				title = upsell.Title
			}
		} else {
			svc, err := s.Repo.GetServiceByID(ctx, itemID)
			if err != nil {
				return nil, http.StatusUnprocessableEntity, "Выбранная услуга или товар не найден в каталоге."
			}
			if svc.Title != "" {
				title = svc.Title
			}
			unitPrice = parsePriceFloat(svc.Price)
			if !svc.IsPreorder && svc.StockCount >= 0 {
				calc.StockDecrements[svc.ID] += int64(it.Qty)
			}
		}
		if unitPrice < 0 || math.IsNaN(unitPrice) || math.IsInf(unitPrice, 0) {
			unitPrice = 0
		}
		if title == "" {
			title = "Позиция заказа"
		}
		it.ID = itemID
		it.Title = title
		it.Price = unitPrice
		calc.Items = append(calc.Items, it)
		calc.Subtotal += unitPrice * float64(it.Qty)
	}

	if len(calc.Items) == 0 {
		return nil, http.StatusUnprocessableEntity, "Выберите хотя бы одну позицию с корректным количеством."
	}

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
			calc.DeliveryFee = matchedZone.Price
			if matchedZone.FreeFrom > 0 && calc.Subtotal >= matchedZone.FreeFrom {
				calc.DeliveryFee = 0
			}
		}
	}

	if couponCode != "" {
		appliedCoupon, discount, errMsg, ok := s.validateCoupon(ctx, couponCode, calc.Subtotal, true)
		if !ok {
			return nil, http.StatusUnprocessableEntity, errMsg
		}
		calc.AppliedCoupon = appliedCoupon
		calc.Discount = discount
		calc.HasCoupon = true
	}

	calc.TotalAmount = math.Max(0, calc.Subtotal-calc.Discount) + calc.DeliveryFee
	return calc, 0, ""
}

func generateOrderCode() string {
	var b [5]byte
	if _, err := rand.Read(b[:]); err == nil {
		return "ORD-" + strings.ToUpper(hex.EncodeToString(b[:]))
	}
	return "ORD-" + strings.ToUpper(strings.ReplaceAll(uuid.NewString(), "-", "")[:10])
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
		w.Header().Set("HX-Trigger", "cart-cleared")
		renderHTMXFeedback(w, r, http.StatusOK, components.FeedbackSuccess, "Заказ успешно оформлен!")
		return
	}

	settings, _ := s.Repo.GetSiteSettings(ctx)
	if !s.verifyTurnstile(ctx, settings, r) {
		renderHTMXError(w, r, http.StatusUnprocessableEntity, "Подтвердите, что вы не робот (проверка Turnstile не пройдена).")
		return
	}
	commerceCfg := models.ParseCommerceConfig(settings.CommerceConfig)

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
		renderHTMXError(w, r, http.StatusUnprocessableEntity, "Укажите корректное имя (2–120 символов) и телефон для оформления заказа.")
		return
	}
	if utf8.RuneCountInString(address) > 300 || utf8.RuneCountInString(comment) > 1000 {
		renderHTMXError(w, r, http.StatusUnprocessableEntity, "Превышена допустимая длина адреса или комментария.")
		return
	}
	if email != "" {
		if _, err := mail.ParseAddress(email); err != nil {
			renderHTMXError(w, r, http.StatusUnprocessableEntity, "Укажите корректный email.")
			return
		}
	}

	rawItems := strings.TrimSpace(r.FormValue("cart_payload"))
	if rawItems == "" {
		rawItems = strings.TrimSpace(r.FormValue("items"))
	}
	var cartItems []models.CartItem
	if rawItems == "" || json.Unmarshal([]byte(rawItems), &cartItems) != nil || len(cartItems) == 0 {
		renderHTMXError(w, r, http.StatusUnprocessableEntity, "Корзина пуста или содержит некорректные позиции.")
		return
	}

	calc, errStatus, errMsg := s.calculateCartTotals(ctx, cartItems, commerceCfg, deliveryType, deliveryZone, couponCode)
	if errStatus != 0 {
		renderHTMXError(w, r, errStatus, errMsg)
		return
	}

	validItems := calc.Items
	stockDecrements := calc.StockDecrements
	deliveryFee := calc.DeliveryFee
	appliedCoupon := calc.AppliedCoupon
	discount := calc.Discount
	hasCoupon := calc.HasCoupon
	totalAmount := calc.TotalAmount
	orderCode := generateOrderCode()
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
		renderHTMXError(w, r, http.StatusInternalServerError, "Ошибка оформления заказа. Повторите попытку.")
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
			renderHTMXError(w, r, http.StatusInternalServerError, "Ошибка проверки остатков товара.")
			return
		}
		if affected == 0 {
			renderHTMXError(w, r, http.StatusConflict, "Недостаточно товара на складе для выбранного количества.")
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
		renderHTMXError(w, r, http.StatusInternalServerError, "Ошибка оформления заказа. Повторите попытку.")
		return
	}

	if hasCoupon {
		affected, err := qtx.IncrementCouponUsed(ctx, appliedCoupon.ID)
		if err != nil {
			slog.Warn("failed to increment coupon usage", "coupon_id", appliedCoupon.ID, "error", err)
			renderHTMXError(w, r, http.StatusInternalServerError, "Ошибка применения промокода.")
			return
		}
		if affected == 0 {
			renderHTMXError(w, r, http.StatusConflict, "Лимит использований промокода исчерпан.")
			return
		}
	}

	if err := tx.Commit(); err != nil {
		slog.Error("failed to commit checkout transaction", "error", err)
		renderHTMXError(w, r, http.StatusInternalServerError, "Ошибка сохранения заказа. Повторите попытку.")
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
			renderHTMXFeedback(w, r, http.StatusOK, components.FeedbackSuccess, "Запрос принят")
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
	switch {
	case orderCode != "":
		order, err := s.Queries.GetOrderByCode(ctx, orderCode)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		amount = order.TotalAmount
		if description == "" {
			description = "Оплата заказа " + order.OrderCode
		}
	case serviceID != "":
		svc, err := s.Repo.GetServiceByID(ctx, serviceID)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		amount = parsePriceFloat(svc.Price)
		if description == "" {
			description = svc.Title
		}
	default:
		if rawAmt := strings.TrimSpace(r.FormValue("amount")); rawAmt != "" {
			if parsed, err := strconv.ParseFloat(strings.ReplaceAll(rawAmt, ",", "."), 64); err == nil {
				amount = parsed
			}
		}
	}

	if amount < 1 || math.IsNaN(amount) || math.IsInf(amount, 0) {
		if isHTMX {
			renderHTMXError(w, r, http.StatusUnprocessableEntity, "Укажите корректную сумму оплаты (от 1 ₽).")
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
		returnURL = s.requestBaseURL(r) + "/track/" + url.PathEscape(orderCode)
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
			renderHTMXError(w, r, http.StatusBadGateway, "Не удалось создать платеж. Попробуйте позже.")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "payment creation failed"})
		return
	}

	if orderCode != "" && res.Status == "succeeded" {
		if _, err := s.markOrderPaidIdempotent(ctx, orderCode, res.PaymentID, amount); err != nil {
			slog.Warn("failed to mark order paid after synchronous payment", "order_code", orderCode, "error", err)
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
		prov := s.newPaymentProvider(settings)
		if isMockPaymentBlockedInProd(prov) {
			status = "unconfigured"
		} else {
			ps, err := prov.GetPaymentStatus(ctx, paymentID)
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
	prov := s.newPaymentProvider(settings)
	if isMockPaymentBlockedInProd(prov) {
		http.Error(w, "online payments not configured", http.StatusServiceUnavailable)
		return
	}
	ps, err := prov.GetPaymentStatus(ctx, payload.Object.ID)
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
		http.Error(w, "payment verification rejected", http.StatusUnprocessableEntity)
		return
	}

	w.WriteHeader(http.StatusOK)
}

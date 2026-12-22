package models

import (
	"encoding/json"
	"strings"
)

// Coupon represents a promotional discount code.
type Coupon struct {
	ID             string  `json:"id"`
	Code           string  `json:"code"`
	DiscountType   string  `json:"discount_type"` // "percent" or "fixed"
	DiscountValue  float64 `json:"discount_value"`
	MinOrderAmount float64 `json:"min_order_amount"`
	ValidUntil     string  `json:"valid_until"`
	UsageLimit     int     `json:"usage_limit"`
	UsedCount      int     `json:"used_count"`
	Active         bool    `json:"active"`
}

// DeliveryZone represents a geographic tariff zone for courier delivery.
type DeliveryZone struct {
	ID       string  `json:"id"`
	Title    string  `json:"title"`
	Price    float64 `json:"price"`
	FreeFrom float64 `json:"free_from"` // 0 = no free threshold, >0 = free above this order amount
	Estimate string  `json:"estimate"`  // e.g. "40-60 мин" or "1-2 дня"
}

// CrossSellOption represents an up-sell or companion offer inside the cart drawer.
type CrossSellOption struct {
	ID       string  `json:"id"`
	Title    string  `json:"title"`
	Price    float64 `json:"price"`
	Subtitle string  `json:"subtitle"`
	Icon     string  `json:"icon"`
}

// CommerceConfig configures server-authoritative delivery zones and upsell offers.
type CommerceConfig struct {
	DeliveryZones []DeliveryZone    `json:"delivery_zones"`
	Upsells       []CrossSellOption `json:"upsells"`
}

// DefaultCommerceConfig returns the standard delivery zones and upsell options.
func DefaultCommerceConfig() CommerceConfig {
	return CommerceConfig{
		DeliveryZones: []DeliveryZone{
			{ID: "city", Title: "В черте города", Price: 300, FreeFrom: 2500, Estimate: "1-2 дня"},
			{ID: "suburb", Title: "Пригород", Price: 650, FreeFrom: 0, Estimate: "2-3 дня"},
			{ID: "region", Title: "Регион", Price: 1200, FreeFrom: 0, Estimate: "3-5 дней"},
		},
		Upsells: []CrossSellOption{
			{ID: "upsell_express", Title: "Экспресс-выезд / сборка", Price: 390, Subtitle: "Приоритетная обработка заказа"},
			{ID: "upsell_warranty", Title: "Расширенная гарантия 1 год", Price: 590, Subtitle: "Дополнительная защита"},
		},
	}
}

// ParseCommerceConfig parses JSON commerce config, falling back to DefaultCommerceConfig if empty or invalid.
func ParseCommerceConfig(raw string) CommerceConfig {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return DefaultCommerceConfig()
	}
	var cfg CommerceConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return DefaultCommerceConfig()
	}
	def := DefaultCommerceConfig()
	if len(cfg.DeliveryZones) == 0 {
		cfg.DeliveryZones = def.DeliveryZones
	}
	if len(cfg.Upsells) == 0 {
		cfg.Upsells = def.Upsells
	}
	return cfg
}

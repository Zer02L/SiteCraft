package events

import "sitecraft/internal/models"

const (
	EventLeadCreated  = "lead.created"
	EventOrderPaid    = "order.paid"
	EventOrderUpdated = "order.updated"
	EventSiteMutated  = "site.mutated"
	EventChatMessage  = "chat.message"
)

// LeadCreatedEvent is fired when a visitor submits a lead/booking form.
type LeadCreatedEvent struct {
	Settings models.SiteSettings
	Lead     models.Lead
}

func (e LeadCreatedEvent) EventName() string {
	return EventLeadCreated
}

// OrderPaidEvent is fired when an order/service invoice is successfully paid.
type OrderPaidEvent struct {
	OrderCode string
	Amount    float64
	PaymentID string
}

func (e OrderPaidEvent) EventName() string {
	return EventOrderPaid
}

// OrderUpdatedEvent is fired when an order status or payment state changes.
type OrderUpdatedEvent struct {
	OrderCode    string
	CurrentStage string
	IsPaid       bool
}

func (e OrderUpdatedEvent) EventName() string {
	return EventOrderUpdated
}

// SiteMutatedEvent is fired when administrative configuration or content changes.
type SiteMutatedEvent struct {
	Scope string // "settings", "content", "services", "articles", "blocks", "reviews", "theme"
}

func (e SiteMutatedEvent) EventName() string {
	return EventSiteMutated
}

// ChatMessageEvent is fired when a chat message is posted in a visitor session.
type ChatMessageEvent struct {
	SessionID string
	ID        string
	Sender    string
	Message   string
	CreatedAt string
}

func (e ChatMessageEvent) EventName() string {
	return EventChatMessage
}

package notifications

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"log/slog"
	"net/http"
	"time"

	"sitecraft/internal/data"
	"sitecraft/internal/events"
	"sitecraft/internal/models"
)

var httpClient = &http.Client{
	Timeout: 5 * time.Second,
}

// SetHTTPClient overrides the internal http client (primarily for testing) and returns a cleanup function.
func SetHTTPClient(client *http.Client) func() {
	prev := httpClient
	httpClient = client
	return func() {
		httpClient = prev
	}
}

// Notifier defines the interface for outbound lead notifications.
type Notifier interface {
	NotifyLead(ctx context.Context, settings models.SiteSettings, lead models.Lead) error
}

// TelegramNotifier sends lead messages to Telegram and optionally records delivery logs.
type TelegramNotifier struct {
	Repo *data.Repository
}

func (t *TelegramNotifier) NotifyLead(ctx context.Context, settings models.SiteSettings, lead models.Lead) error {
	if settings.TelegramBotToken == "" || settings.TelegramChatID == "" {
		return nil
	}
	err := sendTelegram(ctx, settings.TelegramBotToken, settings.TelegramChatID, lead)
	if t.Repo != nil {
		status, errMsg := "ok", ""
		if err != nil {
			status, errMsg = "error", err.Error()
		}
		_, _ = t.Repo.RecordNotificationLog(ctx, lead.ID, "telegram", status, errMsg)
	}
	return err
}

// WebhookNotifier dispatches leads to external CRM systems and optionally records delivery logs.
type WebhookNotifier struct {
	Repo *data.Repository
}

func (w *WebhookNotifier) NotifyLead(ctx context.Context, settings models.SiteSettings, lead models.Lead) error {
	if settings.WebhookURL == "" {
		return nil
	}
	err := sendWebhook(ctx, settings.WebhookURL, lead)
	if w.Repo != nil {
		status, errMsg := "ok", ""
		if err != nil {
			status, errMsg = "error", err.Error()
		}
		_, _ = w.Repo.RecordNotificationLog(ctx, lead.ID, "webhook", status, errMsg)
	}
	return err
}

// CompositeNotifier dispatches notifications to multiple notifiers.
type CompositeNotifier struct {
	notifiers []Notifier
}

func NewCompositeNotifier(notifiers ...Notifier) *CompositeNotifier {
	return &CompositeNotifier{notifiers: notifiers}
}

func (c *CompositeNotifier) NotifyLead(ctx context.Context, settings models.SiteSettings, lead models.Lead) error {
	var firstErr error
	for _, n := range c.notifiers {
		if err := n.NotifyLead(ctx, settings, lead); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// RegisterSubscribers attaches notification handlers to the event bus without delivery log persistence.
func RegisterSubscribers(bus events.Bus) {
	RegisterSubscribersWithRepo(bus, nil)
}

// RegisterSubscribersWithRepo attaches notification handlers to the event bus with optional delivery log persistence.
func RegisterSubscribersWithRepo(bus events.Bus, repo *data.Repository) {
	composite := NewCompositeNotifier(
		&TelegramNotifier{Repo: repo},
		&WebhookNotifier{Repo: repo},
	)

	bus.Subscribe(events.EventLeadCreated, func(ctx context.Context, event events.Event) error {
		leadEvent, ok := event.(events.LeadCreatedEvent)
		if !ok {
			return nil
		}
		return composite.NotifyLead(ctx, leadEvent.Settings, leadEvent.Lead)
	})
}

// SendLeadNotification maintains backward compatibility while delegating.
func SendLeadNotification(settings models.SiteSettings, lead models.Lead) {
	events.Default().Publish(context.Background(), events.LeadCreatedEvent{
		Settings: settings,
		Lead:     lead,
	})
}

func sendTelegram(ctx context.Context, token, chatID string, lead models.Lead) error {
	text := fmt.Sprintf(
		"🔔 <b>Новая заявка с сайта!</b>\n\n"+
			"👤 <b>Имя:</b> %s\n"+
			"📞 <b>Телефон:</b> %s\n",
		html.EscapeString(lead.Name), html.EscapeString(lead.Phone),
	)

	if lead.BookingDate != "" && lead.BookingTime != "" {
		text += fmt.Sprintf("🗓 <b>Дата и время:</b> %s в %s\n", html.EscapeString(lead.BookingDate), html.EscapeString(lead.BookingTime))
	}

	if lead.Source != "" && lead.Source != "website" {
		text += fmt.Sprintf("📍 <b>Источник:</b> %s\n", html.EscapeString(lead.Source))
	}

	if len(lead.Payload) > 0 {
		// Отображаем рекламную кампанию (UTM)
		if src, ok := lead.Payload["utm_source"].(string); ok && src != "" {
			cmp, _ := lead.Payload["utm_campaign"].(string)
			if cmp != "" {
				text += fmt.Sprintf("🎯 <b>Реклама:</b> %s (кампания: %s)\n", html.EscapeString(src), html.EscapeString(cmp))
			} else {
				text += fmt.Sprintf("🎯 <b>Реклама:</b> %s\n", html.EscapeString(src))
			}
		}

		// Отображаем расчет квиза, если есть
		if qMap, ok := lead.Payload["quiz_summary"].(map[string]interface{}); ok {
			if est, ok := qMap["estimated_price"]; ok {
				pref, _ := qMap["preferred_contact"].(string)
				text += fmt.Sprintf("💡 <b>Расчет квиза:</b> %s ₽ (контакт: %s)\n", html.EscapeString(fmt.Sprintf("%v", est)), html.EscapeString(pref))
			}
		}

		// Отображаем вариант серверного A/B сплит-теста
		if ab, ok := lead.Payload["ab_variant"].(string); ok && ab != "" {
			text += fmt.Sprintf("🧪 <b>A/B тест:</b> Вариант %s\n", html.EscapeString(ab))
		}

		for k, v := range lead.Payload {
			if k == "utm" || k == "utm_source" || k == "utm_campaign" || k == "quiz_summary" || k == "ab_variant" {
				continue
			}
			if strVal := fmt.Sprintf("%v", v); strVal != "" {
				text += fmt.Sprintf("📝 <b>%s:</b> %s\n", html.EscapeString(k), html.EscapeString(strVal))
			}
		}
	}

	bodyData := map[string]interface{}{
		"chat_id":    chatID,
		"text":       text,
		"parse_mode": "HTML",
	}

	return sendTelegramMessageWithError(ctx, token, bodyData)
}

// SendTelegramMessage dispatches generic telegram bot payloads.
func SendTelegramMessage(token string, bodyData map[string]interface{}) {
	_ = sendTelegramMessageWithError(context.Background(), token, bodyData)
}

func sendTelegramMessageWithError(parentCtx context.Context, token string, bodyData map[string]interface{}) error {
	apiURL := fmt.Sprintf("https://api.telegram.org/bot%s/sendMessage", token)
	payloadBytes, err := json.Marshal(bodyData)
	if err != nil {
		slog.Error("Failed to encode TG payload", "error", err)
		return fmt.Errorf("encode telegram payload: %w", err)
	}

	if parentCtx == nil {
		parentCtx = context.Background()
	}
	ctx, cancel := context.WithTimeout(parentCtx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, apiURL, bytes.NewReader(payloadBytes))
	if err != nil {
		slog.Error("Failed to create TG request", "error", err)
		return fmt.Errorf("create telegram request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := httpClient.Do(req)
	if err != nil {
		slog.Error("Failed to send Telegram alert", "error", err)
		return fmt.Errorf("send telegram alert: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		slog.Warn("Telegram API responded with error status", "status", resp.StatusCode)
		return fmt.Errorf("telegram API status %d", resp.StatusCode)
	}
	return nil
}

func sendWebhook(parentCtx context.Context, webhookURL string, lead models.Lead) error {
	payloadBytes, err := json.Marshal(lead)
	if err != nil {
		slog.Error("Failed to encode webhook payload", "error", err)
		return fmt.Errorf("encode webhook payload: %w", err)
	}

	if parentCtx == nil {
		parentCtx = context.Background()
	}
	ctx, cancel := context.WithTimeout(parentCtx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, webhookURL, bytes.NewReader(payloadBytes))
	if err != nil {
		slog.Error("Failed to create webhook request", "error", err)
		return fmt.Errorf("create webhook request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "SiteCraft-Notifier/1.0")

	resp, err := httpClient.Do(req)
	if err != nil {
		slog.Error("Failed to dispatch webhook", "error", err)
		return fmt.Errorf("dispatch webhook: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		slog.Warn("Webhook responded with error status", "status", resp.StatusCode)
		return fmt.Errorf("webhook status %d", resp.StatusCode)
	}
	return nil
}

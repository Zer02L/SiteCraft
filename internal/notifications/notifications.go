package notifications

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"

	"sitecraft/internal/data"
	"sitecraft/internal/events"
	"sitecraft/internal/models"
)

var blockedWebhookPrefixes = func() []netip.Prefix {
	cidrs := []string{
		"0.0.0.0/8",
		"10.0.0.0/8",
		"100.64.0.0/10",
		"127.0.0.0/8",
		"169.254.0.0/16",
		"172.16.0.0/12",
		"192.168.0.0/16",
		"240.0.0.0/4",
		"::/128",
		"::1/128",
		"fc00::/7",
		"fe80::/10",
		"ff00::/8",
	}
	out := make([]netip.Prefix, 0, len(cidrs))
	for _, c := range cidrs {
		out = append(out, netip.MustParsePrefix(c))
	}
	return out
}()

func isBlockedWebhookIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return true
	}
	addr = addr.Unmap()
	if addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || addr.IsMulticast() || addr.IsUnspecified() {
		return true
	}
	for _, p := range blockedWebhookPrefixes {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

func validateWebhookURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return fmt.Errorf("invalid webhook URL: %w", err)
	}
	if !strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https") {
		return fmt.Errorf("unsupported webhook URL scheme: %s", u.Scheme)
	}
	host := strings.TrimSpace(u.Hostname())
	if host == "" {
		return errors.New("webhook URL host is empty")
	}
	if ip := net.ParseIP(host); ip != nil && isBlockedWebhookIP(ip) {
		return fmt.Errorf("webhook URL target IP %s is blocked", ip.String())
	}
	return nil
}

func newSafeHTTPClient() *http.Client {
	dialer := &net.Dialer{Timeout: 3 * time.Second, KeepAlive: 30 * time.Second}
	tr := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			if len(ips) == 0 {
				return nil, fmt.Errorf("no IP addresses resolved for %s", host)
			}
			for _, ipAddr := range ips {
				if isBlockedWebhookIP(ipAddr.IP) {
					return nil, fmt.Errorf("outbound request to blocked IP %s rejected", ipAddr.IP.String())
				}
			}
			var lastErr error
			for _, ipAddr := range ips {
				conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ipAddr.IP.String(), port))
				if dialErr == nil {
					return conn, nil
				}
				lastErr = dialErr
			}
			return nil, lastErr
		},
	}
	return &http.Client{
		Timeout:   5 * time.Second,
		Transport: tr,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

var (
	httpClientMu sync.RWMutex
	httpClient   = newSafeHTTPClient()
)

func getHTTPClient() *http.Client {
	httpClientMu.RLock()
	defer httpClientMu.RUnlock()
	return httpClient
}

// SetHTTPClient overrides the internal http client (primarily for testing) and returns a cleanup function.
func SetHTTPClient(client *http.Client) func() {
	httpClientMu.Lock()
	prev := httpClient
	httpClient = client
	httpClientMu.Unlock()
	return func() {
		httpClientMu.Lock()
		httpClient = prev
		httpClientMu.Unlock()
	}
}

func redactSecretInError(err error, secret string) error {
	if err == nil || secret == "" {
		return err
	}
	msg := err.Error()
	msg = strings.ReplaceAll(msg, secret, "[REDACTED]")
	if escaped := url.QueryEscape(secret); escaped != secret {
		msg = strings.ReplaceAll(msg, escaped, "[REDACTED]")
	}
	return errors.New(msg)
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
		safeErr := redactSecretInError(err, token)
		slog.Error("Failed to create TG request", "error", safeErr)
		return fmt.Errorf("create telegram request: %w", safeErr)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := getHTTPClient().Do(req)
	if err != nil {
		safeErr := redactSecretInError(err, token)
		slog.Error("Failed to send Telegram alert", "error", safeErr)
		return fmt.Errorf("send telegram alert: %w", safeErr)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		slog.Warn("Telegram API responded with error status", "status", resp.StatusCode)
		return fmt.Errorf("telegram API status %d", resp.StatusCode)
	}
	return nil
}

func sendWebhook(parentCtx context.Context, webhookURL string, lead models.Lead) error {
	if err := validateWebhookURL(webhookURL); err != nil {
		slog.Warn("Rejected unsafe webhook URL", "error", err)
		return err
	}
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

	resp, err := getHTTPClient().Do(req)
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

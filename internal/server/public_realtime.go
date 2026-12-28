package server

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"sitecraft/internal/db"
	"sitecraft/internal/events"
	"sitecraft/ui/components"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

func (s *Server) prepareSSE(w http.ResponseWriter) (http.Flusher, *time.Ticker, bool) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "Streaming unsupported", http.StatusInternalServerError)
		return nil, nil, false
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	keepalive := s.sseKeepaliveInterval
	if keepalive <= 0 {
		keepalive = 25 * time.Second
	}
	return flusher, time.NewTicker(keepalive), true
}

const chatSessionCookieName = "sitecraft_chat_sid"

func isValidChatSessionID(id string) bool {
	if len(id) < 16 || len(id) > 128 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

func (s *Server) resolveChatSessionID(w http.ResponseWriter, r *http.Request, createIfMissing bool) string {
	if c, err := r.Cookie(chatSessionCookieName); err == nil && c != nil && isValidChatSessionID(c.Value) {
		return c.Value
	}
	if !createIfMissing {
		return ""
	}
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return ""
	}
	sid := "cs_" + base64.RawURLEncoding.EncodeToString(raw[:])
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // G124: Secure set dynamically when HTTPS is active
		Name:     chatSessionCookieName,
		Value:    sid,
		Path:     "/",
		MaxAge:   30 * 24 * 3600,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   isHTTPS(r),
	})
	return sid
}

// HandleChatHistory returns message history strictly for the caller's HttpOnly chat session cookie.
func (s *Server) HandleChatHistory(w http.ResponseWriter, r *http.Request) {
	sessionID := s.resolveChatSessionID(w, r, false)
	if sessionID == "" {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte("[]"))
		return
	}
	messages, _ := s.Queries.ListChatMessagesBySession(r.Context(), sessionID)
	if messages == nil {
		messages = []db.ChatMessage{}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(messages)
}

func formatChatBubbleHTML(sender, msg string) string {
	alignClass := "justify-end"
	bubbleClass := "bg-accent text-surface"
	if sender != "visitor" {
		alignClass = "justify-start"
		bubbleClass = "bg-surface-muted text-content border border-content/10"
	}
	escaped := html.EscapeString(msg)
	escaped = strings.ReplaceAll(escaped, "\r\n", "<br/>")
	escaped = strings.ReplaceAll(escaped, "\r", "<br/>")
	escaped = strings.ReplaceAll(escaped, "\n", "<br/>")
	return fmt.Sprintf(
		`<div class="flex %s"><div class="max-w-[85%%] px-3 py-2 rounded-xl text-xs %s">%s</div></div>`,
		alignClass, bubbleClass, escaped,
	)
}

// HandleChatMessageSend saves visitor chat message under the caller's HttpOnly cookie session
// and broadcasts it to active SSE subscribers.
func (s *Server) HandleChatMessageSend(w http.ResponseWriter, r *http.Request) {
	if !parseFormSafe(w, r) {
		return
	}
	sessionID := s.resolveChatSessionID(w, r, true)
	msg := strings.TrimSpace(r.FormValue("message"))

	if sessionID == "" || msg == "" || utf8.RuneCountInString(msg) > 2000 {
		http.Error(w, "Invalid chat message", http.StatusUnprocessableEntity)
		return
	}

	created, err := s.Queries.CreateChatMessage(r.Context(), db.CreateChatMessageParams{
		ID:        uuid.New().String(),
		SessionID: sessionID,
		Sender:    "visitor",
		Message:   msg,
		TgMsgID:   0,
	})
	if err != nil {
		slog.Error("failed to persist chat message", "error", err)
		http.Error(w, "Failed to save chat message", http.StatusInternalServerError)
		return
	}

	if s.EventBus != nil {
		s.EventBus.Publish(r.Context(), events.ChatMessageEvent{
			SessionID: sessionID,
			ID:        created.ID,
			Sender:    created.Sender,
			Message:   created.Message,
			CreatedAt: created.CreatedAt,
		})
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(formatChatBubbleHTML(created.Sender, created.Message)))
}

// HandleChatSSE streams real-time chat messages strictly for the caller's HttpOnly chat session cookie.
func (s *Server) HandleChatSSE(w http.ResponseWriter, r *http.Request) {
	sessionID := s.resolveChatSessionID(w, r, true)
	if sessionID == "" {
		http.Error(w, "Failed to initialize chat session", http.StatusInternalServerError)
		return
	}

	flusher, ticker, ok := s.prepareSSE(w)
	if !ok {
		return
	}
	defer ticker.Stop()

	msgCh := make(chan events.ChatMessageEvent, 16)
	if s.EventBus != nil {
		unsub := s.EventBus.SubscribeCancelable(events.EventChatMessage, func(_ context.Context, ev events.Event) error {
			chatEv, ok := ev.(events.ChatMessageEvent)
			if !ok || chatEv.SessionID != sessionID {
				return nil
			}
			select {
			case msgCh <- chatEv:
			default:
			}
			return nil
		})
		defer unsub()
	}

	_, _ = fmt.Fprintf(w, "event: ping\ndata: connected\n\n")
	flusher.Flush()

	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case chatEv := <-msgCh:
			_, _ = fmt.Fprintf(w, "event: chat-message\ndata: %s\n\n", formatChatBubbleHTML(chatEv.Sender, chatEv.Message))
			flusher.Flush()
		case <-ticker.C:
			_, _ = fmt.Fprintf(w, ": keepalive\n\n")
			flusher.Flush()
		}
	}
}

// HandleTrackStatusPartial renders order status partial for tracker.
func (s *Server) HandleTrackStatusPartial(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	code := chi.URLParam(r, "code")
	order, err := s.Queries.GetOrderByCode(ctx, code)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err != nil {
		_ = components.TrackStatusPartial(code, "", false).Render(ctx, w)
		return
	}

	_ = components.TrackStatusPartial(order.OrderCode, order.CurrentStage, true).Render(ctx, w)
}

// HandleTrackSSE streams order stage and payment updates via SSE using EventBus subscriptions and keepalive heartbeats.
func (s *Server) HandleTrackSSE(w http.ResponseWriter, r *http.Request) {
	code := strings.TrimSpace(chi.URLParam(r, "code"))
	if code == "" {
		http.Error(w, "order code is required", http.StatusBadRequest)
		return
	}

	flusher, ticker, ok := s.prepareSSE(w)
	if !ok {
		return
	}
	defer ticker.Stop()

	type orderUpdatePayload struct {
		OrderCode    string `json:"order_code"`
		CurrentStage string `json:"current_stage,omitempty"`
		IsPaid       bool   `json:"is_paid"`
		PaymentID    string `json:"payment_id,omitempty"`
	}

	updCh := make(chan orderUpdatePayload, 16)
	if s.EventBus != nil {
		unsubUpd := s.EventBus.SubscribeCancelable(events.EventOrderUpdated, func(_ context.Context, ev events.Event) error {
			upd, ok := ev.(events.OrderUpdatedEvent)
			if !ok || !strings.EqualFold(upd.OrderCode, code) {
				return nil
			}
			select {
			case updCh <- orderUpdatePayload{
				OrderCode:    upd.OrderCode,
				CurrentStage: upd.CurrentStage,
				IsPaid:       upd.IsPaid,
			}:
			default:
			}
			return nil
		})
		defer unsubUpd()

		unsubPaid := s.EventBus.SubscribeCancelable(events.EventOrderPaid, func(_ context.Context, ev events.Event) error {
			paid, ok := ev.(events.OrderPaidEvent)
			if !ok || !strings.EqualFold(paid.OrderCode, code) {
				return nil
			}
			select {
			case updCh <- orderUpdatePayload{
				OrderCode: paid.OrderCode,
				IsPaid:    true,
				PaymentID: paid.PaymentID,
			}:
			default:
			}
			return nil
		})
		defer unsubPaid()
	}

	_, _ = fmt.Fprintf(w, "event: ping\ndata: tracking connected\n\n")
	if order, err := s.Queries.GetOrderByCode(r.Context(), code); err == nil {
		if raw, err := json.Marshal(orderUpdatePayload{
			OrderCode:    order.OrderCode,
			CurrentStage: order.CurrentStage,
			IsPaid:       order.IsPaid == 1,
		}); err == nil {
			_, _ = fmt.Fprintf(w, "event: status\ndata: %s\n\n", raw)
		}
	}
	flusher.Flush()

	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case payload := <-updCh:
			if raw, err := json.Marshal(payload); err == nil {
				_, _ = fmt.Fprintf(w, "event: order-update\ndata: %s\n\n", raw)
				flusher.Flush()
			}
		case <-ticker.C:
			_, _ = fmt.Fprintf(w, ": keepalive\n\n")
			flusher.Flush()
		}
	}
}

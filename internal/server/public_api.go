package server

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"log/slog"
	"net/http"
	"net/mail"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"sitecraft/internal/db"
	"sitecraft/internal/events"
	"sitecraft/internal/i18n"
	"sitecraft/internal/models"
	"sitecraft/internal/notifications"
	"sitecraft/internal/secrets"
	"sitecraft/ui/components"
	"sitecraft/ui/sections"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

// HandleMapFrame serves lazy-loaded map iframe fragment.
func (s *Server) HandleMapFrame(w http.ResponseWriter, r *http.Request) {
	content, _ := s.Repo.GetSiteContent(r.Context())
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = sections.MapFrame(content.MapIframe, "Интерактивная карта — "+content.HeroTitle).Render(r.Context(), w)
}

// HandleSlots returns booked slots JSON.
func (s *Server) HandleSlots(w http.ResponseWriter, r *http.Request) {
	resID := strings.TrimSpace(r.URL.Query().Get("resource_id"))
	slots, _ := s.Repo.GetBookedSlots(r.Context(), resID)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(slots)
}

// HandleResources returns specialists JSON.
func (s *Server) HandleResources(w http.ResponseWriter, r *http.Request) {
	res, _ := s.Repo.GetResources(r.Context())
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(res)
}

// HandleBranches returns branches JSON.
func (s *Server) HandleBranches(w http.ResponseWriter, r *http.Request) {
	branches, _ := s.Repo.GetBranches(r.Context())
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(branches)
}

func depersonalizeFirstName(fullName string) string {
	fields := strings.Fields(strings.TrimSpace(fullName))
	if len(fields) == 0 {
		return "Клиент"
	}
	return fields[0]
}

func parseActivityTime(raw string) time.Time {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}
	}
	if t := models.ParsePublishDate(raw); !t.IsZero() {
		return t
	}
	if t, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		return t
	}
	return time.Time{}
}

func formatRelativeTimeRU(ts, now time.Time) string {
	if ts.IsZero() {
		return "недавно"
	}
	diff := now.Sub(ts)
	if diff < 0 {
		diff = 0
	}
	switch {
	case diff < time.Minute:
		return "только что"
	case diff < time.Hour:
		return fmt.Sprintf("%d мин назад", int(diff.Minutes()))
	case diff < 24*time.Hour:
		return fmt.Sprintf("%d ч назад", int(diff.Hours()))
	case diff < 48*time.Hour:
		return "вчера"
	default:
		return fmt.Sprintf("%d дн. назад", int(diff.Hours()/24))
	}
}

// HandleRecentActivity returns depersonalized real leads and orders cached in memory for FOMO toast.
func (s *Server) HandleRecentActivity(w http.ResponseWriter, r *http.Request) {
	if cached, ok := s.Repo.Cache().GetRecentActivity(); ok {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(cached)
		return
	}

	ctx := r.Context()
	now := time.Now()

	var defaultCity string
	if branches, err := s.Repo.GetBranches(ctx); err == nil {
		for _, br := range branches {
			if br.IsMain && strings.TrimSpace(br.City) != "" {
				defaultCity = strings.TrimSpace(br.City)
				break
			}
			if defaultCity == "" && strings.TrimSpace(br.City) != "" {
				defaultCity = strings.TrimSpace(br.City)
			}
		}
	}

	type activityCandidate struct {
		ts   time.Time
		item models.RecentActivityItem
	}
	var candidates []activityCandidate

	if orders, err := s.Queries.ListOrders(ctx); err == nil {
		for _, o := range orders {
			ts := parseActivityTime(o.CreatedAt)
			action := "оформил(а) заказ"
			if title := strings.TrimSpace(o.ItemTitle); title != "" {
				runes := []rune(title)
				if len(runes) > 48 {
					title = string(runes[:45]) + "..."
				}
				action = "оформил(а) заказ: " + title
			}
			candidates = append(candidates, activityCandidate{
				ts: ts,
				item: models.RecentActivityItem{
					Name:    depersonalizeFirstName(o.ClientName),
					City:    defaultCity,
					Action:  action,
					TimeAgo: formatRelativeTimeRU(ts, now),
					Icon:    "order",
				},
			})
		}
	}

	if leads, err := s.Repo.GetLeads(ctx); err == nil {
		for _, l := range leads {
			ts := parseActivityTime(l.Created)
			action := "оставил(а) заявку"
			icon := "lead"
			if strings.TrimSpace(l.BookingDate) != "" {
				action = "записался(ась) на прием"
				icon = "booking"
			}
			candidates = append(candidates, activityCandidate{
				ts: ts,
				item: models.RecentActivityItem{
					Name:    depersonalizeFirstName(l.Name),
					City:    defaultCity,
					Action:  action,
					TimeAgo: formatRelativeTimeRU(ts, now),
					Icon:    icon,
				},
			})
		}
	}

	sort.SliceStable(candidates, func(i, j int) bool {
		return candidates[i].ts.After(candidates[j].ts)
	})

	const maxItems = 10
	if len(candidates) > maxItems {
		candidates = candidates[:maxItems]
	}

	items := make([]models.RecentActivityItem, len(candidates))
	for i, c := range candidates {
		items[i] = c.item
	}
	if len(items) > 0 {
		s.Repo.Cache().SetRecentActivity(items, 2*time.Minute)
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(items)
}

func safeLocalRedirectTarget(rawReferer, requestHost string) string {
	ref := strings.TrimSpace(rawReferer)
	if ref == "" || strings.ContainsAny(ref, "\r\n\x00\\") {
		return "/"
	}
	u, err := url.Parse(ref)
	if err != nil {
		return "/"
	}
	if u.Scheme != "" || u.Host != "" {
		if (!strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https")) ||
			requestHost == "" || !strings.EqualFold(u.Host, requestHost) {
			return "/"
		}
	}
	target := u.Path
	if target == "" {
		target = "/"
	}
	if !strings.HasPrefix(target, "/") || strings.HasPrefix(target, "//") || strings.HasPrefix(target, "/\\") {
		return "/"
	}
	if u.RawQuery != "" {
		target += "?" + u.RawQuery
	}
	return target
}

func isHoneypotFilled(r *http.Request) bool {
	return strings.TrimSpace(r.FormValue("company_website_url")) != "" ||
		strings.TrimSpace(r.FormValue("website_company_url")) != ""
}

// HandleSetLang handles language switch and cookie persistence.
func (s *Server) HandleSetLang(w http.ResponseWriter, r *http.Request) {
	code := chi.URLParam(r, "code")
	normalized := i18n.Normalize(code)
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // G124: non-sensitive UI locale cookie; Secure set when TLS active
		Name:     i18n.CookieName,
		Value:    normalized,
		Path:     "/",
		MaxAge:   365 * 24 * 3600,
		SameSite: http.SameSiteLaxMode,
		Secure:   r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https"),
		HttpOnly: false,
	})
	target := safeLocalRedirectTarget(r.Header.Get("Referer"), r.Host)
	http.Redirect(w, r, target, http.StatusSeeOther) //nolint:gosec // G710: target validated by safeLocalRedirectTarget
}

func buildLeadAttributionPayload(r *http.Request, rawQuiz string) map[string]interface{} {
	ctx := r.Context()
	payload := make(map[string]interface{})
	utm := GetUTMData(ctx)
	if utm.Source != "" {
		payload["utm_source"] = utm.Source
	}
	if utm.Medium != "" {
		payload["utm_medium"] = utm.Medium
	}
	if utm.Campaign != "" {
		payload["utm_campaign"] = utm.Campaign
	}
	if utm.Content != "" {
		payload["utm_content"] = utm.Content
	}
	if utm.Term != "" {
		payload["utm_term"] = utm.Term
	}
	if utm.Yclid != "" {
		payload["yclid"] = utm.Yclid
	}
	if utm.Gclid != "" {
		payload["gclid"] = utm.Gclid
	}
	// /api/* skips HTTPABTestingMiddleware (to avoid Set-Cookie), so read any existing variant cookie here.
	ab := GetABVariant(ctx)
	if ab == "A" {
		if c, err := r.Cookie(ABCookieName); err == nil && c != nil && (c.Value == "A" || c.Value == "B") {
			ab = c.Value
		}
	}
	payload["ab_variant"] = ab

	if trimmed := strings.TrimSpace(rawQuiz); trimmed != "" && len(trimmed) <= 4096 {
		var quizData map[string]interface{}
		if err := json.Unmarshal([]byte(trimmed), &quizData); err == nil && len(quizData) > 0 {
			payload["quiz_summary"] = quizData
		}
	}
	return payload
}

// HandleCreateLead creates a new lead and emits event.
func (s *Server) HandleCreateLead(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !parseFormSafe(w, r) {
		return
	}
	if isHoneypotFilled(r) {
		slog.Warn("honeypot triggered on lead form", "ip", extractClientIP(r))
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = components.LeadSuccessPartial("", "").Render(ctx, w)
		return
	}

	settings, _ := s.Repo.GetSiteSettings(ctx)
	if !s.verifyTurnstile(ctx, settings, r) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_ = components.FormFeedback(components.FeedbackError, "Подтвердите, что вы не робот (проверка Turnstile не пройдена).").Render(ctx, w)
		return
	}

	name := strings.TrimSpace(r.FormValue("name"))
	phone := strings.TrimSpace(r.FormValue("phone"))
	email := strings.TrimSpace(r.FormValue("email"))
	source := strings.TrimSpace(r.FormValue("source"))
	date := strings.TrimSpace(r.FormValue("booking_date"))
	slot := strings.TrimSpace(r.FormValue("booking_time"))
	resourceID := strings.TrimSpace(r.FormValue("resource_id"))

	if utf8.RuneCountInString(name) < 2 || utf8.RuneCountInString(name) > 120 ||
		utf8.RuneCountInString(phone) < 6 || utf8.RuneCountInString(phone) > 40 {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_ = components.FormFeedback(components.FeedbackError, "Пожалуйста, укажите корректное имя (2–120 символов) и телефон для связи.").Render(ctx, w)
		return
	}
	if email != "" {
		if utf8.RuneCountInString(email) > 150 {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusUnprocessableEntity)
			_ = components.FormFeedback(components.FeedbackError, "Некорректная длина email.").Render(ctx, w)
			return
		}
		if _, err := mail.ParseAddress(email); err != nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusUnprocessableEntity)
			_ = components.FormFeedback(components.FeedbackError, "Укажите корректный email.").Render(ctx, w)
			return
		}
	}
	if utf8.RuneCountInString(source) > 200 ||
		utf8.RuneCountInString(date) > 32 ||
		utf8.RuneCountInString(slot) > 32 ||
		utf8.RuneCountInString(resourceID) > 64 {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_ = components.FormFeedback(components.FeedbackError, "Превышена допустимая длина полей формы.").Render(ctx, w)
		return
	}

	lead := models.Lead{
		Name:        name,
		Phone:       phone,
		Email:       email,
		Source:      source,
		BookingDate: date,
		BookingTime: slot,
		ResourceID:  resourceID,
		Status:      "новая",
		Payload:     buildLeadAttributionPayload(r, r.FormValue("quiz_payload")),
	}

	var created models.Lead
	if date != "" && slot != "" {
		tx, txErr := s.DB.BeginTx(ctx, nil)
		if txErr != nil {
			slog.Error("failed to begin booking transaction", "error", txErr)
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusInternalServerError)
			_ = components.FormFeedback(components.FeedbackError, "Ошибка сохранения заявки. Повторите попытку.").Render(ctx, w)
			return
		}
		defer func() { _ = tx.Rollback() }()
		qtx := s.Queries.WithTxAware(tx)

		bookedCount, countErr := qtx.CountBookedSlot(ctx, db.CountBookedSlotParams{
			BookingDate: date,
			BookingTime: slot,
			Column3:     resourceID,
			ResourceID:  resourceID,
			Status:      "отменена",
		})
		if countErr != nil {
			slog.Error("failed to check booked slot", "error", countErr)
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusInternalServerError)
			_ = components.FormFeedback(components.FeedbackError, "Ошибка проверки свободного времени.").Render(ctx, w)
			return
		}
		if bookedCount > 0 {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusConflict)
			_ = components.FormFeedback(components.FeedbackError, "Выбранное время уже занято. Пожалуйста, выберите другой слот.").Render(ctx, w)
			return
		}

		payloadBytes, _ := json.Marshal(lead.Payload)
		if len(payloadBytes) == 0 {
			payloadBytes = []byte("{}")
		}
		row, insErr := qtx.CreateLead(ctx, db.CreateLeadParams{
			ID:          uuid.New().String(),
			Name:        lead.Name,
			Phone:       lead.Phone,
			Email:       lead.Email,
			Source:      lead.Source,
			BookingDate: lead.BookingDate,
			BookingTime: lead.BookingTime,
			ResourceID:  lead.ResourceID,
			Status:      lead.Status,
			Payload:     string(payloadBytes),
		})
		if insErr != nil {
			slog.Error("failed to create booking lead", "error", insErr)
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusInternalServerError)
			_ = components.FormFeedback(components.FeedbackError, "Ошибка сохранения заявки. Повторите попытку.").Render(ctx, w)
			return
		}
		if commitErr := tx.Commit(); commitErr != nil {
			slog.Error("failed to commit booking lead", "error", commitErr)
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusInternalServerError)
			_ = components.FormFeedback(components.FeedbackError, "Ошибка сохранения заявки. Повторите попытку.").Render(ctx, w)
			return
		}
		created = lead
		created.ID = row.ID
		created.Created = row.CreatedAt
	} else {
		var err error
		created, err = s.Repo.CreateLead(ctx, lead)
		if err != nil {
			slog.Error("failed to create lead", "error", err)
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusInternalServerError)
			_ = components.FormFeedback(components.FeedbackError, "Ошибка сохранения заявки. Повторите попытку.").Render(ctx, w)
			return
		}
	}

	// Publish lead event
	s.Repo.Cache().InvalidateRecentActivity()
	if s.EventBus != nil {
		s.EventBus.Publish(ctx, events.LeadCreatedEvent{
			Settings: settings,
			Lead:     created,
		})
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = components.LeadSuccessPartial(created.Name, created.Phone).Render(ctx, w)
}

// HandleApplyVacancy processes HR job application.
func (s *Server) HandleApplyVacancy(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !parseFormSafe(w, r) {
		return
	}
	if isHoneypotFilled(r) {
		slog.Warn("honeypot triggered on vacancy form", "ip", extractClientIP(r))
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = components.FormFeedback(components.FeedbackSuccess, "Спасибо за отклик! Наш HR-отдел свяжется с вами.").Render(ctx, w)
		return
	}

	settings, _ := s.Repo.GetSiteSettings(ctx)
	if !s.verifyTurnstile(ctx, settings, r) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_ = components.FormFeedback(components.FeedbackError, "Подтвердите, что вы не робот (проверка Turnstile не пройдена).").Render(ctx, w)
		return
	}

	name := strings.TrimSpace(r.FormValue("name"))
	phone := strings.TrimSpace(r.FormValue("phone"))
	position := strings.TrimSpace(r.FormValue("position"))
	if position == "" {
		position = strings.TrimSpace(r.FormValue("vacancy_title"))
	}
	resumeLink := strings.TrimSpace(r.FormValue("resume_link"))

	if utf8.RuneCountInString(name) < 2 || utf8.RuneCountInString(name) > 120 ||
		utf8.RuneCountInString(phone) < 6 || utf8.RuneCountInString(phone) > 40 ||
		utf8.RuneCountInString(position) > 150 || utf8.RuneCountInString(resumeLink) > 300 {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_ = components.FormFeedback(components.FeedbackError, "Проверьте корректность имени, телефона и длины полей отклика.").Render(ctx, w)
		return
	}
	if resumeLink != "" {
		if u, err := url.Parse(resumeLink); err != nil || (u.Scheme != "" && !strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https")) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusUnprocessableEntity)
			_ = components.FormFeedback(components.FeedbackError, "Некорректная ссылка на резюме.").Render(ctx, w)
			return
		}
	}

	source := "Отклик на вакансию: " + position
	if resumeLink != "" {
		source += " (" + resumeLink + ")"
	}
	lead := models.Lead{
		Name:    name,
		Phone:   phone,
		Source:  source,
		Status:  "новая",
		Payload: buildLeadAttributionPayload(r, ""),
	}
	created, err := s.Repo.CreateLead(ctx, lead)
	if err != nil {
		slog.Error("failed to save vacancy application", "error", err)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusInternalServerError)
		_ = components.FormFeedback(components.FeedbackError, "Ошибка сохранения отклика.").Render(ctx, w)
		return
	}

	s.Repo.Cache().InvalidateRecentActivity()
	if s.EventBus != nil {
		settings, _ := s.Repo.GetSiteSettings(ctx)
		s.EventBus.Publish(ctx, events.LeadCreatedEvent{
			Settings: settings,
			Lead:     created,
		})
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = components.FormFeedback(components.FeedbackSuccess, "Спасибо за отклик! Наш HR-отдел свяжется с вами.").Render(ctx, w)
}

// HandleSubmitReview creates a new customer review in pending moderation state (IsPublished: 0).
func (s *Server) HandleSubmitReview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !parseFormSafe(w, r) {
		return
	}
	if isHoneypotFilled(r) {
		slog.Warn("honeypot triggered on review form", "ip", extractClientIP(r))
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = components.FormFeedback(components.FeedbackSuccess, "Спасибо за ваш отзыв! Он отправлен на модерацию.").Render(ctx, w)
		return
	}

	settings, _ := s.Repo.GetSiteSettings(ctx)
	if !s.verifyTurnstile(ctx, settings, r) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_ = components.FormFeedback(components.FeedbackError, "Подтвердите, что вы не робот (проверка Turnstile не пройдена).").Render(ctx, w)
		return
	}

	name := strings.TrimSpace(r.FormValue("author_name"))
	comment := strings.TrimSpace(r.FormValue("comment"))
	orderID := strings.TrimSpace(r.FormValue("order_id"))
	if orderID == "" {
		orderID = strings.TrimSpace(r.FormValue("order_code"))
	}

	rating := 5
	if rawRating := strings.TrimSpace(r.FormValue("rating")); rawRating != "" {
		parsed, err := strconv.Atoi(rawRating)
		if err != nil || parsed < 1 || parsed > 5 {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusUnprocessableEntity)
			_ = components.FormFeedback(components.FeedbackError, "Укажите оценку от 1 до 5 звёзд.").Render(ctx, w)
			return
		}
		rating = parsed
	}

	if utf8.RuneCountInString(name) < 2 || utf8.RuneCountInString(name) > 100 ||
		utf8.RuneCountInString(comment) < 5 || utf8.RuneCountInString(comment) > 2000 ||
		utf8.RuneCountInString(orderID) > 100 {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_ = components.FormFeedback(components.FeedbackError, "Заполните имя (2–100 символов) и текст отзыва (5–2000 символов).").Render(ctx, w)
		return
	}

	if _, err := s.Queries.CreateReview(ctx, db.CreateReviewParams{
		ID:          uuid.New().String(),
		AuthorName:  name,
		Rating:      int64(rating),
		Comment:     comment,
		OrderID:     orderID,
		Photo:       "",
		IsPublished: 0,
		Source:      "site",
	}); err != nil {
		slog.Error("failed to save review", "error", err)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusInternalServerError)
		_ = components.FormFeedback(components.FeedbackError, "Ошибка сохранения отзыва. Повторите попытку.").Render(ctx, w)
		return
	}
	s.publishSiteMutated(ctx, "reviews")

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = components.FormFeedback(components.FeedbackSuccess, "Спасибо за ваш отзыв! Он отправлен на модерацию и появится на сайте после проверки.").Render(ctx, w)
}

// HandleDownloadICS generates an RFC 5545 calendar invite file.
func (s *Server) HandleDownloadICS(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()
	dateStr := strings.TrimSpace(q.Get("date"))
	timeStr := strings.TrimSpace(q.Get("time"))
	summary := strings.TrimSpace(q.Get("summary"))
	if summary == "" {
		summary = strings.TrimSpace(q.Get("title"))
	}
	desc := strings.TrimSpace(q.Get("description"))
	leadID := strings.TrimSpace(q.Get("lead_id"))

	if leadID != "" {
		if lead, err := s.Queries.GetLeadByID(ctx, leadID); err == nil {
			if dateStr == "" {
				dateStr = strings.TrimSpace(lead.BookingDate)
			}
			if timeStr == "" {
				timeStr = strings.TrimSpace(lead.BookingTime)
			}
			if summary == "" && lead.Name != "" {
				summary = "Запись на прием — " + lead.Name
			}
			if desc == "" && lead.Source != "" {
				desc = lead.Source
			}
		}
	}

	settings, _ := s.Repo.GetSiteSettings(ctx)
	content, _ := s.Repo.GetSiteContent(ctx)
	if summary == "" {
		if settings.SiteName != "" {
			summary = "Запись на прием — " + settings.SiteName
		} else {
			summary = "Запись на прием"
		}
	}
	if desc == "" {
		desc = "Консультация специалиста"
	}

	var startTime time.Time
	if dateStr != "" {
		if timeStr == "" {
			timeStr = "10:00"
		}
		if parsed, err := time.ParseInLocation("2006-01-02 15:04", dateStr+" "+timeStr, time.Local); err == nil {
			startTime = parsed
		}
	}
	if startTime.IsZero() {
		startTime = time.Now().Add(24 * time.Hour).Truncate(time.Hour)
	}

	durationMin := 60
	if rawDur := strings.TrimSpace(q.Get("duration")); rawDur != "" {
		if d, err := strconv.Atoi(rawDur); err == nil && d >= 15 && d <= 480 {
			durationMin = d
		}
	}

	uid := ""
	if leadID != "" {
		uid = "lead-" + leadID + "@sitecraft.local"
	}

	ics := notifications.GenerateICS(notifications.CalendarEvent{
		UID:         uid,
		Summary:     summary,
		Description: desc,
		Location:    content.Address,
		StartTime:   startTime,
		EndTime:     startTime.Add(time.Duration(durationMin) * time.Minute),
		Timestamp:   time.Now().UTC(),
	})

	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="appointment.ics"`)
	_, _ = w.Write([]byte(ics))
}

// BuildBookingActionURL generates an HMAC-signed link for booking cancel/confirm actions.
func (s *Server) BuildBookingActionURL(baseURL, leadID, action string, ttl time.Duration) (string, error) {
	if leadID == "" || (action != "cancel" && action != "confirm") {
		return "", fmt.Errorf("invalid booking action parameters")
	}
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	exp := time.Now().Add(ttl).Unix()
	payload := fmt.Sprintf("%s|%s|%d", leadID, action, exp)
	sig, err := secrets.SignToken("booking_action", payload)
	if err != nil {
		return "", err
	}
	q := url.Values{
		"lead_id": {leadID},
		"action":  {action},
		"exp":     {strconv.FormatInt(exp, 10)},
		"sig":     {sig},
	}
	return strings.TrimRight(baseURL, "/") + "/api/booking/action?" + q.Encode(), nil
}

// HandleBookingAction handles HMAC-signed booking cancel/confirm actions.
func (s *Server) HandleBookingAction(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()
	leadID := strings.TrimSpace(q.Get("lead_id"))
	action := strings.TrimSpace(q.Get("action"))
	expStr := strings.TrimSpace(q.Get("exp"))
	sig := strings.TrimSpace(q.Get("sig"))

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if leadID == "" || (action != "cancel" && action != "confirm") || expStr == "" || sig == "" {
		w.WriteHeader(http.StatusForbidden)
		_ = components.FormFeedback(components.FeedbackError, "Недействительная ссылка действия.").Render(ctx, w)
		return
	}
	exp, err := strconv.ParseInt(expStr, 10, 64)
	if err != nil || time.Now().Unix() > exp {
		w.WriteHeader(http.StatusForbidden)
		_ = components.FormFeedback(components.FeedbackError, "Срок действия ссылки истек.").Render(ctx, w)
		return
	}
	payload := fmt.Sprintf("%s|%s|%d", leadID, action, exp)
	if !secrets.VerifyToken("booking_action", payload, sig) {
		w.WriteHeader(http.StatusForbidden)
		_ = components.FormFeedback(components.FeedbackError, "Подпись ссылки недействительна.").Render(ctx, w)
		return
	}

	newStatus := "подтверждена"
	if action == "cancel" {
		newStatus = "отменена"
	}
	if _, err := s.Queries.UpdateLeadStatus(ctx, db.UpdateLeadStatusParams{
		Status: newStatus,
		ID:     leadID,
	}); err != nil {
		slog.Warn("failed to update booking status via signed action", "lead_id", leadID, "error", err)
		w.WriteHeader(http.StatusNotFound)
		_ = components.FormFeedback(components.FeedbackError, "Запись не найдена.").Render(ctx, w)
		return
	}
	s.Repo.Cache().InvalidateRecentActivity()
	_ = components.FormFeedback(components.FeedbackInfo, "Статус бронирования обновлен.").Render(ctx, w)
}

// HandleChatHistory returns message history for visitor session.
func (s *Server) HandleChatHistory(w http.ResponseWriter, r *http.Request) {
	sessionID := r.URL.Query().Get("session_id")
	messages, _ := s.Queries.ListChatMessagesBySession(r.Context(), sessionID)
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

// HandleChatMessageSend saves visitor chat message and broadcasts it to active SSE subscribers.
func (s *Server) HandleChatMessageSend(w http.ResponseWriter, r *http.Request) {
	if !parseFormSafe(w, r) {
		return
	}
	sessionID := strings.TrimSpace(r.FormValue("session_id"))
	msg := strings.TrimSpace(r.FormValue("message"))

	if sessionID == "" || msg == "" || utf8.RuneCountInString(sessionID) > 128 || utf8.RuneCountInString(msg) > 2000 {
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

// HandleChatSSE streams real-time chat messages via SSE using EventBus subscriptions and periodic keepalive heartbeats.
func (s *Server) HandleChatSSE(w http.ResponseWriter, r *http.Request) {
	sessionID := strings.TrimSpace(r.URL.Query().Get("session_id"))
	if sessionID == "" {
		http.Error(w, "session_id is required", http.StatusBadRequest)
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "Streaming unsupported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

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

	keepalive := s.sseKeepaliveInterval
	if keepalive <= 0 {
		keepalive = 25 * time.Second
	}
	ticker := time.NewTicker(keepalive)
	defer ticker.Stop()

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

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "Streaming unsupported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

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

	keepalive := s.sseKeepaliveInterval
	if keepalive <= 0 {
		keepalive = 25 * time.Second
	}
	ticker := time.NewTicker(keepalive)
	defer ticker.Stop()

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

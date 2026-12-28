package server

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"regexp"
	"strings"

	"sitecraft/internal/models"
	"sitecraft/internal/notifications"
	"sitecraft/internal/typography"
	"sitecraft/ui/pages"

	"github.com/go-chi/chi/v5"
)

func parseBoolFormField(r *http.Request, key string, current bool) bool {
	vals, exists := r.Form[key]
	if !exists {
		return current
	}
	for _, v := range vals {
		if v == "1" || strings.EqualFold(v, "true") || strings.EqualFold(v, "on") {
			return true
		}
	}
	return false
}

func setStringIfPresent(r *http.Request, key string, target *string) {
	if r.Form.Has(key) {
		*target = strings.TrimSpace(r.FormValue(key))
	}
}

var yandexMetrikaIDPattern = regexp.MustCompile(`^[0-9]{1,20}$`)

func setSecretIfNonEmpty(r *http.Request, key string, target *string) {
	if v := strings.TrimSpace(r.FormValue(key)); v != "" {
		*target = v
	}
}

func (s *Server) HandleAdminTabSettings(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	settings, _ := s.Repo.GetSiteSettings(ctx)
	content, _ := s.Repo.GetSiteContent(ctx)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pages.AdminSettingsTab(settings, content, "").Render(ctx, w)
}

func (s *Server) HandleAdminSaveSettings(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !parseFormSafe(w, r) {
		return
	}

	settings, _ := s.Repo.GetSiteSettings(ctx)
	content, _ := s.Repo.GetSiteContent(ctx)

	if val := r.FormValue("site_name"); val != "" {
		settings.SiteName = typography.Format(val)
	}
	if r.Form.Has("tagline") {
		settings.Tagline = typography.Format(r.FormValue("tagline"))
	}
	if val := r.FormValue("theme"); val != "" {
		settings.Theme = val
	}
	if val := r.FormValue("primary_color"); val != "" {
		settings.PrimaryColor = val
	}
	if val := r.FormValue("accent_color"); val != "" {
		settings.AccentColor = val
	}
	if val := r.FormValue("font_family"); val != "" {
		settings.FontFamily = val
	}
	flavor := r.FormValue("design_flavor")
	bgColor := r.FormValue("background_color")
	if flavor != "" || bgColor != "" {
		if flavor == "" {
			flavor = settings.GetDesignFlavor()
		}
		if bgColor != "" {
			settings.BackgroundColor = flavor + "|" + bgColor
		} else {
			settings.BackgroundColor = flavor
		}
	}
	setStringIfPresent(r, "header_variant", &settings.HeaderVariant)
	if r.Form.Has("yandex_metrika_id") {
		rawID := strings.TrimSpace(r.FormValue("yandex_metrika_id"))
		if rawID != "" && !yandexMetrikaIDPattern.MatchString(rawID) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusUnprocessableEntity)
			_ = pages.AdminSettingsTab(settings, content, "Ошибка: ID Яндекс.Метрики должен содержать только цифры").Render(ctx, w)
			return
		}
		settings.YandexMetrikaID = rawID
	}
	setStringIfPresent(r, "webhook_url", &settings.WebhookURL)
	setSecretIfNonEmpty(r, "telegram_bot_token", &settings.TelegramBotToken)
	setStringIfPresent(r, "telegram_chat_id", &settings.TelegramChatID)
	setStringIfPresent(r, "contact_email", &settings.ContactEmail)
	setStringIfPresent(r, "legal_entity", &settings.LegalEntity)
	setStringIfPresent(r, "inn", &settings.INN)

	// Payment (ЮKassa) & Commerce Config
	settings.EnablePayment = parseBoolFormField(r, "enable_payment", settings.EnablePayment)
	settings.PaymentSandbox = parseBoolFormField(r, "payment_sandbox", settings.PaymentSandbox)
	setStringIfPresent(r, "payment_shop_id", &settings.PaymentShopID)
	setSecretIfNonEmpty(r, "payment_secret", &settings.PaymentSecret)
	if r.Form.Has("commerce_config") {
		rawCfg := strings.TrimSpace(r.FormValue("commerce_config"))
		if rawCfg == "" {
			settings.CommerceConfig = ""
		} else {
			var parsed models.CommerceConfig
			if err := json.Unmarshal([]byte(rawCfg), &parsed); err != nil {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.WriteHeader(http.StatusUnprocessableEntity)
				_ = pages.AdminSettingsTab(settings, content, "Ошибка: некорректный JSON в commerce_config").Render(ctx, w)
				return
			}
			canonical, _ := json.Marshal(parsed)
			settings.CommerceConfig = string(canonical)
		}
	}

	// Cloudflare Turnstile
	settings.EnableTurnstile = parseBoolFormField(r, "enable_turnstile", settings.EnableTurnstile)
	setStringIfPresent(r, "turnstile_site_key", &settings.TurnstileSiteKey)
	setSecretIfNonEmpty(r, "turnstile_secret_key", &settings.TurnstileSecretKey)

	// Business modules & localization
	settings.EnableBlog = parseBoolFormField(r, "enable_blog", settings.EnableBlog)
	settings.EnableCart = parseBoolFormField(r, "enable_cart", settings.EnableCart)
	settings.EnableTracker = parseBoolFormField(r, "enable_tracker", settings.EnableTracker)
	settings.EnableCareers = parseBoolFormField(r, "enable_careers", settings.EnableCareers)
	settings.EnableLiveChat = parseBoolFormField(r, "enable_live_chat", settings.EnableLiveChat)
	settings.EnableTMA = parseBoolFormField(r, "enable_tma", settings.EnableTMA)
	settings.EnableFloatingContact = parseBoolFormField(r, "enable_floating_contact", settings.EnableFloatingContact)
	settings.EnableRecentActivity = parseBoolFormField(r, "enable_recent_activity", settings.EnableRecentActivity)
	settings.EnableI18n = parseBoolFormField(r, "enable_i18n", settings.EnableI18n)
	settings.EnableCookieConsent = parseBoolFormField(r, "enable_cookie_consent", settings.EnableCookieConsent)
	if bm := strings.TrimSpace(r.FormValue("booking_mode")); bm == "slots" || bm == "simple" {
		settings.BookingMode = bm
	}
	if lang := strings.TrimSpace(r.FormValue("default_lang")); lang == "ru" || lang == "en" {
		settings.DefaultLang = lang
	}

	if val := r.FormValue("phone1"); val != "" {
		content.Phone1 = val
		if err := s.Repo.UpsertSiteContent(ctx, content); err != nil {
			slog.Error("failed to save site content phone1", "error", err)
			w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Ошибка сохранения контактов","tone":"error"}}`)
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusInternalServerError)
			_ = pages.AdminSettingsTab(settings, content, "Ошибка сохранения контактов в базе данных.").Render(ctx, w)
			return
		}
	}

	if err := s.Repo.UpsertSiteSettings(ctx, settings); err != nil {
		slog.Error("failed to save site settings", "error", err)
		w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Ошибка сохранения настроек","tone":"error"}}`)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusInternalServerError)
		_ = pages.AdminSettingsTab(settings, content, "Ошибка сохранения настроек в базе данных.").Render(ctx, w)
		return
	}
	s.publishSiteMutated(ctx, "settings")

	w.Header().Set("HX-Trigger", "refreshChecklist")
	w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Настройки сохранены","tone":"success"}}`)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pages.AdminSettingsTab(settings, content, "Настройки успешно сохранены!").Render(ctx, w)
}

func (s *Server) HandleAdminTabContacts(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	settings, _ := s.Repo.GetSiteSettings(ctx)
	content, _ := s.Repo.GetSiteContent(ctx)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pages.ClientContactsTab(content, settings).Render(ctx, w)
}

func (s *Server) HandleAdminSaveContacts(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !parseFormSafe(w, r) {
		return
	}
	content, _ := s.Repo.GetSiteContent(ctx)

	setStringIfPresent(r, "phone1", &content.Phone1)
	setStringIfPresent(r, "phone2", &content.Phone2)
	setStringIfPresent(r, "work_hours", &content.WorkHours)
	setStringIfPresent(r, "lunch_break", &content.LunchBreak)
	setStringIfPresent(r, "address", &content.Address)
	setStringIfPresent(r, "address_sub", &content.AddressSub)
	setStringIfPresent(r, "days_off", &content.DaysOff)
	if err := s.Repo.UpsertSiteContent(ctx, content); err != nil {
		slog.Error("failed to save contacts content", "error", err)
		w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Ошибка сохранения контактов","tone":"error"}}`)
		w.WriteHeader(http.StatusInternalServerError)
		s.HandleAdminTabContacts(w, r)
		return
	}

	settings, err := s.Repo.GetSiteSettings(ctx)
	if err == nil {
		if siteName := strings.TrimSpace(r.FormValue("site_name")); siteName != "" {
			settings.SiteName = typography.Format(siteName)
		}
		if r.Form.Has("tagline") {
			settings.Tagline = typography.Format(r.FormValue("tagline"))
		}
		setStringIfPresent(r, "whatsapp_phone", &settings.WhatsappPhone)
		setStringIfPresent(r, "telegram_contact", &settings.TelegramContact)
		setStringIfPresent(r, "contact_email", &settings.ContactEmail)
		setStringIfPresent(r, "legal_entity", &settings.LegalEntity)
		setStringIfPresent(r, "legal_address", &settings.LegalAddress)
		setStringIfPresent(r, "inn", &settings.INN)
		setStringIfPresent(r, "kpp", &settings.KPP)
		setStringIfPresent(r, "ogrn", &settings.OGRN)
		setStringIfPresent(r, "bank_name", &settings.BankName)
		setStringIfPresent(r, "bank_bik", &settings.BankBIK)
		setStringIfPresent(r, "bank_account", &settings.BankAccount)
		setStringIfPresent(r, "bank_corr", &settings.BankCorr)
		settings.EnableCookieConsent = parseBoolFormField(r, "enable_cookie_consent", settings.EnableCookieConsent)
		if err := s.Repo.UpsertSiteSettings(ctx, settings); err != nil {
			slog.Error("failed to save contacts settings", "error", err)
			w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Ошибка сохранения реквизитов","tone":"error"}}`)
			w.WriteHeader(http.StatusInternalServerError)
			s.HandleAdminTabContacts(w, r)
			return
		}
	}

	s.publishSiteMutated(ctx, "contacts")
	w.Header().Set("HX-Trigger", "refreshChecklist")
	w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Контакты и реквизиты сохранены","tone":"success"}}`)
	s.HandleAdminTabContacts(w, r)
}

func (s *Server) HandleAdminNotificationLogs(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	logs, err := s.Repo.ListNotificationLogs(ctx, 20)
	if err != nil {
		slog.Warn("failed to load notification logs", "error", err)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pages.AdminNotificationLogsPanel(logs).Render(ctx, w)
}

func (s *Server) HandleAdminRetryNotification(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := strings.TrimSpace(chi.URLParam(r, "id"))
	entry, err := s.Repo.GetNotificationLogByID(ctx, id)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if entry.LeadID == "" {
		w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"У записи нет связанной заявки","tone":"warning"}}`)
		s.HandleAdminNotificationLogs(w, r)
		return
	}
	lead, err := s.Repo.GetLeadByID(ctx, entry.LeadID)
	if err != nil {
		w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Заявка не найдена","tone":"error"}}`)
		s.HandleAdminNotificationLogs(w, r)
		return
	}
	settings, _ := s.Repo.GetSiteSettings(ctx)

	var sendErr error
	switch entry.Channel {
	case "telegram":
		sendErr = (&notifications.TelegramNotifier{Repo: s.Repo}).NotifyLead(ctx, settings, lead)
	case "webhook":
		sendErr = (&notifications.WebhookNotifier{Repo: s.Repo}).NotifyLead(ctx, settings, lead)
	default:
		w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Неизвестный канал уведомления","tone":"error"}}`)
		s.HandleAdminNotificationLogs(w, r)
		return
	}

	if sendErr != nil {
		w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Повторная отправка не удалась","tone":"error"}}`)
	} else {
		w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Уведомление успешно отправлено повторно","tone":"success"}}`)
	}
	s.HandleAdminNotificationLogs(w, r)
}

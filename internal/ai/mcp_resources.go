package ai

import (
	"context"
	"fmt"
)

func (s *MCPServer) initResources() {
	s.resources = []mcpResourceDefinition{
		{
			URI:         "sitecraft://settings",
			Name:        "Site Settings (Sanitized)",
			Description: "Настройки сайта без секретных ключей и с маскированием ПДн по 152-ФЗ.",
			MimeType:    "application/json",
		},
		{
			URI:         "sitecraft://checklist",
			Name:        "Launch Checklist",
			Description: "Статус готовности сайта к запуску.",
			MimeType:    "application/json",
		},
		{
			URI:         "sitecraft://blocks",
			Name:        "Homepage Blocks",
			Description: "Список всех блоков главной страницы.",
			MimeType:    "application/json",
		},
	}
}

func (s *MCPServer) sanitizedSettings(ctx context.Context) (map[string]interface{}, error) {
	settings, err := s.repo.GetSiteSettings(ctx)
	if err != nil {
		return nil, err
	}
	return map[string]interface{}{
		"site_name":             settings.SiteName,
		"tagline":               settings.Tagline,
		"theme":                 settings.Theme,
		"default_lang":          settings.DefaultLang,
		"booking_mode":          settings.BookingMode,
		"enable_blog":           settings.EnableBlog,
		"enable_cart":           settings.EnableCart,
		"enable_tracker":        settings.EnableTracker,
		"enable_careers":        settings.EnableCareers,
		"enable_live_chat":      settings.EnableLiveChat,
		"enable_tma":            settings.EnableTMA,
		"enable_payment":        settings.EnablePayment,
		"enable_turnstile":      settings.EnableTurnstile,
		"enable_cookie_consent": settings.EnableCookieConsent,
		"contact_email_masked":  MaskPII(settings.ContactEmail),
		"legal_entity":          settings.LegalEntity,
		"legal_address_masked":  MaskPII(settings.LegalAddress),
		"inn_masked":            MaskPII(settings.INN),
		"kpp_masked":            MaskPII(settings.KPP),
		"ogrn_masked":           MaskPII(settings.OGRN),
		"bank_account_masked":   MaskPII(settings.BankAccount),
		"bank_corr_masked":      MaskPII(settings.BankCorr),
		"whatsapp_masked":       MaskPII(settings.WhatsappPhone),
		"telegram_masked":       MaskPII(settings.TelegramContact),
		"has_telegram_token":    settings.TelegramBotToken != "",
		"has_payment_secret":    settings.PaymentSecret != "",
		"has_turnstile_secret":  settings.TurnstileSecretKey != "",
		"has_ai_api_key":        settings.AIAPIKeyEncrypted != "",
		"ai_provider":           settings.AIProvider,
		"ai_model_name":         settings.AIModelName,
		"compliance":            "152-FZ PII Masked, Secrets Omitted",
	}, nil
}

func (s *MCPServer) getChecklistData(ctx context.Context) interface{} {
	settings, _ := s.repo.GetSiteSettings(ctx)
	if s.checklistFn != nil {
		return s.checklistFn(ctx, settings)
	}
	return map[string]interface{}{
		"status": "unavailable",
		"note":   "Checklist callback is not configured",
	}
}

func (s *MCPServer) readResource(ctx context.Context, uri string) (interface{}, error) {
	switch uri {
	case "sitecraft://settings":
		return s.sanitizedSettings(ctx)
	case "sitecraft://checklist":
		return s.getChecklistData(ctx), nil
	case "sitecraft://blocks":
		return s.repo.GetAllPageBlocks(ctx)
	default:
		return nil, fmt.Errorf("unknown resource URI: %s", uri)
	}
}

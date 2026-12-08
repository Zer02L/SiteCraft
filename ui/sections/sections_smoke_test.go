package sections_test

import (
	"bytes"
	"context"
	"testing"

	"sitecraft/internal/auth"
	"sitecraft/internal/models"
	"sitecraft/ui/sections"
)

func TestAllSectionsRenderSmoke(t *testing.T) {
	ctx := auth.WithCSRFToken(context.Background(), "smoke-csrf-token")
	settings := models.SiteSettings{
		SiteName:      "SiteCraft Test",
		Theme:         "tech",
		EnableCart:    true,
		EnableCareers: true,
		MapMode:       "iframe",
	}
	content := models.SiteContent{
		HeroBadge:    "Сервис №1",
		HeroTitle:    "Заголовок секции",
		HeroSubtitle: "Подзаголовок для проверки рендера",
		OwnerName:    "Иван Петров",
		OwnerTitle:   "Руководитель",
		NotaryName:   "Иван Петров",
		NotaryTitle:  "Ведущий эксперт",
		Phone1:       "+7 (495) 000-00-00",
		WorkHours:    "09:00 — 21:00",
		Address:      "г. Москва, ул. Тестовая, д. 1",
		MapIframe:    "https://yandex.ru/map-widget/v1/",
	}
	booked := map[string][]string{"2026-12-10": {"10:00"}}
	resources := []models.ResourceItem{
		{ID: "res1", Name: "Мастер Алексей", Role: "Старший специалист", Active: true},
	}
	branches := []models.BranchItem{
		{ID: "b1", Name: "Центр", City: "Москва", Address: "ул. Тверская, 1", Phone: "+7 495 111-22-33", WorkHours: "09:00-21:00", Active: true, IsMain: true},
	}
	vacancies := []models.VacancyItem{
		{ID: "v1", Title: "Инженер", Department: "Сервис", Salary: "от 100 000 ₽", Experience: "2 года", Schedule: "5/2", Active: true, Responsibilities: []string{"Диагностика"}, Requirements: []string{"Опыт"}, Benefits: []string{"ДМС"}},
	}

	cases := []struct {
		name string
		fn   func(*bytes.Buffer) error
	}{
		{"Gallery", func(b *bytes.Buffer) error { return sections.Gallery("tech").Render(ctx, b) }},
		{"FeaturesPopulated", func(b *bytes.Buffer) error {
			return sections.Features("tech", &models.FeaturesPayload{
				Badge: "Преимущества", Title: "Почему мы", Subtitle: "Факты",
				Items: []models.FeatureItem{{Icon: "shield", Title: "Гарантия", Description: "3 года"}},
			}).Render(ctx, b)
		}},
		{"BookingSlots", func(b *bytes.Buffer) error {
			return sections.BookingSlots(content, booked, settings, resources).Render(ctx, b)
		}},
		{"Steps", func(b *bytes.Buffer) error { return sections.Steps("tech").Render(ctx, b) }},
		{"MapSection", func(b *bytes.Buffer) error { return sections.MapSection(content, settings, branches).Render(ctx, b) }},
		{"Quiz", func(b *bytes.Buffer) error {
			return sections.Quiz(models.QuizPayload{
				Badge: "Квиз", Title: "Расчёт", BasePrice: 1000, Currency: "₽",
				Steps: []models.QuizStep{{ID: "s1", Question: "Тип?", Options: []models.QuizOption{{ID: "o1", Title: "Базовый", PriceModifier: 500}}}},
			}, settings).Render(ctx, b)
		}},
		{"ScheduleBar", func(b *bytes.Buffer) error { return sections.ScheduleBar(content).Render(ctx, b) }},
		{"Booking", func(b *bytes.Buffer) error { return sections.Booking(content, booked, settings, resources).Render(ctx, b) }},
		{"BeforeAfter", func(b *bytes.Buffer) error {
			return sections.BeforeAfter(models.BeforeAfterPayload{
				Badge: "Кейсы", Title: "До и после",
				Items: []models.BeforeAfterItem{{Title: "Кейс 1", BeforeImage: "/a.jpg", AfterImage: "/b.jpg", Duration: "2 дня", Cost: "10 000 ₽"}},
			}, settings).Render(ctx, b)
		}},
		{"BookingSimple", func(b *bytes.Buffer) error { return sections.BookingSimple(content, settings).Render(ctx, b) }},
		{"Team", func(b *bytes.Buffer) error { return sections.Team("tech", content).Render(ctx, b) }},
		{"CareersSection", func(b *bytes.Buffer) error { return sections.CareersSection(vacancies, settings).Render(ctx, b) }},
		{"VacancyApplicationSuccess", func(b *bytes.Buffer) error {
			return sections.VacancyApplicationSuccess("Анна", "Инженер").Render(ctx, b)
		}},
		{"FaqEmpty", func(b *bytes.Buffer) error { return sections.Faq("tech", nil).Render(ctx, b) }},
		{"FaqPopulated", func(b *bytes.Buffer) error {
			return sections.Faq("tech", &models.FAQPayload{
				Badge: "FAQ", Title: "Вопросы",
				Items: []models.FAQItem{{Question: "Срок?", Answer: "1 день"}},
			}).Render(ctx, b)
		}},
	}

	for _, tc := range cases {
		var buf bytes.Buffer
		if err := tc.fn(&buf); err != nil {
			t.Fatalf("%s render failed: %v", tc.name, err)
		}
		if buf.Len() == 0 {
			t.Fatalf("%s rendered empty output", tc.name)
		}
	}
}

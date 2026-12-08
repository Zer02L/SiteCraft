package hero_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"sitecraft/internal/models"
	"sitecraft/ui/sections/hero"
)

func TestHeroVariantsRenderSmoke(t *testing.T) {
	ctx := context.Background()
	content := models.SiteContent{
		HeroBadge:    "Надёжный сервис",
		HeroTitle:    "Главный заголовок",
		HeroSubtitle: "Описание предложения с фактами и сроками",
		OwnerName:    "Алексей Иванов",
		OwnerTitle:   "Главный инженер",
		NotaryName:   "Алексей Иванов",
		NotaryTitle:  "Руководитель практики",
		Phone1:       "+7 (495) 000-00-00",
		WorkHours:    "09:00 — 21:00",
		Address:      "г. Москва, ул. Примерная, 10",
		HeroPhoto:    "/assets/hero-demo.webp",
	}

	variants := []struct {
		name string
		fn   func(*bytes.Buffer) error
	}{
		{"Hero", func(b *bytes.Buffer) error { return hero.Hero(content).Render(ctx, b) }},
		{"SplitHero", func(b *bytes.Buffer) error {
			return hero.SplitHero(content, models.SiteSettings{Theme: "medical", SiteName: "MedCare"}).Render(ctx, b)
		}},
		{"LegalHero", func(b *bytes.Buffer) error {
			return hero.LegalHero(content, models.SiteSettings{Theme: "legal", SiteName: "Право"}).Render(ctx, b)
		}},
		{"CyberHero", func(b *bytes.Buffer) error {
			return hero.CyberHero(content, models.SiteSettings{Theme: "cyber", SiteName: "CyberOps"}).Render(ctx, b)
		}},
	}

	for _, v := range variants {
		var buf bytes.Buffer
		if err := v.fn(&buf); err != nil {
			t.Fatalf("%s render failed: %v", v.name, err)
		}
		if !strings.Contains(buf.String(), content.HeroTitle) {
			t.Fatalf("%s missing HeroTitle in output", v.name)
		}
	}
}

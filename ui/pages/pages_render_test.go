package pages_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"sitecraft/internal/models"
	"sitecraft/ui/pages"

	"github.com/a-h/templ"
)

func TestPublicPagesRender(t *testing.T) {
	settings := models.SiteSettings{
		SiteName:      "SiteCraft Studio",
		Theme:         "main",
		PrimaryColor:  "#0f172a",
		AccentColor:   "#2563eb",
		EnableBlog:    true,
		EnableCareers: true,
		EnableTracker: true,
	}
	content := models.SiteContent{
		HeroTitle:    "Надежный сервис",
		HeroSubtitle: "Работаем по договору",
		Phone1:       "+7 (999) 000-00-00",
	}
	services := []models.ServiceItem{
		{ID: "srv-1", Title: "Аудит сайта", Price: "15 000 ₽", Description: "Полная проверка"},
	}
	articles := []models.ArticleItem{
		{ID: "art-1", Title: "Первая статья", Slug: "first-post", Content: "<p>Текст</p>", IsPublished: true},
	}

	cases := []struct {
		name      string
		component templ.Component
		want      string
	}{
		{
			name: "Home",
			component: pages.Home(pages.HomePageData{
				Settings: settings,
				Content:  content,
				Services: services,
			}),
			want: "SiteCraft Studio",
		},
		{
			name:      "ShopCatalog",
			component: pages.ShopCatalog(settings, content, services),
			want:      "Аудит сайта",
		},
		{
			name:      "TrackerPage",
			component: pages.TrackerPage(settings, content, &models.ServiceOrder{OrderCode: "ORD-77", CurrentStage: "В работе"}, "ORD-77", false),
			want:      "ORD-77",
		},
		{
			name:      "CareersPage",
			component: pages.CareersPage(settings, content, []models.VacancyItem{{ID: "vac-1", Title: "Go-разработчик", Salary: "250 000 ₽"}}),
			want:      "Go-разработчик",
		},
		{
			name:      "LegalPage",
			component: pages.LegalPage(settings, content, "privacy"),
			want:      "SiteCraft Studio",
		},
		{
			name:      "BlogList",
			component: pages.BlogList(settings, content, articles, ""),
			want:      "Первая статья",
		},
		{
			name:      "BlogPost",
			component: pages.BlogPost(settings, content, articles[0], articles),
			want:      "Первая статья",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			if err := tc.component.Render(context.Background(), &buf); err != nil {
				t.Fatalf("render %s failed: %v", tc.name, err)
			}
			if !strings.Contains(buf.String(), tc.want) {
				t.Fatalf("expected %q in %s output", tc.want, tc.name)
			}
		})
	}
}

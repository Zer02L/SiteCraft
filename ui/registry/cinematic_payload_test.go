package registry_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"sitecraft/internal/models"
	"sitecraft/ui/registry"
)

func TestCinematicBlocksReadCustomPayloadWithFallback(t *testing.T) {
	rctx := registry.RenderContext{
		Settings: models.SiteSettings{SiteName: "TestSite", Theme: "auto"},
	}
	render := func(b models.PageBlock) string {
		var buf bytes.Buffer
		if err := registry.RenderBlock(b, rctx).Render(context.Background(), &buf); err != nil {
			t.Fatalf("render %s: %v", b.Type, err)
		}
		return buf.String()
	}

	// Custom payloads override defaults
	cases := []struct {
		block models.PageBlock
		want  string
	}{
		{
			block: models.PageBlock{
				Type: "cinematic_odometer",
				Payload: map[string]interface{}{
					"metrics": []interface{}{
						map[string]interface{}{"value": 42, "suffix": "%", "label": "Кастомная метрика", "description": "Описание"},
					},
				},
			},
			want: "Кастомная метрика",
		},
		{
			block: models.PageBlock{
				Type: "cinematic_spotlight",
				Payload: map[string]interface{}{
					"badge": "СТО",
					"title": "Диагностика",
					"items": []interface{}{
						map[string]interface{}{"tag": "Ходовая", "title": "Ремонт подвески", "description": "За 1 день"},
					},
				},
			},
			want: "Ремонт подвески",
		},
		{
			block: models.PageBlock{
				Type: "cinematic_sticky_stack",
				Payload: map[string]interface{}{
					"badge": "Этапы",
					"title": "Как работаем",
					"steps": []interface{}{
						map[string]interface{}{"number": "01", "title": "Приём авто", "description": "Осмотр"},
					},
				},
			},
			want: "Приём авто",
		},
		{
			block: models.PageBlock{
				Type: "cinematic_sticky_cards",
				Payload: map[string]interface{}{
					"badge": "Тарифы",
					"title": "Пакеты",
					"cards": []interface{}{
						map[string]interface{}{"badge": "База", "title": "Плановое ТО", "description": "Масло и фильтры", "stat_number": "9 900 ₽", "stat_label": "под ключ"},
					},
				},
			},
			want: "Плановое ТО",
		},
		{
			block: models.PageBlock{
				Type: "cinematic_marquee",
				Payload: map[string]interface{}{
					"items": []interface{}{"АВТОСЕРВИС", "ДЕТЕЙЛИНГ"},
					"speed": 18,
				},
			},
			want: "ДЕТЕЙЛИНГ",
		},
		// Empty payload falls back cleanly to built-in defaults
		{
			block: models.PageBlock{Type: "cinematic_odometer"},
			want:  "Выигранных дел",
		},
	}

	for _, tc := range cases {
		html := render(tc.block)
		if !strings.Contains(html, tc.want) {
			t.Errorf("%s: expected %q in rendered HTML", tc.block.Type, tc.want)
		}
	}
}

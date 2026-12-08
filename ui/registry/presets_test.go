package registry_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"sitecraft/internal/models"
	"sitecraft/ui/registry"
)

type presetFixture struct {
	Settings models.SiteSettings  `json:"settings"`
	Content  models.SiteContent   `json:"content"`
	Services []models.ServiceItem `json:"services"`
	Blocks   []models.PageBlock   `json:"blocks"`
}

func TestAllPresetsBlocksRegisteredAndRender(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "..", "presets", "*.json"))
	if err != nil {
		t.Fatalf("glob presets: %v", err)
	}
	if len(files) < 16 {
		t.Fatalf("expected at least 16 presets, got %d", len(files))
	}

	ctx := context.Background()
	for _, path := range files {
		name := filepath.Base(path)
		t.Run(name, func(t *testing.T) {
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read %s: %v", path, err)
			}
			var p presetFixture
			if err := json.Unmarshal(raw, &p); err != nil {
				t.Fatalf("unmarshal %s: %v", name, err)
			}

			rCtx := registry.RenderContext{
				Settings: p.Settings,
				Content:  p.Content,
				Services: p.Services,
				Reviews: []models.ReviewItem{
					{ID: "rev-1", AuthorName: "Тест", Rating: 5, Comment: "Отлично", IsPublished: true},
				},
				Branches: []models.BranchItem{
					{ID: "br-1", Name: "Главный офис", City: "Москва", Address: "ул. Примерная, 1", Phone: "+7 (999) 000-00-00", Active: true},
				},
				Vacancies: []models.VacancyItem{
					{ID: "vac-1", Title: "Специалист", Department: "Отдел", Salary: "от 100 000 ₽", Active: true},
				},
			}

			for i, b := range p.Blocks {
				if _, ok := registry.BlockRegistry[b.Type]; !ok {
					t.Errorf("%s: block[%d] type %q is not registered in BlockRegistry", name, i, b.Type)
					continue
				}
				var buf bytes.Buffer
				if err := registry.RenderBlock(b, rCtx).Render(ctx, &buf); err != nil {
					t.Errorf("%s: block[%d] (%s) render failed: %v", name, i, b.Type, err)
				}
				if buf.Len() == 0 {
					t.Errorf("%s: block[%d] (%s) rendered empty output", name, i, b.Type)
				}
			}
		})
	}
}

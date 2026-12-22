package admin_blocks_test

import (
	"bytes"
	"context"
	"testing"

	"sitecraft/internal/models"
	"sitecraft/ui/pages/admin_blocks"
)

func TestAdminBlocksRenderAndHelpersSmoke(t *testing.T) {
	ctx := context.Background()

	for _, bType := range []string{
		"hero", "cinematic_odometer", "cinematic_spotlight", "comparison",
		"cinematic_sticky_stack", "cinematic_accordion", "cinematic_marquee",
		"cinematic_text_mask", "features", "services", "booking", "quiz",
		"steps", "reviews", "team", "faq", "gallery", "map", "showcase", "custom_block",
	} {
		name, icon := admin_blocks.HumanBlockType(bType)
		if name == "" || icon == "" {
			t.Fatalf("HumanBlockType(%q) returned empty (%q, %q)", bType, name, icon)
		}
		var iconBuf bytes.Buffer
		if err := admin_blocks.BlockTypeIcon(bType).Render(ctx, &iconBuf); err != nil {
			t.Fatalf("BlockTypeIcon(%q): %v", bType, err)
		}
	}

	blocks := []models.PageBlock{
		{ID: "b1", Type: "hero", Title: "Hero", Order: 1, Active: true, Payload: map[string]interface{}{"variant": "split"}},
		{ID: "b2", Type: "features", Title: "Features", Order: 2, Active: false},
	}

	renders := []struct {
		name string
		fn   func(*bytes.Buffer) error
	}{
		{"Toolbar", func(b *bytes.Buffer) error { return admin_blocks.Toolbar().Render(ctx, b) }},
		{"PreviewCanvas", func(b *bytes.Buffer) error { return admin_blocks.PreviewCanvas().Render(ctx, b) }},
		{"EditModal", func(b *bytes.Buffer) error { return admin_blocks.EditModal().Render(ctx, b) }},
		{"TokenTuner", func(b *bytes.Buffer) error { return admin_blocks.TokenTuner().Render(ctx, b) }},
		{"TokenTunerPresets", func(b *bytes.Buffer) error { return admin_blocks.TokenTunerPresets().Render(ctx, b) }},
		{"TokenTunerTokens", func(b *bytes.Buffer) error { return admin_blocks.TokenTunerTokens().Render(ctx, b) }},
		{"TokenTunerTypography", func(b *bytes.Buffer) error { return admin_blocks.TokenTunerTypography().Render(ctx, b) }},
		{"TokenTunerExtractor", func(b *bytes.Buffer) error { return admin_blocks.TokenTunerExtractor().Render(ctx, b) }},
		{"BlocksListEmpty", func(b *bytes.Buffer) error { return admin_blocks.BlocksList(nil).Render(ctx, b) }},
		{"BlocksListPopulated", func(b *bytes.Buffer) error { return admin_blocks.BlocksList(blocks).Render(ctx, b) }},
		{"ToolbarWithPages", func(b *bytes.Buffer) error {
			return admin_blocks.ToolbarWithPages([]models.CustomPage{{ID: "p1", Slug: "akpp", Title: "АКПП", IsPublished: true}}, "p1", "akpp").Render(ctx, b)
		}},
		{"EditModalForPage", func(b *bytes.Buffer) error { return admin_blocks.EditModalForPage("p1").Render(ctx, b) }},
		{"PreviewCanvasForURL", func(b *bytes.Buffer) error { return admin_blocks.PreviewCanvasForURL("/akpp?preview=true").Render(ctx, b) }},
		{"BlockEditorFAQ", func(b *bytes.Buffer) error {
			blk := models.PageBlock{ID: "bfaq", Type: "faq", Title: "FAQ", Active: true, Payload: map[string]interface{}{"items": []interface{}{map[string]interface{}{"question": "Q?", "answer": "A"}}}}
			revs := []models.PageBlockRevision{{ID: "r1", BlockID: "bfaq", Title: "Old FAQ", CreatedAt: "2026-12-01"}}
			return admin_blocks.BlockEditorForm(blk, revs, []string{"/media/raw/a.png"}, "err").Render(ctx, b)
		}},
		{"BlockEditorFeatures", func(b *bytes.Buffer) error {
			blk := models.PageBlock{ID: "bfeat", Type: "features", Title: "Feat", Active: true, Payload: map[string]interface{}{"items": []interface{}{map[string]interface{}{"title": "F1", "description": "D1"}}}}
			return admin_blocks.BlockEditorForm(blk, nil, nil, "").Render(ctx, b)
		}},
		{"BlockEditorSteps", func(b *bytes.Buffer) error {
			blk := models.PageBlock{ID: "bsteps", Type: "steps", Title: "Steps", Active: true, Payload: map[string]interface{}{"items": []interface{}{map[string]interface{}{"number": "01", "title": "S1", "description": "D1"}}}}
			return admin_blocks.BlockEditorForm(blk, nil, nil, "").Render(ctx, b)
		}},
		{"BlockEditorOdometer", func(b *bytes.Buffer) error {
			blk := models.PageBlock{ID: "bodo", Type: "cinematic_odometer", Title: "Odo", Active: true, Payload: map[string]interface{}{"metrics": []interface{}{map[string]interface{}{"value": 100, "suffix": "+", "label": "Clients"}}}}
			return admin_blocks.BlockEditorForm(blk, nil, nil, "").Render(ctx, b)
		}},
		{"BlockEditorSpotlight", func(b *bytes.Buffer) error {
			blk := models.PageBlock{ID: "bspot", Type: "cinematic_spotlight", Title: "Spot", Active: true, Payload: map[string]interface{}{"items": []interface{}{map[string]interface{}{"title": "T", "description": "D"}}}}
			return admin_blocks.BlockEditorForm(blk, nil, nil, "").Render(ctx, b)
		}},
		{"BlockEditorMarquee", func(b *bytes.Buffer) error {
			blk := models.PageBlock{ID: "bmarq", Type: "cinematic_marquee", Title: "Marq", Active: true, Payload: map[string]interface{}{"items": []interface{}{"A", "B"}}}
			return admin_blocks.BlockEditorForm(blk, nil, nil, "").Render(ctx, b)
		}},
		{"BlockEditorStickyStack", func(b *bytes.Buffer) error {
			blk := models.PageBlock{ID: "bstack", Type: "cinematic_sticky_stack", Title: "Stack", Active: true, Payload: map[string]interface{}{"steps": []interface{}{map[string]interface{}{"number": "01", "title": "T", "description": "D"}}}}
			return admin_blocks.BlockEditorForm(blk, nil, nil, "").Render(ctx, b)
		}},
		{"BlockEditorStickyCards", func(b *bytes.Buffer) error {
			blk := models.PageBlock{ID: "bcards", Type: "cinematic_sticky_cards", Title: "Cards", Active: true, Payload: map[string]interface{}{"cards": []interface{}{map[string]interface{}{"title": "T", "description": "D"}}}}
			return admin_blocks.BlockEditorForm(blk, nil, nil, "").Render(ctx, b)
		}},
	}

	for _, r := range renders {
		var buf bytes.Buffer
		if err := r.fn(&buf); err != nil {
			t.Fatalf("%s render failed: %v", r.name, err)
		}
		if buf.Len() == 0 {
			t.Fatalf("%s rendered empty output", r.name)
		}
	}
}

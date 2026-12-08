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

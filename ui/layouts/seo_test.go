package layouts

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"sitecraft/internal/i18n"
	"sitecraft/internal/models"
)

func TestIsLightHex(t *testing.T) {
	tests := []struct {
		hex      string
		expected bool
	}{
		{"#ffffff", true},
		{"#facc15", true}, // Tailwind yellow-400
		{"#38bdf8", true}, // Tailwind sky-400
		{"#000000", false},
		{"#0f172a", false}, // slate-900
		{"#2563eb", false}, // blue-600
		{"#1e293b", false}, // slate-800
	}

	for _, tt := range tests {
		got := isLightHex(tt.hex)
		if got != tt.expected {
			t.Errorf("isLightHex(%q) = %v, expected %v", tt.hex, got, tt.expected)
		}
	}
}

func TestRenderCustomTokensOnAccent(t *testing.T) {
	// 1. Light accent (yellow) -> should produce dark text on-accent
	settingsLight := models.SiteSettings{
		AccentColor: "#facc15",
	}
	var bufLight bytes.Buffer
	err := RenderCustomTokens(settingsLight).Render(context.Background(), &bufLight)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	outLight := bufLight.String()
	if !strings.Contains(outLight, "--color-on-accent: #0f172a;") {
		t.Errorf("expected dark text on light accent, got: %s", outLight)
	}

	// 2. Dark accent (blue) -> should produce white text on-accent
	settingsDark := models.SiteSettings{
		AccentColor: "#2563eb",
	}
	var bufDark bytes.Buffer
	err = RenderCustomTokens(settingsDark).Render(context.Background(), &bufDark)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	outDark := bufDark.String()
	if !strings.Contains(outDark, "--color-on-accent: #ffffff;") {
		t.Errorf("expected white text on dark accent, got: %s", outDark)
	}
}

func TestResolveHreflangBase(t *testing.T) {
	if got := resolveHreflangBase(context.Background(), ""); got != "" {
		t.Fatalf("empty context should return empty, got %q", got)
	}
	ctx := i18n.WithRequestURL(context.Background(), "http://127.0.0.1:8080/shop?foo=bar")
	if got := resolveHreflangBase(ctx, ""); got != "http://127.0.0.1:8080/shop" {
		t.Fatalf("resolveHreflangBase(ctx) = %q, want http://127.0.0.1:8080/shop", got)
	}
	if got := resolveHreflangBase(ctx, "https://sitecraft.example/blog#top"); got != "https://sitecraft.example/blog" {
		t.Fatalf("resolveHreflangBase(canonical) = %q, want https://sitecraft.example/blog", got)
	}
}

func TestRenderCustomTokensSanitizesColors(t *testing.T) {
	settings := models.SiteSettings{
		PrimaryColor:    "#fff;}</style><script>alert(1)</script>",
		AccentColor:     "oklch(0.62 0.19 255)",
		BackgroundColor: "sharp|url(javascript:alert(1))",
	}
	var buf bytes.Buffer
	if err := RenderCustomTokens(settings).Render(context.Background(), &buf); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	out := buf.String()
	if strings.Contains(out, "<script>") || strings.Contains(out, "javascript:") {
		t.Fatalf("unsafe CSS/HTML payload leaked into style tag: %s", out)
	}
	if !strings.Contains(out, "--color-accent: oklch(0.62 0.19 255);") {
		t.Errorf("valid oklch accent should be preserved, got: %s", out)
	}
	if strings.Contains(out, "--color-primary:") || strings.Contains(out, "--color-surface:") {
		t.Errorf("malformed primary/background colors must be dropped, got: %s", out)
	}
}

func TestRenderJSONLD_EscapesScriptBreakout(t *testing.T) {
	var buf bytes.Buffer
	if err := RenderJSONLD(`{"name":"</script><!--<script>alert(1)</script>"}`).Render(context.Background(), &buf); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	out := buf.String()
	if strings.Count(out, "</script>") != 1 || strings.Contains(out, "<!--") {
		t.Fatalf("JSON-LD script breakout was not escaped: %s", out)
	}
	if !strings.Contains(out, `<\/script>`) || !strings.Contains(out, `\u003c!--`) {
		t.Errorf("expected escaped sequences in JSON-LD output: %s", out)
	}
}

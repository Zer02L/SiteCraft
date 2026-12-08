package theme_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"sitecraft/internal/data"
	"sitecraft/internal/theme"
)

func parsePresetColorToHex(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", true
	}
	if strings.HasPrefix(s, "#") {
		h := strings.TrimPrefix(s, "#")
		if len(h) == 3 {
			h = string([]byte{h[0], h[0], h[1], h[1], h[2], h[2]})
		}
		if len(h) != 6 {
			return "", false
		}
		if _, err := strconv.ParseUint(h, 16, 32); err != nil {
			return "", false
		}
		return "#" + strings.ToLower(h), true
	}

	parts := strings.Fields(s)
	if len(parts) == 3 {
		var rgb [3]uint8
		for i, p := range parts {
			v, err := strconv.Atoi(p)
			if err != nil || v < 0 || v > 255 {
				return "", false
			}
			rgb[i] = uint8(v)
		}
		return fmt.Sprintf("#%02x%02x%02x", rgb[0], rgb[1], rgb[2]), true
	}

	if strings.HasPrefix(strings.ToLower(s), "oklch(") && strings.HasSuffix(s, ")") {
		return "", true
	}

	return "", false
}

func contrastRatio(hexA, hexB string) float64 {
	l1 := theme.RelativeLuminance(hexA)
	l2 := theme.RelativeLuminance(hexB)
	if l1 < l2 {
		l1, l2 = l2, l1
	}
	return math.Round(((l1+0.05)/(l2+0.05))*100) / 100
}

func TestAllPresetsJSONSchemaAndPaletteWCAG(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "..", "presets", "*.json"))
	if err != nil {
		t.Fatalf("glob presets: %v", err)
	}
	if len(files) < 16 {
		t.Fatalf("expected at least 16 presets, got %d", len(files))
	}

	for _, path := range files {
		name := filepath.Base(path)
		t.Run(name, func(t *testing.T) {
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read %s: %v", path, err)
			}

			var preset data.PresetData
			dec := json.NewDecoder(bytes.NewReader(raw))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&preset); err != nil {
				t.Fatalf("strict JSON decode failed for %s: %v", name, err)
			}

			if strings.TrimSpace(preset.Settings.SiteName) == "" {
				t.Errorf("%s: settings.site_name is required", name)
			}
			if strings.TrimSpace(preset.Settings.Theme) == "" {
				t.Errorf("%s: settings.theme is required", name)
			}
			if strings.TrimSpace(preset.Content.HeroTitle) == "" {
				t.Errorf("%s: content.hero_title is required", name)
			}
			if len(preset.Blocks) == 0 {
				t.Errorf("%s: blocks array must not be empty", name)
			}

			pHex, pOK := parsePresetColorToHex(preset.Settings.PrimaryColor)
			aHex, aOK := parsePresetColorToHex(preset.Settings.AccentColor)
			bHex, bOK := parsePresetColorToHex(preset.Settings.BackgroundColor)
			if !pOK {
				t.Errorf("%s: invalid primary_color %q", name, preset.Settings.PrimaryColor)
			}
			if !aOK {
				t.Errorf("%s: invalid accent_color %q", name, preset.Settings.AccentColor)
			}
			if !bOK {
				t.Errorf("%s: invalid background_color %q", name, preset.Settings.BackgroundColor)
			}

			for _, item := range []struct {
				field string
				hex   string
			}{
				{"primary_color", pHex},
				{"accent_color", aHex},
				{"background_color", bHex},
			} {
				if item.hex == "" {
					continue
				}
				fg := theme.ContrastTextColor(item.hex)
				if r := contrastRatio(item.hex, fg); r < 4.5 {
					t.Errorf("%s: %s (%s) contrast vs auto-fg (%s) = %.2f (< 4.5)", name, item.field, item.hex, fg, r)
				}
			}

			if pHex != "" && bHex != "" {
				if r := contrastRatio(pHex, bHex); r < 3.0 {
					t.Errorf("%s: primary_color (%s) vs background_color (%s) contrast = %.2f (< 3.0 WCAG AA)", name, pHex, bHex, r)
				}
			}
		})
	}
}

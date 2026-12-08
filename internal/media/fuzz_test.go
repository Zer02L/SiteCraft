package media

import "testing"

func FuzzParseDimensions(f *testing.F) {
	seeds := []string{
		"",
		"thumb",
		"avatar",
		"sm",
		"md",
		"lg",
		"xl",
		"raw",
		"original",
		"800x600",
		"1200x900",
		"99999999x99999999",
		"-1x-1",
		"0x0",
		"150x150",
		"../etc/passwd",
	}
	for _, s := range seeds {
		f.Add(s, 1920, 1080)
	}

	f.Fuzz(func(t *testing.T, sizeStr string, srcW int, srcH int) {
		w, h := ParseDimensions(sizeStr)
		aw, ah, ok := ParseAllowedDimensions(sizeStr)
		if !ok {
			if w != 0 || h != 0 {
				t.Fatalf("disallowed size %q returned non-zero (%d,%d)", sizeStr, w, h)
			}
			return
		}
		if aw < 0 || ah < 0 || aw > MaxThumbnailDimension || ah > MaxThumbnailDimension {
			t.Fatalf("allowed dimensions (%d,%d) exceed MaxThumbnailDimension=%d", aw, ah, MaxThumbnailDimension)
		}
		if w != aw || h != ah {
			t.Fatalf("ParseDimensions(%q)=(%d,%d) != ParseAllowedDimensions=(%d,%d)", sizeStr, w, h, aw, ah)
		}
		if aw > 0 && ah > 0 && srcW > 0 && srcH > 0 && srcW <= 100000 && srcH <= 100000 {
			rw, rh := fitWithinBounds(srcW, srcH, aw, ah)
			if rw < 1 || rh < 1 || rw > aw || rh > ah {
				t.Fatalf("fitWithinBounds(%d,%d,%d,%d) out of bounds: (%d,%d)", srcW, srcH, aw, ah, rw, rh)
			}
		}
	})
}

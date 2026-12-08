package media

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"testing"
)

func BenchmarkParseAllowedDimensions(b *testing.B) {
	sizes := []string{"thumb", "md", "lg", "800x600", "invalid"}
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		_, _, _ = ParseAllowedDimensions(sizes[i%len(sizes)])
	}
}

func BenchmarkFitWithinBounds(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		w, h := fitWithinBounds(3840, 2160, 1200, 800)
		if w == 0 || h == 0 {
			b.Fatal("unexpected zero dimensions")
		}
	}
}

func BenchmarkGetOrGenerateThumbnail_CacheHit(b *testing.B) {
	svc, err := NewService(b.TempDir())
	if err != nil {
		b.Fatalf("NewService: %v", err)
	}

	root, err := os.OpenRoot(svc.OriginalsDir())
	if err != nil {
		b.Fatalf("OpenRoot: %v", err)
	}
	f, err := root.Create("bench.png")
	if err != nil {
		_ = root.Close()
		b.Fatalf("create bench.png: %v", err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 320, 240))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	if err := png.Encode(f, img); err != nil {
		_ = f.Close()
		_ = root.Close()
		b.Fatalf("png.Encode: %v", err)
	}
	_ = f.Close()
	_ = root.Close()

	// Warm cache before timing
	if _, err := svc.GetOrGenerateThumbnail("thumb", "bench.png"); err != nil {
		b.Fatalf("warmup thumbnail: %v", err)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		p, err := svc.GetOrGenerateThumbnail("thumb", "bench.png")
		if err != nil || p == "" {
			b.Fatalf("GetOrGenerateThumbnail: %v", err)
		}
	}
}

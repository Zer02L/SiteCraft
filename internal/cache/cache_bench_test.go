package cache_test

import (
	"testing"

	"sitecraft/internal/cache"
	"sitecraft/internal/models"
)

func BenchmarkStore_GetSettings(b *testing.B) {
	store := &cache.Store{}
	store.SetSettings(models.SiteSettings{
		ID:       "default_settings",
		SiteName: "SiteCraft Bench",
		Theme:    "tech",
	})
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, ok := store.GetSettings(); !ok {
			b.Fatal("expected cached settings")
		}
	}
}

func BenchmarkStore_GetBlocks(b *testing.B) {
	store := &cache.Store{}
	store.SetBlocks([]models.PageBlock{
		{ID: "b1", Type: "hero", Title: "Hero", Order: 1, Active: true},
		{ID: "b2", Type: "services", Title: "Services", Order: 2, Active: true},
		{ID: "b3", Type: "booking", Title: "Booking", Order: 3, Active: true},
	})
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		blocks, ok := store.GetBlocks()
		if !ok || len(blocks) != 3 {
			b.Fatal("expected 3 cached blocks")
		}
	}
}

func BenchmarkStore_LookupRedirect(b *testing.B) {
	store := &cache.Store{}
	store.SetRedirects(map[string]models.RedirectRule{
		"/old-pricing":  {ID: "r1", SourcePath: "/old-pricing", TargetPath: "/#services", StatusCode: 301},
		"/legacy-blog/": {ID: "r2", SourcePath: "/legacy-blog/", TargetPath: "/blog", StatusCode: 301},
	})

	b.Run("Hit", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			r, found, loaded := store.LookupRedirect("/old-pricing", "/old-pricing?utm_source=ads")
			if !loaded || !found || r.TargetPath == "" {
				b.Fatal("expected redirect hit")
			}
		}
	})

	b.Run("Miss", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_, found, loaded := store.LookupRedirect("/missing-route", "/missing-route")
			if !loaded || found {
				b.Fatal("expected redirect miss")
			}
		}
	})

	b.Run("ParallelHit", func(b *testing.B) {
		b.ReportAllocs()
		b.RunParallel(func(pb *testing.PB) {
			for pb.Next() {
				_, found, loaded := store.LookupRedirect("/old-pricing", "/old-pricing")
				if !loaded || !found {
					b.Fatal("expected parallel redirect hit")
				}
			}
		})
	})
}

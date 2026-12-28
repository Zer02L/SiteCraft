package server

import (
	"fmt"
	"testing"
	"time"
)

func TestIPRateLimiter_EvictsEarliestExpiringUnderFlood(t *testing.T) {
	now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	rl := newIPRateLimiter(1, time.Minute)
	rl.now = func() time.Time { return now }

	// Seed oldest entries first, then newest abuser IP at the end of the window.
	for i := 0; i < maxRateLimiterEntries-1; i++ {
		rl.entries[fmt.Sprintf("10.0.%d.%d", i/256, i%256)] = &rateLimitEntry{
			count:   1,
			resetAt: now.Add(time.Duration(i+1) * time.Millisecond),
		}
	}
	freshIP := "198.51.100.250"
	rl.entries[freshIP] = &rateLimitEntry{
		count:   1,
		resetAt: now.Add(time.Minute),
	}

	// Trigger flood eviction via a new IP.
	if ok, _ := rl.Allow("203.0.113.99"); !ok {
		t.Fatalf("expected new IP to be allowed")
	}
	// Fresh abusive IP must still be retained and blocked.
	if ok, _ := rl.Allow(freshIP); ok {
		t.Fatalf("expected freshest blocked IP %s to remain blocked after eviction", freshIP)
	}
	// Earliest-expiring entry must have been evicted.
	if _, exists := rl.entries["10.0.0.0"]; exists {
		t.Fatalf("expected earliest-expiring entry to be evicted first")
	}
}

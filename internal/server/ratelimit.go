package server

import (
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const maxRateLimiterEntries = 10000

type rateLimitEntry struct {
	count   int
	resetAt time.Time
}

type ipRateLimiter struct {
	mu          sync.Mutex
	limit       int
	window      time.Duration
	now         func() time.Time
	entries     map[string]*rateLimitEntry
	lastCleanup time.Time
}

func newIPRateLimiter(limit int, window time.Duration) *ipRateLimiter {
	now := time.Now
	return &ipRateLimiter{
		limit:       limit,
		window:      window,
		now:         now,
		entries:     make(map[string]*rateLimitEntry),
		lastCleanup: now(),
	}
}

func extractClientIP(r *http.Request) string {
	addr := strings.TrimSpace(r.RemoteAddr)
	if host, _, err := net.SplitHostPort(addr); err == nil && host != "" {
		return host
	}
	if addr == "" {
		return "unknown"
	}
	return addr
}

// Allow increments the counter for ip and returns whether the request is allowed plus retry delay.
func (rl *ipRateLimiter) Allow(ip string) (bool, time.Duration) {
	if rl == nil || rl.limit <= 0 {
		return true, 0
	}
	if ip == "" {
		ip = "unknown"
	}

	now := rl.now()

	rl.mu.Lock()
	defer rl.mu.Unlock()

	if now.Sub(rl.lastCleanup) >= rl.window || len(rl.entries) >= maxRateLimiterEntries {
		for k, e := range rl.entries {
			if !now.Before(e.resetAt) {
				delete(rl.entries, k)
			}
		}
		rl.lastCleanup = now
		// Evict arbitrary excess if still above cap under flood.
		if len(rl.entries) >= maxRateLimiterEntries {
			for k := range rl.entries {
				delete(rl.entries, k)
				if len(rl.entries) < maxRateLimiterEntries/2 {
					break
				}
			}
		}
	}

	entry, ok := rl.entries[ip]
	if !ok || !now.Before(entry.resetAt) {
		rl.entries[ip] = &rateLimitEntry{
			count:   1,
			resetAt: now.Add(rl.window),
		}
		return true, 0
	}

	if entry.count >= rl.limit {
		retryAfter := entry.resetAt.Sub(now)
		if retryAfter < time.Second {
			retryAfter = time.Second
		}
		return false, retryAfter
	}

	entry.count++
	return true, 0
}

// Middleware enforces the IP rate limit and returns HTTP 429 when exceeded.
func (rl *ipRateLimiter) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		allowed, retryAfter := rl.Allow(extractClientIP(r))
		if !allowed {
			secs := max(1, int(retryAfter.Seconds()))
			w.Header().Set("Retry-After", strconv.Itoa(secs))
			if r.Header.Get("HX-Request") == "true" {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = w.Write([]byte(`<div class="p-4 rounded-xl bg-red-500/10 border border-red-500/20 text-red-400 text-xs font-semibold">Слишком много запросов. Повторите попытку позже.</div>`))
				return
			}
			http.Error(w, "Too many requests. Please try again later.", http.StatusTooManyRequests)
			return
		}
		next.ServeHTTP(w, r)
	})
}

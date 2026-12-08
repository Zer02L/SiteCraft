//go:build e2e

package e2e_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/chromedp"
)

func TestE2EResponsiveAndZIndex(t *testing.T) {
	srv := startTestServer(t, "presets/b2b_legal.json")

	viewports := []struct {
		name   string
		width  int
		height int
	}{
		{name: "mobile_390", width: 390, height: 844},
		{name: "tablet_768", width: 768, height: 1024},
		{name: "desktop_1440", width: 1440, height: 900},
	}

	routes := []string{"/", "/blog", "/shop"}

	for _, vp := range viewports {
		t.Run(vp.name, func(t *testing.T) {
			sess := newBrowserTab(t, vp.width, vp.height, true)

			for _, route := range routes {
				if err := chromedp.Do(sess.Ctx,
					chromedp.Navigate(srv.BaseURL+route),
					chromedp.WaitVisible(chromedp.CSS("header")),
				); err != nil {
					t.Fatalf("navigate %s at %dx%d: %v", route, vp.width, vp.height, err)
				}

				type overflowCheck struct {
					ScrollWidth int      `json:"scrollWidth"`
					InnerWidth  int      `json:"innerWidth"`
					Culprits    []string `json:"culprits"`
				}
				ov, err := chromedp.Run(sess.Ctx, chromedp.Evaluate[overflowCheck](`(() => {
					const w = window.innerWidth;
					const sw = document.documentElement.scrollWidth;
					const culprits = [];
					if (sw > w) {
						for (const el of document.querySelectorAll('body *')) {
							const r = el.getBoundingClientRect();
							if (r.width > 0 && (r.right > w + 1 || el.scrollWidth > w + 1)) {
								culprits.push(el.tagName.toLowerCase() + (el.id ? '#' + el.id : '') + '.' + (typeof el.className === 'string' ? el.className.split(/\s+/).slice(0, 4).join('.') : '') + ' right=' + Math.round(r.right) + ' sw=' + el.scrollWidth);
								if (culprits.length >= 8) break;
							}
						}
					}
					return { scrollWidth: sw, innerWidth: w, culprits };
				})()`))
				if err != nil {
					t.Fatalf("evaluate overflow on %s: %v", route, err)
				}
				if ov.ScrollWidth > ov.InnerWidth {
					t.Fatalf("horizontal overflow on %s at %dx%d: scrollWidth=%d > innerWidth=%d; culprits=%v", route, vp.width, vp.height, ov.ScrollWidth, ov.InnerWidth, ov.Culprits)
				}
			}

			// Verify A11y bar + sticky Header do not collide on scroll on /.
			if err := chromedp.Do(sess.Ctx,
				chromedp.Navigate(srv.BaseURL+"/"),
				chromedp.WaitVisible(chromedp.CSS("header")),
			); err != nil {
				t.Fatalf("navigate / for a11y layout check: %v", err)
			}

			type collisionCheck struct {
				A11yBottom float64 `json:"a11yBottom"`
				HeaderTop  float64 `json:"headerTop"`
				Overlaps   bool    `json:"overlaps"`
			}
			col, err := chromedp.Run(sess.Ctx, chromedp.Evaluate[collisionCheck](`(() => {
				if (window.A11Y && !window.A11Y.active) window.A11Y.toggle();
				window.scrollTo(0, 400);
				const bar = document.getElementById('a11y-toolbar');
				const hdr = document.querySelector('header');
				if (!bar || !hdr) return { overlaps: true };
				const b = bar.getBoundingClientRect();
				const h = hdr.getBoundingClientRect();
				const overlaps = (b.bottom > h.top + 1) && (b.top < h.bottom - 1);
				return { a11yBottom: b.bottom, headerTop: h.top, overlaps };
			})()`))
			if err != nil {
				t.Fatalf("a11y collision check failed: %v", err)
			}
			if col.Overlaps {
				t.Fatalf("a11y-toolbar overlaps header on scroll at %dx%d: %+v", vp.width, vp.height, col)
			}

			// Reset a11y state for subsequent mobile drawer check.
			_, _ = chromedp.Run(sess.Ctx, chromedp.Evaluate[bool](`(() => {
				if (window.A11Y && window.A11Y.active) window.A11Y.toggle();
				window.scrollTo(0, 0);
				return true;
			})()`))

			if vp.width == 390 {
				if err := chromedp.Do(sess.Ctx,
					chromedp.Click(chromedp.CSS(`button[aria-label="Меню навигации"]`)),
				); err != nil {
					t.Fatalf("click mobile menu button: %v", err)
				}

				if err := evalBoolWithRetry(sess.Ctx, `(() => {
					const drawer = document.querySelector('header [data-mobile-drawer="1"]');
					if (!drawer) return false;
					const r = drawer.getBoundingClientRect();
					return r.height > 40 && r.right <= window.innerWidth + 1 && document.documentElement.scrollWidth <= window.innerWidth;
				})()`, 3*time.Second); err != nil {
					t.Fatalf("mobile menu drawer layout assertion failed: %v", err)
				}
			}
		})
	}
}

func TestE2EReducedMotion(t *testing.T) {
	srv := startTestServer(t, "presets/test_all_modules.json")
	sess := newBrowserTab(t, 1440, 900, true)

	if err := chromedp.Do(sess.Ctx, chromedp.Func(func(ctx context.Context, target *chromedp.Target) error {
		_, err := cdp.Call(ctx, target, emulation.SetEmulatedMedia, emulation.SetEmulatedMediaParams{
			Features: []*emulation.MediaFeature{
				{Name: "prefers-reduced-motion", Value: "reduce"},
			},
		})
		return err
	})); err != nil {
		t.Fatalf("failed to emulate prefers-reduced-motion: %v", err)
	}

	if err := chromedp.Do(sess.Ctx,
		chromedp.Navigate(srv.BaseURL+"/"),
		chromedp.WaitVisible(chromedp.CSS("h1")),
	); err != nil {
		t.Fatalf("navigate / under reduced motion: %v", err)
	}

	type motionReport struct {
		MediaMatches      bool   `json:"mediaMatches"`
		MotionEnabled     bool   `json:"motionEnabled"`
		HiddenReveals     int    `json:"hiddenReveals"`
		ScrollProgressAni string `json:"scrollProgressAni"`
		PulseGlowAni      string `json:"pulseGlowAni"`
	}
	rep, err := chromedp.Run(sess.Ctx, chromedp.Evaluate[motionReport](`(() => {
		const reveals = Array.from(document.querySelectorAll('[data-reveal]'));
		const hidden = reveals.filter(el => parseFloat(getComputedStyle(el).opacity) < 0.99);
		const prog = document.querySelector('.scroll-progress-bar');
		const glow = document.querySelector('.animate-pulse-glow');
		return {
			mediaMatches: window.matchMedia('(prefers-reduced-motion: reduce)').matches,
			motionEnabled: window.SiteTokens ? window.SiteTokens.motionEnabled() : true,
			hiddenReveals: hidden.length,
			scrollProgressAni: prog ? getComputedStyle(prog).animationName : 'none',
			pulseGlowAni: glow ? getComputedStyle(glow).animationName : 'none',
		};
	})()`))
	if err != nil {
		t.Fatalf("evaluate reduced-motion report: %v", err)
	}

	if !rep.MediaMatches || rep.MotionEnabled {
		t.Fatalf("reduced-motion media query not respected: %+v", rep)
	}
	if rep.HiddenReveals > 0 {
		t.Fatalf("expected 0 hidden [data-reveal] elements under reduced motion, got %d", rep.HiddenReveals)
	}
	if rep.ScrollProgressAni != "none" || rep.PulseGlowAni != "none" {
		t.Fatalf("expected animations disabled under reduced motion, got scrollProgress=%q pulseGlow=%q", rep.ScrollProgressAni, rep.PulseGlowAni)
	}
	_ = fmt.Sprintf("reduced motion verified: %+v", rep)
}

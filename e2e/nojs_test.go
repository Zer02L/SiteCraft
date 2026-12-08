//go:build e2e

package e2e_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/chromedp"
)

func TestE2EProgressiveEnhancementNoJS(t *testing.T) {
	srv := startTestServer(t, "presets/b2b_legal.json")
	sess := newBrowserTab(t, 1280, 900, true)

	if err := chromedp.Do(sess.Ctx, chromedp.Func(func(ctx context.Context, target *chromedp.Target) error {
		_, err := cdp.Call(ctx, target, emulation.SetScriptExecutionDisabled, emulation.SetScriptExecutionDisabledParams{
			Value: true,
		})
		return err
	})); err != nil {
		t.Fatalf("failed to disable script execution: %v", err)
	}

	if err := chromedp.Do(sess.Ctx,
		chromedp.Navigate(srv.BaseURL+"/"),
		chromedp.WaitVisible(chromedp.CSS("h1")),
	); err != nil {
		t.Fatalf("failed to load / with JS disabled: %v", err)
	}

	// Verify page JS frameworks did not execute, while content & [data-reveal] remain immediately visible.
	type noJSCheck struct {
		AlpineUndefined bool   `json:"alpineUndefined"`
		HTMXUndefined   bool   `json:"htmxUndefined"`
		H1Opacity       string `json:"h1Opacity"`
		HiddenReveals   int    `json:"hiddenReveals"`
		TotalReveals    int    `json:"totalReveals"`
	}
	check, err := chromedp.Run(sess.Ctx, chromedp.Evaluate[noJSCheck](`(() => {
		const h1 = document.querySelector('h1');
		const reveals = Array.from(document.querySelectorAll('[data-reveal]'));
		const hidden = reveals.filter(el => parseFloat(getComputedStyle(el).opacity) < 0.99);
		return {
			alpineUndefined: typeof window.Alpine === 'undefined',
			htmxUndefined: typeof window.htmx === 'undefined',
			h1Opacity: h1 ? getComputedStyle(h1).opacity : '',
			hiddenReveals: hidden.length,
			totalReveals: reveals.length,
		};
	})()`))
	if err != nil {
		t.Fatalf("evaluate No-JS DOM state: %v", err)
	}
	if !check.AlpineUndefined || !check.HTMXUndefined {
		t.Fatalf("expected Alpine and HTMX to be undefined with JS disabled: %+v", check)
	}
	if check.H1Opacity != "1" {
		t.Fatalf("expected visible h1 opacity=1 without JS, got %q", check.H1Opacity)
	}
	if check.TotalReveals == 0 || check.HiddenReveals > 0 {
		t.Fatalf("expected all [data-reveal] elements visible via <noscript> without JS, got total=%d hidden=%d", check.TotalReveals, check.HiddenReveals)
	}

	// Native navigation link to /blog must work without JS.
	if err := chromedp.Do(sess.Ctx,
		chromedp.WaitVisible(chromedp.CSS(`header nav a[href="/blog"]`)),
		chromedp.Click(chromedp.CSS(`header nav a[href="/blog"]`)),
		chromedp.WaitVisible(chromedp.CSS("#blog-posts-container")),
	); err != nil {
		t.Fatalf("navigation to /blog failed without JS: %v", err)
	}

	// Return to / and submit booking lead form via standard POST (no HTMX/Alpine).
	if err := chromedp.Do(sess.Ctx,
		chromedp.Navigate(srv.BaseURL+"/"),
		chromedp.WaitVisible(chromedp.CSS(`#booking form[action="/api/leads"]`)),
		chromedp.SendKeys(chromedp.CSS(`#booking input[name="name"]`), "NoJS Клиент"),
		chromedp.SendKeys(chromedp.CSS(`#booking input[name="phone"]`), "+79991112233"),
	); err != nil {
		t.Fatalf("failed to fill booking form without JS: %v", err)
	}

	// Ensure consent checkbox is checked and submit natively.
	if _, err := chromedp.Run(sess.Ctx, chromedp.Evaluate[bool](`(() => {
		const cb = document.querySelector('#booking input[name="consent"]');
		if (cb) cb.checked = true;
		return true;
	})()`)); err != nil {
		t.Fatalf("failed to check consent checkbox: %v", err)
	}

	if err := chromedp.Do(sess.Ctx,
		chromedp.Click(chromedp.CSS(`#booking form[action="/api/leads"] button[type="submit"]`)),
		chromedp.WaitVisible(chromedp.CSS(`[data-component="LeadSuccessPartial"]`)),
	); err != nil {
		t.Fatalf("native POST lead submission failed without JS: %v", err)
	}

	if err := evalBoolWithRetry(sess.Ctx, `window.location.pathname === '/api/leads'`, 5*time.Second); err != nil {
		t.Fatalf("expected native form POST navigation to /api/leads: %v", err)
	}

	reply, err := chromedp.Run(sess.Ctx, chromedp.Text(chromedp.CSS(`[data-component="LeadSuccessPartial"]`)))
	if err != nil || !strings.Contains(reply, "NoJS Клиент") {
		t.Fatalf("unexpected No-JS lead confirmation %q: %v", reply, err)
	}
}

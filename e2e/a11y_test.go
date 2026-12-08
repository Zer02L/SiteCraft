//go:build e2e

package e2e_test

import (
	_ "embed"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

//go:embed vendor/axe.min.js
var axeSource string

type axeNode struct {
	Target         []string `json:"target"`
	FailureSummary string   `json:"failureSummary"`
}

type axeViolation struct {
	ID      string    `json:"id"`
	Impact  string    `json:"impact"`
	Help    string    `json:"help"`
	HelpURL string    `json:"helpUrl"`
	Nodes   []axeNode `json:"nodes"`
}

func runAxeAudit(t *testing.T, sess *browserSession, label string) {
	t.Helper()

	hasAxe, err := chromedp.Run(sess.Ctx, chromedp.Evaluate[bool](`typeof window.axe === 'object'`))
	if err != nil {
		t.Fatalf("[%s] failed checking window.axe: %v", label, err)
	}
	if !hasAxe {
		if _, err := chromedp.Run(sess.Ctx, chromedp.Evaluate[chromedp.Void](axeSource)); err != nil {
			t.Fatalf("[%s] failed injecting axe.min.js: %v", label, err)
		}
	}

	violations, err := chromedp.Run(sess.Ctx, chromedp.Evaluate[[]axeViolation](`axe.run(document, {
		runOnly: {
			type: 'tag',
			values: ['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa']
		}
	}).then(res => res.violations.map(v => ({
		id: v.id,
		impact: v.impact || '',
		help: v.help,
		helpUrl: v.helpUrl,
		nodes: v.nodes.map(n => ({
			target: n.target.map(String),
			failureSummary: n.failureSummary || ''
		}))
	})))`, chromedp.EvalAwaitPromise))
	if err != nil {
		t.Fatalf("[%s] axe.run failed: %v", label, err)
	}

	var blocking []string
	for _, v := range violations {
		if v.Impact == "critical" || v.Impact == "serious" {
			var details []string
			for _, n := range v.Nodes {
				details = append(details, fmt.Sprintf("%s :: %s", strings.Join(n.Target, " > "), strings.ReplaceAll(n.FailureSummary, "\n", " | ")))
			}
			blocking = append(blocking, fmt.Sprintf("- [%s] %s (%s) (%s):\n    %s", v.Impact, v.ID, v.Help, v.HelpURL, strings.Join(details, "\n    ")))
		} else {
			t.Logf("[%s] non-blocking axe finding [%s] %s (%d nodes): %s", label, v.Impact, v.ID, len(v.Nodes), v.Help)
		}
	}

	if len(blocking) > 0 {
		t.Errorf("[%s] found %d critical/serious WCAG 2.1 AA violations:\n%s", label, len(blocking), strings.Join(blocking, "\n"))
	}
}

func TestE2EAccessibilityAxe(t *testing.T) {
	t.Run("LegalPreset_Light_Dark_GOST_Blog_AdminLogin", func(t *testing.T) {
		srv := startTestServer(t, "presets/b2b_legal.json")
		sess := newBrowserTab(t, 1280, 900, true)

		if err := chromedp.Do(sess.Ctx,
			chromedp.Navigate(srv.BaseURL+"/"),
			chromedp.WaitVisible(chromedp.CSS("h1")),
		); err != nil {
			t.Fatalf("navigate /: %v", err)
		}
		runAxeAudit(t, sess, "home_light")

		// Switch to dark theme and allow CSS color transitions to settle
		if _, err := chromedp.Run(sess.Ctx, chromedp.Evaluate[bool](`(() => {
			document.documentElement.setAttribute('data-theme', 'main-night');
			return true;
		})()`)); err != nil {
			t.Fatalf("switch to dark theme: %v", err)
		}
		time.Sleep(350 * time.Millisecond)
		runAxeAudit(t, sess, "home_dark")

		// Restore light theme, enable ГОСТ Р 52872-2019 a11y mode and test all 3 color schemes
		if _, err := chromedp.Run(sess.Ctx, chromedp.Evaluate[bool](`(() => {
			document.documentElement.setAttribute('data-theme', 'legal');
			if (window.A11Y && !window.A11Y.active) window.A11Y.toggle();
			return true;
		})()`)); err != nil {
			t.Fatalf("enable A11Y mode: %v", err)
		}

		for _, scheme := range []string{"black-on-white", "white-on-black", "blue-on-cyan"} {
			if _, err := chromedp.Run(sess.Ctx, chromedp.Evaluate[bool](fmt.Sprintf(`(() => {
				window.A11Y.setColorScheme(%q);
				return true;
			})()`, scheme))); err != nil {
				t.Fatalf("set A11Y scheme %s: %v", scheme, err)
			}
			runAxeAudit(t, sess, "home_a11y_"+scheme)
		}

		// Turn off A11Y mode before visiting /blog and /admin/login
		_, _ = chromedp.Run(sess.Ctx, chromedp.Evaluate[bool](`(() => {
			if (window.A11Y && window.A11Y.active) window.A11Y.toggle();
			return true;
		})()`))

		if err := chromedp.Do(sess.Ctx,
			chromedp.Navigate(srv.BaseURL+"/blog"),
			chromedp.WaitVisible(chromedp.CSS("#blog-posts-container")),
		); err != nil {
			t.Fatalf("navigate /blog: %v", err)
		}
		runAxeAudit(t, sess, "blog")

		if err := chromedp.Do(sess.Ctx,
			chromedp.Navigate(srv.BaseURL+"/admin/login"),
			chromedp.WaitVisible(chromedp.CSS("#login-password")),
		); err != nil {
			t.Fatalf("navigate /admin/login: %v", err)
		}
		runAxeAudit(t, sess, "admin_login")
	})

	t.Run("FullSuitePreset_Shop", func(t *testing.T) {
		srv := startTestServer(t, "presets/test_all_modules.json")
		sess := newBrowserTab(t, 1280, 900, true)

		if err := chromedp.Do(sess.Ctx,
			chromedp.Navigate(srv.BaseURL+"/shop"),
			chromedp.WaitVisible(chromedp.CSS("h1")),
		); err != nil {
			t.Fatalf("navigate /shop: %v", err)
		}
		runAxeAudit(t, sess, "shop")
	})
}

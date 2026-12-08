//go:build e2e

package e2e_test

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

func httpGetStatusAndBody(t *testing.T, targetURL string) (int, string) {
	t.Helper()
	client := &http.Client{Timeout: 5 * time.Second}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, targetURL, nil)
	if err != nil {
		t.Fatalf("new request %s: %v", targetURL, err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", targetURL, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body %s: %v", targetURL, err)
	}
	return resp.StatusCode, string(body)
}

func TestE2EFunctionalFlows(t *testing.T) {
	srv := startTestServer(t, "presets/test_all_modules.json")
	sess := newBrowserTab(t, 1440, 900, true)
	enableAutoAcceptDialogs(t, sess.Ctx)

	t.Run("Storefront_Blog_Shop", func(t *testing.T) {
		if err := chromedp.Do(sess.Ctx,
			chromedp.Navigate(srv.BaseURL+"/"),
			chromedp.WaitVisible(chromedp.CSS("h1")),
			chromedp.WaitReady(chromedp.CSS(`[data-block="hero"]`)),
			chromedp.WaitVisible(chromedp.CSS("#services")),
			chromedp.WaitVisible(chromedp.CSS("#booking")),
		); err != nil {
			t.Fatalf("home page failed to load: %v", err)
		}

		if err := evalBoolWithRetry(sess.Ctx, `typeof window.Alpine === 'object' && typeof window.htmx === 'object'`, 5*time.Second); err != nil {
			t.Fatalf("Alpine/HTMX failed to initialize: %v", err)
		}

		if err := chromedp.Do(sess.Ctx,
			chromedp.Navigate(srv.BaseURL+"/blog"),
			chromedp.WaitVisible(chromedp.CSS("#blog-posts-container")),
		); err != nil {
			t.Fatalf("blog page failed to load: %v", err)
		}

		if err := chromedp.Do(sess.Ctx,
			chromedp.Navigate(srv.BaseURL+"/shop"),
			chromedp.WaitVisible(chromedp.CSS("h1")),
		); err != nil {
			t.Fatalf("shop page failed to load: %v", err)
		}
		if err := evalBoolWithRetry(sess.Ctx, `document.body.innerText.includes('В корзину')`, 3*time.Second); err != nil {
			t.Fatalf("shop catalog missing service CTA: %v", err)
		}
	})

	t.Run("Lead_Submission_And_Honeypot", func(t *testing.T) {
		if err := chromedp.Do(sess.Ctx,
			chromedp.Navigate(srv.BaseURL+"/"),
			chromedp.WaitVisible(chromedp.CSS(`#booking form[action="/api/leads"]`)),
		); err != nil {
			t.Fatalf("navigate home for lead form: %v", err)
		}

		// Select first available booking time slot required by Alpine booking validator.
		clickedSlot, err := chromedp.Run(sess.Ctx, chromedp.Evaluate[bool](`(() => {
			const btns = Array.from(document.querySelectorAll('#booking button:not([disabled])'));
			const slot = btns.find(b => /^\d{2}:\d{2}$/.test(b.textContent.trim()));
			if (!slot) return false;
			slot.click();
			return true;
		})()`))
		if err != nil || !clickedSlot {
			t.Fatalf("failed to pick free booking slot (clicked=%v, err=%v)", clickedSlot, err)
		}

		if err := chromedp.Do(sess.Ctx,
			chromedp.SendKeys(chromedp.CSS(`#booking input[name="name"]`), "E2E Тест Лид"),
			chromedp.SendKeys(chromedp.CSS(`#booking input[name="phone"]`), "9991234567"),
			chromedp.Click(chromedp.CSS(`#booking form[action="/api/leads"] button[type="submit"]`)),
			chromedp.WaitVisible(chromedp.CSS(`#booking-response [data-component="LeadSuccessPartial"]`)),
		); err != nil {
			t.Fatalf("lead form submission failed: %v", err)
		}

		leadReply, err := chromedp.Run(sess.Ctx, chromedp.Text(chromedp.CSS(`#booking-response [data-component="LeadSuccessPartial"]`)))
		if err != nil || !strings.Contains(leadReply, "E2E Тест Лид") {
			t.Fatalf("unexpected lead confirmation %q: %v", leadReply, err)
		}

		// Verify honeypot submission returns 200 silently without persisting a lead.
		form := url.Values{
			"name":                {"SpamBot"},
			"phone":               {"+79990000000"},
			"company_website_url": {"https://spam.invalid"},
		}
		client := &http.Client{Timeout: 5 * time.Second}
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.BaseURL+"/api/leads", strings.NewReader(form.Encode()))
		if err != nil {
			t.Fatalf("honeypot request build: %v", err)
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("honeypot POST failed: %v", err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200 for honeypot POST, got %d", resp.StatusCode)
		}
	})

	t.Run("Cart_Checkout_Flow", func(t *testing.T) {
		if err := chromedp.Do(sess.Ctx,
			chromedp.Navigate(srv.BaseURL+"/"),
			chromedp.WaitVisible(chromedp.CSS(`section#services button[title="Выбрать услугу"]`)),
			chromedp.Click(chromedp.CSS(`section#services button[title="Выбрать услугу"]`)),
			chromedp.WaitVisible(chromedp.CSS(`form[hx-post="/api/cart/checkout"] input[name="name"]`)),
		); err != nil {
			t.Fatalf("failed to open cart drawer from services: %v", err)
		}

		if err := evalBoolWithRetry(sess.Ctx, `Alpine.store('cart').count() === 1`, 3*time.Second); err != nil {
			t.Fatalf("cart item was not added: %v", err)
		}

		if err := chromedp.Do(sess.Ctx,
			chromedp.SendKeys(chromedp.CSS(`form[hx-post="/api/cart/checkout"] input[name="name"]`), "E2E Покупатель"),
			chromedp.SendKeys(chromedp.CSS(`form[hx-post="/api/cart/checkout"] input[name="phone"]`), "+7 (999) 555-44-33"),
			chromedp.Click(chromedp.CSS(`form[hx-post="/api/cart/checkout"] button[type="submit"]`)),
			chromedp.WaitVisible(chromedp.CSS(`#cart-drawer-content [data-component="CheckoutSuccessPartial"]`)),
		); err != nil {
			t.Fatalf("cart checkout failed: %v", err)
		}

		checkoutText, err := chromedp.Run(sess.Ctx, chromedp.Text(chromedp.CSS(`#cart-drawer-content [data-component="CheckoutSuccessPartial"]`)))
		if err != nil || !strings.Contains(checkoutText, "Заказ") {
			t.Fatalf("unexpected checkout confirmation %q: %v", checkoutText, err)
		}
	})

	t.Run("Admin_Auth_CSRF_And_Leads", func(t *testing.T) {
		noRedirectClient := &http.Client{
			Timeout: 5 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}

		reqAdmin, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.BaseURL+"/admin", nil)
		if err != nil {
			t.Fatalf("request /admin: %v", err)
		}
		respAdmin, err := noRedirectClient.Do(reqAdmin)
		if err != nil {
			t.Fatalf("GET /admin: %v", err)
		}
		_ = respAdmin.Body.Close()
		if respAdmin.StatusCode != http.StatusSeeOther && respAdmin.StatusCode != http.StatusFound {
			t.Fatalf("expected redirect for unauthenticated /admin, got %d", respAdmin.StatusCode)
		}

		csrfBody := url.Values{"password": {srv.AdminPass}}.Encode()
		reqNoCSRF, err := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.BaseURL+"/admin/login", strings.NewReader(csrfBody))
		if err != nil {
			t.Fatalf("request POST /admin/login: %v", err)
		}
		reqNoCSRF.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		respNoCSRF, err := noRedirectClient.Do(reqNoCSRF)
		if err != nil {
			t.Fatalf("POST /admin/login without CSRF: %v", err)
		}
		_ = respNoCSRF.Body.Close()
		if respNoCSRF.StatusCode != http.StatusBadRequest && respNoCSRF.StatusCode != http.StatusForbidden {
			t.Fatalf("expected 400/403 for login without CSRF token, got %d", respNoCSRF.StatusCode)
		}

		if err := chromedp.Do(sess.Ctx,
			chromedp.Navigate(srv.BaseURL+"/admin/login"),
			chromedp.WaitVisible(chromedp.CSS("#login-password")),
			chromedp.SendKeys(chromedp.CSS("#login-password"), srv.AdminPass),
			chromedp.Click(chromedp.CSS(`form[action="/client/login"] button[type="submit"]`)),
			chromedp.WaitVisible(chromedp.CSS("#admin-tab-content")),
		); err != nil {
			t.Fatalf("admin login failed: %v", err)
		}

		if err := evalBoolWithRetry(sess.Ctx, `window.location.pathname === '/admin'`, 5*time.Second); err != nil {
			t.Fatalf("did not land on /admin: %v", err)
		}

		if err := evalBoolWithRetry(sess.Ctx, `document.getElementById('leads-table-body') && document.getElementById('leads-table-body').innerText.includes('E2E Тест Лид')`, 5*time.Second); err != nil {
			t.Fatalf("legitimate lead not visible in admin leads tab: %v", err)
		}
		hasSpam, err := chromedp.Run(sess.Ctx, chromedp.Evaluate[bool](`document.getElementById('leads-table-body').innerText.includes('SpamBot')`))
		if err != nil || hasSpam {
			t.Fatalf("honeypot spam lead leaked into admin leads (hasSpam=%v, err=%v)", hasSpam, err)
		}
	})

	t.Run("Admin_Article_CRUD", func(t *testing.T) {
		const articleSlug = "e2e-test-article"

		if err := chromedp.Do(sess.Ctx,
			chromedp.Click(chromedp.CSS(`aside button[hx-get$="/tab/articles"]`)),
			chromedp.WaitVisible(chromedp.CSS(`button[hx-get="/admin/articles/new"]`)),
		); err != nil {
			t.Fatalf("failed to open articles tab: %v", err)
		}
		// Allow HTMX innerHTML View Transition (220ms) and htmx processing to settle before clicking.
		time.Sleep(350 * time.Millisecond)

		if err := chromedp.Do(sess.Ctx,
			chromedp.Click(chromedp.CSS(`button[hx-get="/admin/articles/new"]`)),
			chromedp.WaitVisible(chromedp.CSS("#article-title-input")),
		); err != nil {
			t.Fatalf("failed to open new article form: %v", err)
		}

		if err := chromedp.Do(sess.Ctx,
			chromedp.SendKeys(chromedp.CSS("#article-title-input"), "E2E Тестовая статья"),
			chromedp.SetValue(chromedp.CSS("#article-slug-input"), articleSlug),
		); err != nil {
			t.Fatalf("failed to enter article title/slug: %v", err)
		}

		if err := evalBoolWithRetry(sess.Ctx, `document.querySelector('.ql-editor') !== null`, 5*time.Second); err != nil {
			t.Fatalf("Quill editor did not initialize: %v", err)
		}

		_, err := chromedp.Run(sess.Ctx, chromedp.Evaluate[bool](fmt.Sprintf(`(() => {
			const slug = document.getElementById('article-slug-input');
			slug.value = %q;
			slug.dispatchEvent(new Event('input', { bubbles: true }));
			const ql = document.querySelector('.ql-editor');
			if (ql) ql.innerHTML = '<p>Контент статьи для E2E проверки.</p>';
			const ta = document.querySelector('textarea[name="content"]');
			if (ta) ta.value = '<p>Контент статьи для E2E проверки.</p>';
			const pub = document.getElementById('is_published');
			if (pub && !pub.checked) pub.click();
			return true;
		})()`, articleSlug)))
		if err != nil {
			t.Fatalf("failed to populate article fields: %v", err)
		}

		if err := chromedp.Do(sess.Ctx,
			chromedp.Click(chromedp.CSS(`form[hx-post="/admin/articles/save"] button[type="submit"]`)),
		); err != nil {
			t.Fatalf("failed to submit article form: %v", err)
		}

		if err := evalBoolWithRetry(sess.Ctx, fmt.Sprintf(`document.body.innerText.includes('/blog/%s') && document.body.innerText.includes('E2E Тестовая статья')`, articleSlug), 6*time.Second); err != nil {
			t.Fatalf("saved article not visible in admin table: %v", err)
		}

		status, body := httpGetStatusAndBody(t, srv.BaseURL+"/blog/"+articleSlug)
		if status != http.StatusOK || !strings.Contains(body, "E2E Тестовая статья") {
			t.Fatalf("public blog post expected 200 + title, got status=%d", status)
		}

		// Edit article
		clickedEdit, err := chromedp.Run(sess.Ctx, chromedp.Evaluate[bool](fmt.Sprintf(`(() => {
			const rows = Array.from(document.querySelectorAll('tbody tr'));
			const row = rows.find(r => r.innerText.includes('/blog/%s'));
			const btn = row && row.querySelector('button[hx-get^="/admin/articles/edit/"]');
			if (!btn) return false;
			btn.click();
			return true;
		})()`, articleSlug)))
		if err != nil || !clickedEdit {
			t.Fatalf("failed to open edit form for article (clicked=%v, err=%v)", clickedEdit, err)
		}

		if err := chromedp.Do(sess.Ctx,
			chromedp.WaitVisible(chromedp.CSS("#article-title-input")),
			chromedp.SetValue(chromedp.CSS("#article-title-input"), "E2E Обновлённая статья"),
			chromedp.Click(chromedp.CSS(`form[hx-post="/admin/articles/save"] button[type="submit"]`)),
		); err != nil {
			t.Fatalf("failed to save edited article: %v", err)
		}

		if err := evalBoolWithRetry(sess.Ctx, `document.body.innerText.includes('E2E Обновлённая статья')`, 6*time.Second); err != nil {
			t.Fatalf("updated article title missing in admin table: %v", err)
		}

		status, body = httpGetStatusAndBody(t, srv.BaseURL+"/blog/"+articleSlug)
		if status != http.StatusOK || !strings.Contains(body, "E2E Обновлённая статья") {
			t.Fatalf("public blog post did not reflect edit (status=%d)", status)
		}

		// Move article to trash -> public URL must return 404
		clickedTrash, err := chromedp.Run(sess.Ctx, chromedp.Evaluate[bool](fmt.Sprintf(`(() => {
			const rows = Array.from(document.querySelectorAll('tbody tr'));
			const row = rows.find(r => r.innerText.includes('/blog/%s'));
			const btn = row && row.querySelector('button[hx-post^="/admin/articles/trash/"]');
			if (!btn) return false;
			btn.click();
			return true;
		})()`, articleSlug)))
		if err != nil || !clickedTrash {
			t.Fatalf("failed to click trash button (clicked=%v, err=%v)", clickedTrash, err)
		}

		if err := evalBoolWithRetry(sess.Ctx, fmt.Sprintf(`!document.body.innerText.includes('/blog/%s')`, articleSlug), 6*time.Second); err != nil {
			t.Fatalf("trashed article still listed in active articles: %v", err)
		}

		status, _ = httpGetStatusAndBody(t, srv.BaseURL+"/blog/"+articleSlug)
		if status != http.StatusNotFound {
			t.Fatalf("expected 404 for trashed article, got %d", status)
		}
	})

	t.Run("Admin_Block_CRUD_And_Theme_Switch", func(t *testing.T) {
		if err := chromedp.Do(sess.Ctx,
			chromedp.Click(chromedp.CSS(`aside button[hx-get$="/tab/blocks"]`)),
			chromedp.WaitVisible(chromedp.CSS("#blocks-sortable-list")),
		); err != nil {
			t.Fatalf("failed to open blocks tab: %v", err)
		}
		time.Sleep(350 * time.Millisecond)

		// Create a new gallery block (absent from test_all_modules.json)
		_, err := chromedp.Run(sess.Ctx, chromedp.Evaluate[bool](`(() => {
			document.getElementById('new-block-dialog').showModal();
			const sel = document.getElementById('new-block-type');
			sel.value = 'gallery';
			return true;
		})()`))
		if err != nil {
			t.Fatalf("failed to open new-block-dialog: %v", err)
		}

		if err := chromedp.Do(sess.Ctx,
			chromedp.SendKeys(chromedp.CSS("#new-block-title"), "E2E Галерея Секция"),
			chromedp.SendKeys(chromedp.CSS("#new-block-content"), "Описание новой секции"),
			chromedp.Click(chromedp.CSS(`#new-block-dialog button[type="submit"]`)),
		); err != nil {
			t.Fatalf("failed to submit new block form: %v", err)
		}

		if err := evalBoolWithRetry(sess.Ctx, `document.getElementById('blocks-sortable-list') && document.getElementById('blocks-sortable-list').innerText.includes('E2E Галерея Секция')`, 6*time.Second); err != nil {
			t.Fatalf("new block missing from blocks list: %v", err)
		}

		status, homeBody := httpGetStatusAndBody(t, srv.BaseURL+"/")
		if status != http.StatusOK || !strings.Contains(homeBody, `data-block="gallery"`) {
			t.Fatalf("newly created gallery block not rendered on public home (status=%d)", status)
		}

		// Delete newly created block via popover menu
		deleted, err := chromedp.Run(sess.Ctx, chromedp.Evaluate[bool](`(() => {
			const cards = Array.from(document.querySelectorAll('#blocks-sortable-list [data-block-item]'));
			const card = cards.find(c => c.innerText.includes('E2E Галерея Секция'));
			if (!card) return false;
			const blockId = card.dataset.blockId;
			const menuBtn = card.querySelector('button[popovertarget="block-menu-' + blockId + '"]');
			if (menuBtn) menuBtn.click();
			const delBtn = document.querySelector('#block-menu-' + blockId + ' button[hx-post$="/delete"]');
			if (!delBtn) return false;
			delBtn.click();
			return true;
		})()`))
		if err != nil || !deleted {
			t.Fatalf("failed to trigger delete block (deleted=%v, err=%v)", deleted, err)
		}

		if err := evalBoolWithRetry(sess.Ctx, `document.getElementById('blocks-sortable-list') && !document.getElementById('blocks-sortable-list').innerText.includes('E2E Галерея Секция')`, 6*time.Second); err != nil {
			t.Fatalf("deleted block still present in blocks list: %v", err)
		}

		status, homeBody = httpGetStatusAndBody(t, srv.BaseURL+"/")
		if status != http.StatusOK || strings.Contains(homeBody, `data-block="gallery"`) {
			t.Fatalf("deleted gallery block still rendered on public home (status=%d)", status)
		}

		// Switch theme preset to Dark Premium
		clickedThemeTab, err := chromedp.Run(sess.Ctx, chromedp.Evaluate[bool](`(() => {
			const btns = Array.from(document.querySelectorAll('button'));
			const tabBtn = btns.find(b => b.textContent.trim() === 'Дизайн-система');
			if (!tabBtn) return false;
			tabBtn.click();
			const presetBtn = btns.find(b => b.textContent.includes('Dark Premium'));
			if (!presetBtn) return false;
			presetBtn.click();
			return true;
		})()`))
		if err != nil || !clickedThemeTab {
			t.Fatalf("failed to click Dark Premium preset (ok=%v, err=%v)", clickedThemeTab, err)
		}

		if err := evalBoolWithRetry(sess.Ctx, `document.getElementById('theme-rollback-banner') && document.getElementById('theme-rollback-banner').innerText.trim().length > 0`, 6*time.Second); err != nil {
			t.Fatalf("theme apply rollback banner did not appear: %v", err)
		}

		// Clear localStorage so server theme controls data-theme on next load
		if _, err := chromedp.Run(sess.Ctx, chromedp.Evaluate[bool](`(() => { localStorage.clear(); return true; })()`)); err != nil {
			t.Fatalf("clear localStorage: %v", err)
		}

		if err := chromedp.Do(sess.Ctx,
			chromedp.Navigate(srv.BaseURL+"/"),
			chromedp.WaitVisible(chromedp.CSS("h1")),
		); err != nil {
			t.Fatalf("navigate home after theme switch: %v", err)
		}

		appliedTheme, err := chromedp.Run(sess.Ctx, chromedp.Evaluate[string](`document.documentElement.getAttribute('data-theme')`))
		if err != nil || appliedTheme != "main-night" {
			t.Fatalf("expected persisted data-theme=main-night, got %q (err=%v)", appliedTheme, err)
		}
	})

	if jsErrs := sess.JSErrors(); len(jsErrs) > 0 {
		t.Fatalf("uncaught JS exceptions during E2E flows:\n%s", strings.Join(jsErrs, "\n"))
	}
}

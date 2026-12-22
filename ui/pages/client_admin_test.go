package pages

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"sitecraft/internal/ai"
	"sitecraft/internal/checker"
	"sitecraft/internal/models"
)

func TestAdminThemeToggleUsesCircularReveal(t *testing.T) {
	var buf bytes.Buffer
	if err := AdminThemeToggle().Render(context.Background(), &buf); err != nil {
		t.Fatalf("render AdminThemeToggle: %v", err)
	}
	out := buf.String()
	for _, want := range []string{
		"startViewTransition",
		"clipPath",
		"::view-transition-new(root)",
		"prefers-reduced-motion",
		"theme-freeze",
		"theme-crossfade",
		"transition.finished",
		`toggle($event)`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("AdminThemeToggle markup missing %q", want)
		}
	}
}

func TestClientDashboardWorkbenchContracts(t *testing.T) {
	settings := models.SiteSettings{SiteName: "Craft Studio"}
	content := models.SiteContent{Phone1: "+7 (999) 123-45-67"}
	modules := []models.AdminTabModule{
		{ID: "leads", Title: "Заявки", Route: "/admin/tab/leads", Order: 10},
		{ID: "blocks", Title: "Конструктор блоков", Route: "/admin/tab/blocks", Order: 20},
		{ID: "settings", Title: "Настройки", Route: "/admin/tab/settings", Order: 65},
	}
	cl := checker.ChecklistResult{
		CompletedCount: 3,
		TotalCount:     5,
		Percentage:     60,
		Items: []checker.ChecklistItem{
			{ID: "phone", Title: "Указан телефон", IsCompleted: true, TabID: "contacts"},
		},
	}

	var buf bytes.Buffer
	if err := ClientDashboard(settings, content, nil, nil, nil, nil, nil, nil, "leads", modules, nil, cl).Render(context.Background(), &buf); err != nil {
		t.Fatalf("render ClientDashboard: %v", err)
	}
	out := buf.String()

	for _, want := range []string{
		"Операции",
		"Сайт и контент",
		"Система",
		`id="admin-checklist-dialog"`,
		`id="admin-mobile-nav-dialog"`,
		`id="admin-command-palette"`,
		`id="admin-confirm-dialog"`,
		`id="admin-htmx-indicator"`,
		`id="lead-detail-dialog"`,
		`js/admin-ux.js`,
		"toggleSidebar()",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("ClientDashboard missing expected workbench contract %q", want)
		}
	}

	// Inactive modules must never leak into rendered shell or command palette.
	if strings.Contains(out, "Отзывы клиентов") {
		t.Errorf("disabled module title leaked into ClientDashboard HTML")
	}

	// AI Engine tab uses semantic admin-* tokens without dark-mode slate/purple overrides.
	var aiBuf bytes.Buffer
	if err := ClientAITab(settings, ai.Presets, "", false).Render(context.Background(), &aiBuf); err != nil {
		t.Fatalf("render ClientAITab: %v", err)
	}
	aiOut := aiBuf.String()
	for _, forbidden := range []string{"bg-slate-900", "bg-purple-500"} {
		if strings.Contains(aiOut, forbidden) {
			t.Errorf("ClientAITab still contains forbidden raw color class %q", forbidden)
		}
	}

	var settingsBuf bytes.Buffer
	if err := AdminSettingsTab(settings, content, "").Render(context.Background(), &settingsBuf); err != nil {
		t.Fatalf("render AdminSettingsTab: %v", err)
	}
	if !strings.Contains(settingsBuf.String(), "data-dirty-guard") {
		t.Errorf("AdminSettingsTab missing data-dirty-guard attribute")
	}
}

func TestAdminBlocksTabDragMarkup(t *testing.T) {
	blocks := []models.PageBlock{
		{ID: "blk-1", Type: "hero", Title: "Главный экран", Order: 1, Active: true},
		{ID: "blk-2", Type: "services", Title: "Услуги", Order: 2, Active: true},
	}
	settings := models.SiteSettings{SiteName: "Craft Studio"}

	var buf bytes.Buffer
	if err := AdminBlocksTab(blocks, settings).Render(context.Background(), &buf); err != nil {
		t.Fatalf("render AdminBlocksTab: %v", err)
	}
	out := buf.String()

	for _, want := range []string{
		`id="blocks-list-container"`,
		`data-blocks-sortable`,
		`data-block-item`,
		`data-drag-handle`,
		`aria-label="Изменить порядок секции Главный экран"`,
		`admin-blocks-editor.js?v=`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("AdminBlocksTab markup missing %q", want)
		}
	}
}

func TestClientReviewsTabContracts(t *testing.T) {
	if got := formatReviewDate("2026-11-09 00:39:51"); got != "09.11.2026" {
		t.Errorf("formatReviewDate SQLite = %q, want 09.11.2026", got)
	}
	if got := formatReviewDate("2026-11-09T12:34:56Z"); got != "09.11.2026" {
		t.Errorf("formatReviewDate RFC3339 = %q, want 09.11.2026", got)
	}
	if got := formatReviewDate(""); got != "" {
		t.Errorf("formatReviewDate empty = %q, want empty", got)
	}
	if got := formatReviewDate("вчера"); got != "вчера" {
		t.Errorf("formatReviewDate fallback = %q, want yesterday", got)
	}

	shortCyrillic := strings.Repeat("а", 100) // 200 UTF-8 bytes, 100 runes
	if isLongReview(shortCyrillic) {
		t.Errorf("expected 100 Cyrillic runes (200 bytes) not to be treated as long")
	}
	longCyrillic := strings.Repeat("а", 201)
	if !isLongReview(longCyrillic) {
		t.Errorf("expected 201 Cyrillic runes to be treated as long")
	}

	if got := reviewOrderRef(models.ReviewItem{OrderCode: "CODE-1", OrderID: "ID-2"}); got != "CODE-1" {
		t.Errorf("reviewOrderRef preferred OrderCode, got %q", got)
	}
	if got := reviewOrderRef(models.ReviewItem{OrderID: "ID-2"}); got != "ID-2" {
		t.Errorf("reviewOrderRef fallback OrderID, got %q", got)
	}

	reviews := []models.ReviewItem{
		{
			ID:          "rev-1",
			AuthorName:  "Д'Артаньян",
			Rating:      5,
			Comment:     shortCyrillic,
			OrderID:     "SRV-4182",
			IsPublished: false,
			CreatedAt:   "2026-11-09 00:39:51",
		},
		{
			ID:          "rev-2",
			AuthorName:  "Анна Сергеева",
			Rating:      4,
			Comment:     longCyrillic,
			IsPublished: true,
			CreatedAt:   "2026-11-08 10:00:00",
		},
	}

	var fullBuf bytes.Buffer
	if err := ClientReviewsTab(reviews).Render(context.Background(), &fullBuf); err != nil {
		t.Fatalf("render ClientReviewsTab: %v", err)
	}
	fullOut := fullBuf.String()
	for _, want := range []string{
		`id="reviews-tab-root"`,
		`id="reviews-tab-body"`,
		`id="review-reply-dialog"`,
		`admin-list-grid`,
		`admin-list-row`,
		`--admin-cols-lg`,
		`hx-target="#reviews-tab-body"`,
		`hx-swap="innerHTML settle:0"`,
		`Заказ #SRV-4182`,
		`09.11.2026`,
		`data-review-author="Д&#39;Артаньян"`,
		`openReply($el.dataset.reviewId, $el.dataset.reviewAuthor)`,
		`Читать полностью`,
	} {
		if !strings.Contains(fullOut, want) {
			t.Errorf("ClientReviewsTab markup missing %q", want)
		}
	}

	var bodyBuf bytes.Buffer
	if err := ReviewsTabContent(reviews).Render(context.Background(), &bodyBuf); err != nil {
		t.Fatalf("render ReviewsTabContent: %v", err)
	}
	bodyOut := bodyBuf.String()
	if strings.Contains(bodyOut, `id="reviews-tab-root"`) {
		t.Errorf("ReviewsTabContent must not render #reviews-tab-root")
	}
	if strings.Contains(bodyOut, `id="review-reply-dialog"`) {
		t.Errorf("ReviewsTabContent must not re-render #review-reply-dialog")
	}
}

func TestClientServicesTabContracts(t *testing.T) {
	if got := serviceActionURL("s1", "toggle", ""); got != "/admin/services/s1/toggle" {
		t.Errorf("serviceActionURL empty filter = %q", got)
	}
	if got := serviceActionURL("s1", "toggle", "all"); got != "/admin/services/s1/toggle" {
		t.Errorf("serviceActionURL all filter = %q", got)
	}
	if got := serviceActionURL("s1", "toggle", "active"); got != "/admin/services/s1/toggle?filter=active" {
		t.Errorf("serviceActionURL active filter = %q", got)
	}
	if got := serviceActionURL("s1", "reorder?dir=up", "hidden"); got != "/admin/services/s1/reorder?dir=up&amp;filter=hidden" && got != "/admin/services/s1/reorder?dir=up&filter=hidden" {
		t.Errorf("serviceActionURL reorder hidden filter = %q", got)
	}

	services := []models.ServiceItem{
		{ID: "svc-1", Title: "Услуга 1", Description: "Описание 1", Price: "1 500 ₽", Order: 1, Active: true, StockCount: 3},
		{ID: "svc-2", Title: "Услуга 2", Price: "2 500 ₽", Order: 2, Active: true, StockCount: 0},
		{ID: "svc-3", Title: "Услуга 3", Price: "по тарифу", Order: 3, Active: true, StockCount: -1, IsPreorder: true},
		{ID: "svc-4", Title: "Услуга 4", Order: 4, Active: true, StockCount: -1},
	}

	var activeBuf bytes.Buffer
	if err := ClientServicesTab(services, nil, "active").Render(context.Background(), &activeBuf); err != nil {
		t.Fatalf("render ClientServicesTab active: %v", err)
	}
	activeOut := activeBuf.String()
	for _, want := range []string{
		`data-component="ClientServicesTab"`,
		`data-service-row="1"`,
		`id="service-row-svc-1"`,
		`admin-list-grid`,
		`admin-list-row`,
		`--admin-cols-lg`,
		`hx-post="/admin/services/svc-1/toggle?filter=active"`,
		`hx-post="/admin/services/svc-1/reorder?dir=up&amp;filter=active"`,
		`Остаток: 3 шт.`,
		`Нет в наличии`,
		`Под заказ`,
		`Неограниченно`,
		`aria-pressed="true"`,
	} {
		if !strings.Contains(activeOut, want) {
			t.Errorf("ClientServicesTab active markup missing %q", want)
		}
	}
	if strings.Contains(activeOut, "<table") {
		t.Errorf("ClientServicesTab active view must use responsive list, not <table>")
	}

	trash := []models.ServiceItem{
		{ID: "svc-del", Title: "Удалённая услуга", Price: "900 ₽", StockCount: -1, DeletedAt: "2026-11-09 00:39:51"},
	}
	var trashBuf bytes.Buffer
	if err := ClientServicesTab(services, trash, "trash").Render(context.Background(), &trashBuf); err != nil {
		t.Fatalf("render ClientServicesTab trash: %v", err)
	}
	trashOut := trashBuf.String()
	for _, want := range []string{
		`В корзине`,
		`Удалено: 09.11.2026`,
		`Восстановить`,
		`Удалить навсегда`,
	} {
		if !strings.Contains(trashOut, want) {
			t.Errorf("ClientServicesTab trash markup missing %q", want)
		}
	}
	if strings.Contains(trashOut, "<table") {
		t.Errorf("ClientServicesTab trash view must use responsive list, not <table>")
	}
}

func TestAdminListPartsPrimitives(t *testing.T) {
	ctx := context.Background()

	cases := []struct {
		tone    string
		label   string
		withDot bool
		wantCls string
	}{
		{"success", "Ок", true, "bg-admin-success-muted"},
		{"warning", "Ждёт", true, "bg-admin-warning-muted"},
		{"danger", "Ошибка", false, "bg-admin-danger-muted"},
		{"accent", "Новая", true, "bg-admin-accent-muted"},
		{"neutral", "Скрыта", false, "bg-admin-surface-muted"},
	}
	for _, tc := range cases {
		var buf bytes.Buffer
		if err := AdminStatusBadge(tc.tone, tc.label, tc.withDot).Render(ctx, &buf); err != nil {
			t.Fatalf("render AdminStatusBadge(%s): %v", tc.tone, err)
		}
		out := buf.String()
		if !strings.Contains(out, tc.wantCls) || !strings.Contains(out, tc.label) {
			t.Errorf("AdminStatusBadge(%s) unexpected markup: %s", tc.tone, out)
		}
		hasDot := strings.Contains(out, `rounded-full`)
		if hasDot != tc.withDot {
			t.Errorf("AdminStatusBadge(%s, withDot=%t) dot presence = %t", tc.tone, tc.withDot, hasDot)
		}
	}

	var emptyBuf bytes.Buffer
	if err := AdminEmptyState("Пусто", "Описание").Render(templ.WithChildren(ctx, templ.Raw(`<span class="order-1">icon</span>`)), &emptyBuf); err != nil {
		t.Fatalf("render AdminEmptyState: %v", err)
	}
	emptyOut := emptyBuf.String()
	for _, want := range []string{"Пусто", "Описание", "order-1", "order-2", "order-3"} {
		if !strings.Contains(emptyOut, want) {
			t.Errorf("AdminEmptyState missing %q", want)
		}
	}

	var delBuf bytes.Buffer
	if err := AdminDeleteIconBtn(templ.Attributes{
		"hx-post":   "/admin/items/1/delete",
		"hx-target": "#target",
	}, "Удалить элемент").Render(ctx, &delBuf); err != nil {
		t.Fatalf("render AdminDeleteIconBtn: %v", err)
	}
	delOut := delBuf.String()
	for _, want := range []string{
		`title="Удалить элемент"`,
		`aria-label="Удалить элемент"`,
		`focus-visible:ring-2`,
		`hx-post="/admin/items/1/delete"`,
		`hx-target="#target"`,
	} {
		if !strings.Contains(delOut, want) {
			t.Errorf("AdminDeleteIconBtn missing %q", want)
		}
	}
}

func TestClientLeadsTabContracts(t *testing.T) {
	ctx := context.Background()
	leads := []models.Lead{
		{
			ID:          "lead-1",
			Name:        "Иван Тестов",
			Phone:       "+79991112233",
			Email:       "ivan@example.test",
			Source:      "booking",
			BookingDate: "2026-12-30",
			BookingTime: "14:00",
			Status:      "новая",
			Payload:     map[string]interface{}{"comment": "Тестовый комментарий"},
		},
	}

	var fullBuf bytes.Buffer
	if err := ClientLeadsTab(leads).Render(ctx, &fullBuf); err != nil {
		t.Fatalf("render ClientLeadsTab: %v", err)
	}
	fullOut := fullBuf.String()
	for _, want := range []string{
		`data-component="ClientLeadsTab"`,
		`id="leads-table-body"`,
		`data-lead-row="1"`,
		`admin-list-grid`,
		`admin-list-row`,
		`--admin-cols-lg`,
		`querySelectorAll('[data-lead-row]')`,
		`hx-swap="innerHTML settle:0"`,
		`max-w-full`,
	} {
		if !strings.Contains(fullOut, want) {
			t.Errorf("ClientLeadsTab markup missing %q", want)
		}
	}
	for _, forbidden := range []string{`tr[data-lead-row]`, `<table`} {
		if strings.Contains(fullOut, forbidden) {
			t.Errorf("ClientLeadsTab must not contain %q", forbidden)
		}
	}

	var emptyBuf bytes.Buffer
	if err := LeadsTabContent(nil).Render(ctx, &emptyBuf); err != nil {
		t.Fatalf("render empty LeadsTabContent: %v", err)
	}
	if !strings.Contains(emptyBuf.String(), "Список заявок пока пустой") {
		t.Errorf("empty LeadsTabContent missing empty state title")
	}
}

func TestClientArticlesTabContracts(t *testing.T) {
	ctx := context.Background()
	articles := []models.ArticleItem{
		{
			ID:          "art-1",
			Title:       "Длинный заголовок статьи",
			Slug:        "very-long-slug-example",
			PublishedAt: "2026-11-09T10:00:00Z",
			IsPublished: true,
		},
	}
	trash := []models.ArticleItem{
		{
			ID:        "art-del",
			Title:     "Удалённая статья",
			Slug:      "deleted-slug",
			DeletedAt: "2026-11-09 00:39:51",
		},
	}

	var activeBuf bytes.Buffer
	if err := ClientArticlesTab(articles, trash, false).Render(ctx, &activeBuf); err != nil {
		t.Fatalf("render ClientArticlesTab active: %v", err)
	}
	activeOut := activeBuf.String()
	for _, want := range []string{
		`data-component="ClientArticlesTab"`,
		`data-article-row="1"`,
		`admin-list-grid`,
		`admin-list-row`,
		`--admin-cols-lg`,
		`break-all`,
		`@mouseenter.debounce.400ms`,
		`openPreviewNow`,
		`aria-label="Переместить статью в корзину"`,
	} {
		if !strings.Contains(activeOut, want) {
			t.Errorf("ClientArticlesTab active markup missing %q", want)
		}
	}
	if strings.Contains(activeOut, "<table") {
		t.Errorf("ClientArticlesTab active view must not contain <table>")
	}

	var trashBuf bytes.Buffer
	if err := ClientArticlesTab(articles, trash, true).Render(ctx, &trashBuf); err != nil {
		t.Fatalf("render ClientArticlesTab trash: %v", err)
	}
	trashOut := trashBuf.String()
	for _, want := range []string{`data-article-row="1"`, `admin-list-grid`, `admin-list-row`, `09.11.2026`, `break-all`} {
		if !strings.Contains(trashOut, want) {
			t.Errorf("ClientArticlesTab trash markup missing %q", want)
		}
	}
	if strings.Contains(trashOut, "<table") {
		t.Errorf("ClientArticlesTab trash view must not contain <table>")
	}

	var emptyBuf bytes.Buffer
	if err := ClientArticlesTab(nil, nil, false).Render(ctx, &emptyBuf); err != nil {
		t.Fatalf("render ClientArticlesTab empty: %v", err)
	}
	if !strings.Contains(emptyBuf.String(), "Статей пока нет") {
		t.Errorf("empty ClientArticlesTab missing empty state title")
	}
}

func TestClientOrdersCouponsDirectoryContracts(t *testing.T) {
	ctx := context.Background()

	orders := []models.ServiceOrder{
		{
			ID:           "ord-1",
			OrderCode:    "ORD-101",
			ClientName:   "Ольга",
			ClientPhone:  "+79990001122",
			ItemTitle:    "Диагностика",
			CurrentStage: "received",
			TotalAmount:  3500,
			IsPaid:       true,
		},
	}
	var ordersBuf bytes.Buffer
	if err := ClientOrdersTab(orders, "all", "").Render(ctx, &ordersBuf); err != nil {
		t.Fatalf("render ClientOrdersTab: %v", err)
	}
	ordersOut := ordersBuf.String()
	for _, want := range []string{`data-component="ClientOrdersTab"`, `data-order-row="1"`, `admin-list-grid`, `admin-list-row`, `tabular-nums`, `max-w-full`, `Оплачен`} {
		if !strings.Contains(ordersOut, want) {
			t.Errorf("ClientOrdersTab markup missing %q", want)
		}
	}
	if strings.Contains(ordersOut, "<table") {
		t.Errorf("ClientOrdersTab must not contain <table>")
	}

	coupons := []models.Coupon{
		{
			ID:             "cp-1",
			Code:           "SAVE15",
			DiscountType:   "percent",
			DiscountValue:  15,
			MinOrderAmount: 1000,
			UsageLimit:     10,
			UsedCount:      2,
			ValidUntil:     "2026-12-31",
			Active:         true,
		},
	}
	var couponsBuf bytes.Buffer
	if err := ClientCouponsTab(coupons).Render(ctx, &couponsBuf); err != nil {
		t.Fatalf("render ClientCouponsTab: %v", err)
	}
	couponsOut := couponsBuf.String()
	for _, want := range []string{`data-component="ClientCouponsTab"`, `data-coupon-row="1"`, `admin-list-grid`, `admin-list-row`, `tabular-nums`, `aria-label="Удалить промокод"`, `Активен`} {
		if !strings.Contains(couponsOut, want) {
			t.Errorf("ClientCouponsTab markup missing %q", want)
		}
	}
	if strings.Contains(couponsOut, "<table") {
		t.Errorf("ClientCouponsTab must not contain <table>")
	}

	var dirBuf bytes.Buffer
	if err := ClientCareersAdminTab([]models.VacancyItem{{ID: "vac-1", Title: "Инженер", Department: "Сервис", Salary: "100 000 ₽", Schedule: "5/2", Active: true}}).Render(ctx, &dirBuf); err != nil {
		t.Fatalf("render ClientCareersAdminTab: %v", err)
	}
	for _, want := range []string{`data-component="ClientCareersAdminTab"`, `data-vacancy-row="1"`, `admin-list-row`, `aria-label="Удалить вакансию"`, `Активна`} {
		if !strings.Contains(dirBuf.String(), want) {
			t.Errorf("ClientCareersAdminTab markup missing %q", want)
		}
	}

	var resBuf bytes.Buffer
	if err := AdminResourcesPanel([]models.ResourceItem{{ID: "res-1", Name: "Анна", Role: "Мастер", Active: false}}).Render(ctx, &resBuf); err != nil {
		t.Fatalf("render AdminResourcesPanel: %v", err)
	}
	for _, want := range []string{`data-component="AdminResourcesPanel"`, `data-resource-row="1"`, `admin-list-row`, `aria-label="Удалить специалиста"`, `Скрыт`} {
		if !strings.Contains(resBuf.String(), want) {
			t.Errorf("AdminResourcesPanel markup missing %q", want)
		}
	}

	var brBuf bytes.Buffer
	if err := AdminBranchesPanel([]models.BranchItem{{ID: "br-1", Name: "Центр", City: "Москва", Address: "ул. Тверская, 1", Phone: "+74950000000", Active: true}}).Render(ctx, &brBuf); err != nil {
		t.Fatalf("render AdminBranchesPanel: %v", err)
	}
	for _, want := range []string{`data-component="AdminBranchesPanel"`, `data-branch-row="1"`, `admin-list-row`, `aria-label="Удалить филиал"`, `Активен`} {
		if !strings.Contains(brBuf.String(), want) {
			t.Errorf("AdminBranchesPanel markup missing %q", want)
		}
	}

	// Empty states check
	for _, tc := range []struct {
		name string
		comp templ.Component
		want string
	}{
		{"orders empty", ClientOrdersTab(nil, "all", ""), "Заказов не найдено"},
		{"coupons empty", ClientCouponsTab(nil), "Промокодов пока нет"},
		{"careers empty", ClientCareersAdminTab(nil), "Вакансии ещё не добавлены"},
	} {
		var buf bytes.Buffer
		if err := tc.comp.Render(ctx, &buf); err != nil {
			t.Fatalf("render %s: %v", tc.name, err)
		}
		if !strings.Contains(buf.String(), tc.want) {
			t.Errorf("%s missing %q", tc.name, tc.want)
		}
	}
}

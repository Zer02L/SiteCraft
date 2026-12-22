# План унификации и оптимизации адаптивных списков админки

Цель — перевести списки клиентской панели управления (`/admin`) на единый лёгкий и адаптивный каркас без горизонтального скролла на `390px`, `600–900px` (split/tablet) и `1440px`, без JS-библиотек и без переусложнённой дженерик-таблицы `DataTable[T]`.

## Область охвата (Scope и Non-Goals)

Входят в унификацию:

- **Миграция на единый каркас** (уже переведены на `@container`-список):
  - [`ui/pages/client_admin_reviews.templ`](ui/pages/client_admin_reviews.templ)
  - [`ui/pages/client_admin_services.templ`](ui/pages/client_admin_services.templ)
- **Перевод с `<table>` на адаптивный список**:
  - [`ui/pages/client_admin_leads.templ`](ui/pages/client_admin_leads.templ)
  - [`ui/pages/client_admin_articles.templ`](ui/pages/client_admin_articles.templ)
  - [`ui/pages/client_admin_orders.templ`](ui/pages/client_admin_orders.templ)
  - [`ui/pages/client_admin_coupons.templ`](ui/pages/client_admin_coupons.templ)
- **Лёгкое выравнивание бейджей и кнопок** (таблиц уже нет):
  - [`ui/pages/client_admin_directory.templ`](ui/pages/client_admin_directory.templ)

Осознанно вне рамок (Non-Goals):

- **Остаются компактными таблицами**: технические логи уведомлений в [`ui/pages/client_admin_settings.templ`](ui/pages/client_admin_settings.templ) и маппинг 301-редиректов в [`ui/pages/client_admin_importer.templ`](ui/pages/client_admin_importer.templ) — плотные пары технических полей удобнее сканировать в классической таблице.
- **Отложено на вырост (YAGNI при `< 100–200` записях)**: точечные HTMX-обновления строки (`outerHTML settle:0` + `hx-swap-oob`) и серверная пагинация.

## Архитектура оптимизированного решения

### 1. CSS-каркас в [`ui/assets/admin_input.css`](ui/assets/admin_input.css)

Вместо дублирования длинных arbitrary-классов `@4xl:grid-cols-[...]` в шапке и каждой строке вводится один CSS-паттерн на пользовательских переменных и `@container` + нативный `content-visibility: auto`:

```css
.admin-list-grid {
  display: grid;
  grid-template-columns: var(--admin-cols-sm, minmax(0, 1fr));
  gap: 0.75rem;
  align-items: start;
}

@container (width >= 56rem) {
  .admin-list-grid {
    grid-template-columns: var(--admin-cols-lg, minmax(0, 1fr));
    gap: 1rem 1.25rem;
  }
}

.admin-list-row {
  content-visibility: auto;
  contain-intrinsic-size: auto 76px;
}
```

Переменные задаются **один раз** на контейнере списка и автоматически наследуются шапкой и всеми строками:

```html
<div
  class="bg-admin-surface border border-admin-border rounded-xl overflow-hidden"
  style="--admin-cols-sm: auto minmax(0,1fr); --admin-cols-lg: 84px minmax(0,1fr) minmax(160px,220px) 240px;"
>
  <div class="hidden @4xl:grid admin-list-grid px-5 py-2.5 bg-admin-surface-muted/60 border-b border-admin-border text-xs font-medium text-admin-content-muted">
    ...
  </div>
  <ul class="divide-y divide-admin-border" role="list">
    <li class="admin-list-row p-4 @xl:px-5 hover:bg-admin-surface-muted/40 transition-colors">
      <div class="admin-list-grid">...</div>
    </li>
  </ul>
</div>
```

Преимущества:

- Шапка и строки **физически не могут разъехаться** по ширинам колонок — источник правды один.
- `admin.css` не раздувается одноразовыми arbitrary-классами и снижается риск устаревшего кэша CSS при HTMX-навигации в dev.
- Полностью исключается проблема, при которой Tailwind v4 не видит динамически собранное имя класса.
- `content-visibility: auto` (Baseline Widely Available, 0 байт JS) отсекает layout и paint строк за пределами viewport; `auto 76px` запоминает фактическую высоту после первого показа, чтобы скроллбар не прыгал. Безопасно с нативными top-layer `<dialog>` и `popover="auto"`.

### 2. Три тонких Templ-примитива в `ui/pages/client_admin_list_parts.templ`

Файл **обязательно** должен иметь префикс `client_admin_`, чтобы попадать под `@source "../pages/client_admin*.templ"` в [`ui/assets/admin_input.css`](ui/assets/admin_input.css).

Состав примитивов (прямая запись в `io.Writer`, без рефлексии и лишних аллокаций):

- `AdminStatusBadge(tone string, label string, withDot bool)` — явный `switch tone` (`success`, `warning`, `danger`, `accent`, `neutral`) с **полными буквальными строками** семантических `admin-*` классов (без конкатенации).
- `AdminEmptyState(title string, description string)` со слотом `{ children... }` под иконку и кнопку действия.
- `AdminDeleteIconBtn(attrs templ.Attributes, title string)` — единая иконочная кнопка удаления с `aria-label`, `title` и `focus-visible:ring-2`.

### 3. Разделение ответственности

Общую обёртку `DataTable[T]` с конфигом колонок **не делаем**. Вся доменная логика остаётся внутри каждой вкладки:

- **Отзывы**: клиентский Alpine-фильтр (`x-show`), смонтированный `#reviews-tab-root`, раскрытие длинного текста и `<dialog>` ответа.
- **Услуги**: серверный HTMX-фильтр (`?filter=...`), корзина/восстановление, степпер порядка `↑ 0 ↓` и 4 статуса наличия.
- **Заявки**: поиск, `<select>` статуса, копирование телефона, карточка заявки.
- **Статьи**: hover-превью в `<iframe>`, корзина и до 5 действий в строке.

## Поэтапный план внедрения

### Этап 1 — Базовый каркас и миграция `reviews` + `services`

- Добавить `.admin-list-grid` и `.admin-list-row` в [`ui/assets/admin_input.css`](ui/assets/admin_input.css).
- Создать `ui/pages/client_admin_list_parts.templ` с 3 примитивами (`AdminStatusBadge`, `AdminEmptyState`, `AdminDeleteIconBtn`).
- Перевести [`ui/pages/client_admin_reviews.templ`](ui/pages/client_admin_reviews.templ) и [`ui/pages/client_admin_services.templ`](ui/pages/client_admin_services.templ) на `.admin-list-grid` / `.admin-list-row` и новые примитивы.
- Дополнить юнит-тесты в [`ui/pages/client_admin_test.go`](ui/pages/client_admin_test.go) и актуализировать описание файлов в [`ui/AGENTS.md`](ui/AGENTS.md).

### Этап 2 — Заявки ([`ui/pages/client_admin_leads.templ`](ui/pages/client_admin_leads.templ))

- Перевести таблицу заявок на `.admin-list-grid` (`<ul id="leads-table-body" role="list">` + `li[data-lead-row="1"].admin-list-row`).
- Обновить `hasMatchingLead()` с `tr[data-lead-row]` на `[data-lead-row]`.
- Установить `hx-swap="innerHTML settle:0"` на `<select hx-post=".../status">`, чтобы исключить гонку HTMX 4 `settle` + Alpine `x-show` при смене статуса под активным фильтром.
- Добавить `max-w-full` на `<select>` для корректного отображения на `390px`.
- Добавить E2E-проверку адаптивности и смены статуса под фильтром в [`e2e/flows_test.go`](e2e/flows_test.go).

### Этап 3 — Статьи блога ([`ui/pages/client_admin_articles.templ`](ui/pages/client_admin_articles.templ))

- Перевести активный список и корзину статей на `.admin-list-grid` + `li[data-article-row="1"].admin-list-row`.
- Перенести `@mouseenter.debounce.400ms` / `@mouseleave` hover-превью на `<li>`, сохранив кнопку предпросмотра для тач-устройств и клавиатуры.
- Заложить ширину колонки действий `300–320px` (либо контролируемый `flex-wrap`) под 5 кнопок, добавить `break-all` для длинных `/blog/{slug}`.
- Синхронно обновить селекторы `tbody tr` в `Admin_Article_CRUD` в [`e2e/flows_test.go`](e2e/flows_test.go) и добавить responsive-проверку на `390 / 900 / 1440`.

### Этап 4 — Заказы, промокоды и справочники

- Перевести [`ui/pages/client_admin_orders.templ`](ui/pages/client_admin_orders.templ) и [`ui/pages/client_admin_coupons.templ`](ui/pages/client_admin_coupons.templ) на `.admin-list-grid` / `.admin-list-row` и примитивы (`max-w-full` на `<select>` стадии заказа, `tabular-nums` на суммах и лимитах).
- Подключить `AdminStatusBadge` и `AdminDeleteIconBtn` в [`ui/pages/client_admin_directory.templ`](ui/pages/client_admin_directory.templ).
- Покрыть рендер-контрактами в [`ui/pages/client_admin_test.go`](ui/pages/client_admin_test.go) и E2E-проверкой в [`e2e/flows_test.go`](e2e/flows_test.go).

### Этап 5 — Опциональные оптимизации при росте базы (`> 200` записей)

- Для `orders` и `coupons` (без агрегатных KPI сверху): перевести мутации строки на `hx-target="#<item>-row-<id>" hx-swap="outerHTML settle:0"`.
- Для `reviews` и `leads`: перевести обновление статуса/строки на `outerHTML settle:0` + `hx-swap-oob="true"` для блока KPI-счётчиков (по образцу `LeadRowWithOOBBadges` в [`ui/pages/client_admin_leads.templ`](ui/pages/client_admin_leads.templ)).
- Добавить серверную фильтрацию и keyset/OFFSET-пагинацию с `hx-push-url`.

## Подводные камни и правила безопасности

| № | Риск | Как предотвратить |
| --- | --- | --- |
| 1 | Tailwind v4 не просканирует новый файл или динамический класс | Называть файл примитивов `client_admin_*.templ` (под `@source "../pages/client_admin*.templ"`), не собирать классы конкатенацией (`"bg-admin-" + tone`) |
| 2 | Гонка HTMX 4 `settle` + Alpine `x-show` (строка получает `display: none` после свопа) | Оставлять корневой `x-data` смонтированным, свопать внутренний контейнер с `hx-swap="innerHTML settle:0"` |
| 3 | Поломка E2E-тестов из-за замены `<tr>` на `<li>` | Синхронно обновлять `tbody tr` / `tr[data-*-row]` в [`e2e/flows_test.go`](e2e/flows_test.go) на `[data-*-row]` |
| 4 | Ломаный перенос кнопок на `@4xl` | Задавать ширину колонки действий в `--admin-cols-lg` под самую широкую комбинацию конкретной вкладки (`240px` для 3 кнопок, `300–320px` для 5) |
| 5 | Горизонтальный скролл от длинных строк и нативных `<select>` | Всюду использовать `minmax(0, 1fr)`, `min-w-0`, `break-words` / `break-all` (для URL/slug) и `max-w-full` на `<select>` |
| 6 | Обрезка выпадающих меню из-за `content-visibility: auto` | Не размещать `position: absolute` дропдауны внутри `.admin-list-row`; использовать top-layer `<dialog>` и `popover="auto"` |
| 7 | Старый кэш `admin.css` при HTMX-навигации в dev | После правки [`ui/assets/admin_input.css`](ui/assets/admin_input.css) выполнять полное обновление (`F5`) и пересобирать `bin/server` через `mise run test:e2e:browser` |

## Контроль качества и критерии приёмки

Для каждого этапа:

1. До правок снять контрактный снимок UI:

   ```bash
   python3 ~/.gemini/config/skills/ui-craft/scripts/ui-lint.py snapshot <file> --out /tmp/<tab>-before.json
   ```

2. После правок перегенерировать артефакты и прогнать проверки:

   ```bash
   mise run generate
   python3 ~/.gemini/config/skills/ui-craft/scripts/ui-lint.py lint <file> --profile app
   python3 ~/.gemini/config/skills/ui-craft/scripts/ui-lint.py kept <file> --before /tmp/<tab>-before.json
   mise run check
   mise exec -- golangci-lint run --build-tags=e2e ./e2e/...
   mise run test:e2e:browser
   ```

3. Критерии приёмки:
   - `ui-lint.py lint --profile app`: `Floor 0 FAIL · Reflex 0`.
   - `ui-lint.py kept`: нет неожиданно потерянных роутов, форм, `hx-*` или `data-*` хуков.
   - `mise run check` и `golangci-lint --build-tags=e2e ./e2e/...`: зелёные.
   - В `mise run test:e2e:browser` на `390x844`, `900x900` и `1440x900`: `document.documentElement.scrollWidth <= window.innerWidth`, все видимые кнопки строки помещаются в viewport (`rect.right <= window.innerWidth + 1`), 0 JS-исключений.
   - DOX closeout: обновить [`ui/AGENTS.md`](ui/AGENTS.md) после добавления `ui/pages/client_admin_list_parts.templ` и классов `.admin-list-grid` / `.admin-list-row` в [`ui/assets/admin_input.css`](ui/assets/admin_input.css).

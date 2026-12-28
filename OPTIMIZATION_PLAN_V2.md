# План оптимизации и улучшения качества SiteCraft v2

> Продолжение завершённого [OPTIMIZATION_PLAN.md](OPTIMIZATION_PLAN.md) с учётом текущих контрактов из [AGENTS.md](AGENTS.md) и [IMPROVEMENT_PLAN_V2.md](IMPROVEMENT_PLAN_V2.md).
> Документ фиксирует конкретные узкие места, дубликаты и точки роста, найденные при аудите репозитория, и разбивает работы на безопасные итерации.

## Архитектурные инварианты

Все задачи плана должны соблюдать текущие ограничения проекта:

- **Единый бинарник (`CGO=0`)**: никаких новых C-зависимостей и тяжёлых библиотек; размер `bin/server <= 28 MiB`.
- **Zero-Node.js в продакшене**: правки только в `*.templ`, `ui/assets/input.css`, `ui/assets/admin_input.css`, `ui/assets/css/tokens.css`, `ui/assets/js/*.js`. Сгенерированные `styles.css`, `admin.css`, `*_templ.go` и `internal/db/*.sql.go` не редактируются вручную.
- **Dual-Engine ANSI SQL**: новые запросы идут через `sqlc` (`sql/queries/*.sql`), а новые индексы — парными миграциями в `sql/migrations/sqlite/` и `sql/migrations/postgres/` (следующий номер: `00007_*`).
- **Изоляция слоёв**: строгая проверка через `.go-arch-lint.yml` (`secrets`, `models`, `theme`, `typography` остаются в `commonComponents`).
- **Принцип Ponytail**: минимальные рабочие диффы, без абстракций «на вырост», с точечными тестами на нетривиальную логику.
- **Комплаенс и доступность**: не ослаблять санитизацию (`bluemonday`), CSRF, rate limiting, шифрование секретов, 152-ФЗ и ГОСТ Р 52872-2019 (`prefers-reduced-motion`).

## Уже выполнено (базовый проход)

- [x] Устранён N+1 в [internal/server/admin_media.go](internal/server/admin_media.go): `loadMediaUsageIndex(ctx)` делает 4 запроса вместо `4 × N`; редактор блоков в [internal/server/admin_blocks.go](internal/server/admin_blocks.go) использует лёгкий `listMediaURLs()` без БД и декодирования изображений.
- [x] Исправлено обрезание UTF-8 байтов на кириллице в `generateSlug` / `generateFallbackSEO` и добавлена санитизация `html`-блоков в [internal/ai/mcp.go](internal/ai/mcp.go).
- [x] Экспортирован `secrets.IsProductionEnv()` и удалён дубликат в [internal/server/admin_auth.go](internal/server/admin_auth.go).
- [x] Вынесен общий `mapPageBlock` в [internal/data/repo_blocks.go](internal/data/repo_blocks.go).
- [x] Вынесены `isHTTPS` и `setABCookie` в [internal/server/middleware.go](internal/server/middleware.go), заменены `strings.Split(..., ",")[0]` на `strings.Cut`, добавлен `statusRecorder.Unwrap()`, добавлен `url.PathEscape(orderCode)` в [internal/server/commerce.go](internal/server/commerce.go).
- [x] Добавлены регрессионные тесты в [internal/ai/mcp_v2_test.go](internal/ai/mcp_v2_test.go) и [internal/server/phase4_test.go](internal/server/phase4_test.go).

## Сводка по фазам

- [x] **Фаза 1 (P0):** SQL, индексы, админ-дашборд и горячий кэш
- [x] **Фаза 2 (P1):** Дедупликация утилит и надёжность обработки ошибок (кроме осознанно оставленных локальных 1-строчных/layer-isolated хелперов)
- [x] **Фаза 3 (P2):** Декомпозиция оставшихся крупных файлов (`mcp.go`, `public_api.go`, `commerce.go`, `client_admin.templ`)
- [x] **Фаза 4 (P3):** Оптимизация фронтенд-ассетов (`quill.min.js`, `ogl.mjs`) и базовая фиксация метрик

### Рекомендуемый порядок выполнения

1. **Спринт 1 (Максимум эффекта по latency/CPU):** Фаза 1 (`1.1`–`1.4`).
2. **Спринт 2 (Чистота и надёжность):** Фаза 2 (`2.1`–`2.4`) + быстрый фикс дубля `quill.min.js` из `4.1`.
3. **Спринт 3 (Сопровождаемость):** Фаза 3 (`3.1`–`3.4`) отдельными небольшими PR, без смешивания с функциональными правками.
4. **Спринт 4 (Фиксация метрик):** Фаза 4 (`4.2`–`4.3`).

---

## Фаза 1 (P0): SQL, индексы, админ-дашборд и горячий кэш

### 1.1. Убрать двойную загрузку таблиц в админ-дашборде

- [x] **Проблема:** `HandleAdminDashboard` ([internal/server/admin.go](internal/server/admin.go)) загружает `leads`, `articles`, `reviews`, `services`, а затем `AdminModules.GetActive(...)` ([internal/server/admin_registry.go](internal/server/admin_registry.go)) заново вызывает `GetLeads`, `ListOrders`, `GetAllServices`, `ListCoupons`, `GetAllArticles`, `ListVacancies`, `GetAllReviews` исключительно ради `len(...)`.
- [x] **Решение:**
  - Добавить `COUNT(*)`-запросы в `sql/queries/`: `CountOrders` (`orders.sql`), `CountArticles` (`articles.sql`), `CountServices` (`services.sql`), `CountReviews` (`reviews.sql`), `CountCoupons` (`coupons.sql`), `CountVacancies` (`vacancies.sql`). Уже существующий `CountLeads` переиспользовать.
  - Перевести `Badge` в `internal/server/admin_registry.go` на `COUNT(*)`-запросы (передать опциональную map предзагруженных счётчиков из `HandleAdminDashboard`, чтобы не делать лишний круг и на открытии дашборда).
  - Перегенерировать код: `mise run generate` и проверить `mise run sqlc:check`.
- [x] **Критерий приёмки:** открытие `/admin` не читает полные строки таблиц с HTML/JSON для вычисления бейджей; тесты в `internal/server` зелёные.

### 1.2. Ограничить выборку `/api/recent-activity` через `LIMIT`

- [x] **Проблема:** `HandleRecentActivity` ([internal/server/public_api.go](internal/server/public_api.go)) при промахе 2-минутного кэша вызывает `s.Queries.ListOrders(ctx)` и `s.Repo.GetLeads(ctx)` без ограничения, сортирует всё в памяти и оставляет 10 записей.
- [x] **Решение:**
  - Добавить `ListRecentOrders :many` (`ORDER BY created_at DESC LIMIT ?`) в `sql/queries/orders.sql`.
  - Переиспользовать существующий `ListLeadsPaged` (`LIMIT 10 OFFSET 0`) в `sql/queries/leads.sql`.
  - В `HandleRecentActivity` запрашивать по 10 последних записей из обеих таблиц.
- [x] **Критерий приёмки:** объём данных из БД на один miss ограничен 20 строками независимо от роста истории заказов и заявок.

### 1.3. Добавить составные и сортировочные индексы (`00007_perf_indexes.sql`)

- [x] **Проблема:**
  - У `service_orders` есть индекс только по `order_code` (`idx_orders_code`), нет индекса для сортировки по `created_at DESC` (`ListOrders`, `ListRecentOrders`).
  - У `page_blocks` есть только `idx_page_blocks_order (order_index)`, нет составного индекса под выборку по `page_id` и `active`.
  - У `leads` `CountBookedSlot` фильтрует по `(booking_date, booking_time, resource_id, status)`.
- [x] **Решение:** создать парные миграции `sql/migrations/sqlite/00007_perf_indexes.sql` и `sql/migrations/postgres/00007_perf_indexes.sql` (Expand-only, совместимо с откатом):
  - `idx_orders_created` на `service_orders (created_at DESC)`
  - `idx_page_blocks_page_active_order` на `page_blocks (page_id, active, order_index)`
  - `idx_leads_booking_slot` на `leads (booking_date, booking_time, resource_id)`
- [ ] **Критерий приёмки:** миграции проходят на SQLite (`internal/db` ok); прогон на живом PostgreSQL (`TEST_POSTGRES_DSN`) и `EXPLAIN QUERY PLAN` не запускались.

### 1.4. Оптимизировать `internal/cache` и устранить несимметричность `pageID`

- [x] **Проблема:** в [internal/cache/cache.go](internal/cache/cache.go):
  - `GetServices`, `GetBlocksForPage`, `GetArticles` берут `RLock` и копируют весь слайс на каждый SSR-запрос.
  - `InvalidateBlocksForPage` нормализует `"home" -> ""`, а `GetBlocksForPage` и `SetBlocksForPage` — нет.
- [x] **Решение:**
  - Вынести единый helper `normalizePageKey(pageID string) string` и применять во всех методах `*BlocksForPage`.
  - Перевести `settings`, `content`, `services`, `articles` на `atomic.Pointer` с сохранением copy isolation для слайсов (требование `cache_test.go`).
  - Сняты замеры `BenchmarkStore_GetSettings`: `22.37 ns/op` → `0.6605 ns/op` (`0 B/op`, `0 allocs/op`).
- [x] **Критерий приёмки:** отсутствие гонок под `-race`, ускорение hot-path чтения `settings` в ~34 раза.

---

## Фаза 2 (P1): Дедупликация утилит и надёжность обработки ошибок

### 2.1. Объединить `HandleSetLang` и `safeLocalRedirect`

- [x] **Решение:** экспортирован `i18n.SafeLocalRedirect`, смонтирован `i18n.HandleSetLang` в `server.go`, обновлены `admin_routes.go` и `fuzz_test.go`, дубликат удалён из `public_api.go`.
- [x] **Критерий приёмки:** `TestHandleSetLang_BlocksOpenRedirect` и `TestHandleSetLang_OpenRedirectProtection` зелёные.

### 2.2. Устранить мелкие дубликаты утилит

- [x] Удалена обёртка `IsReservedPageSlug` из [internal/server/public_pages.go](internal/server/public_pages.go); `public_pages.go` и `admin_blocks.go` вызывают `models.IsReservedPageSlug` напрямую.
- [x] По правилам `.go-arch-lint.yml` и Ponytail локальные `parseSiteEnv`, `isHTTPS` и `truncateRunes` оставлены на месте без создания лишнего общего пакета.

### 2.3. Перестать молча глотать ошибки записи в БД и сессию

- [x] В [internal/server/admin_auth.go](internal/server/admin_auth.go) логируется ошибка миграции bcrypt-хеша, а при ошибке `auth.SetAdminSession` возвращается редирект на `/admin/login` с flash-сообщением.
- [x] В [internal/server/admin_settings.go](internal/server/admin_settings.go) ошибки `UpsertSiteContent` / `UpsertSiteSettings` логируются и отдают HTTP 500 + `admin-toast` (`tone: "error"`).
- [ ] Негативные unit-тесты с принудительной ошибкой записи в БД не добавлялись.

---

## Фаза 3 (P2): Декомпозиция оставшихся крупных файлов

Текущие крупнейшие нетестовые файлы, оставшиеся после [OPTIMIZATION_PLAN.md](OPTIMIZATION_PLAN.md):

| Файл | Строк | Цель распила |
| :--- | :---: | :--- |
| [internal/ai/mcp.go](internal/ai/mcp.go) | 1 184 | Протокол/SSE отдельно от реестра инструментов |
| [internal/server/public_api.go](internal/server/public_api.go) | 995 | Формы/бронирования отдельно от SSE/чата |
| [internal/server/commerce.go](internal/server/commerce.go) | 876 | Расчёт корзины/купонов отдельно от HTTP и счетов |
| [ui/pages/client_admin.templ](ui/pages/client_admin.templ) | 877 | Сайдбар и `⌘K` Command Palette в `client_admin_*` |
| [internal/cli/fleet.go](internal/cli/fleet.go) | 726 | (Опционально) рендереры Caddy/systemd отдельно от lifecycle |

### 3.1. Разделить `internal/ai/mcp.go`

- [x] `mcp.go` — типы JSON-RPC, `MCPServer`, `HandleSSE`, `HandleMessage`, `processRequest`, `authorize`.
- [x] `mcp_tools.go` — `initTools`, `executeTool`, общий helper `marshalToolResult(v)` и `generateSlug` / `generateFallbackSEO`.
- [x] `mcp_resources.go` — `initResources`, `readResource`, `sanitizedSettings`, `getChecklistData`.

### 3.2. Разделить `internal/server/public_api.go`

- [x] `public_api.go` — публичные JSON-справочники, лиды, вакансии, отзывы, `.ics` и HMAC-действия бронирования.
- [x] `public_realtime.go` — `HandleChatHistory`, `HandleChatMessageSend`, `HandleChatSSE`, `HandleTrackStatusPartial`, `HandleTrackSSE` + общий `prepareSSE`.
- [ ] Общий `renderHTMXError` оставлен на следующий проход (чтобы не раздувать дифф без необходимости).

### 3.3. Разделить `internal/server/commerce.go`

- [x] `commerce.go` — HTTP-хендлеры checkout, validate-coupon, payment modal/create/webhook/success.
- [x] `commerce_invoice.go` — генерация ГОСТ-кода оплаты, сумма прописью и `HandleInvoice`.
- [ ] Выделение `calculateCartTotals` оставлено на следующий проход.

### 3.4. Разгрузить `ui/pages/client_admin.templ`

- [x] Вынесены `adminSidebarRail` и `adminCommandPalette` в `ui/pages/client_admin_shell.templ` (`client_admin_*` префикс соблюдён).
- [x] Шаблоны и CSS перегенерированы, `lint:tokens` зелёный; браузерный `test:e2e:browser` не запускался.

---

## Фаза 4 (P3): Оптимизация фронтенд-ассетов и контроль регрессий

### 4.1. Убрать двойную загрузку `quill.min.js` (205 КБ)

- [x] Удалён дублирующий синхронный `<script src="/assets/js/quill.min.js"></script>` из [ui/pages/client_admin_article_form.templ](ui/pages/client_admin_article_form.templ); `quill.snow.css` оставлен с `id="quill-style"` против FOUC, JS лениво подгружается из `admin-article-editor.js`.
- [ ] Визуальная проверка открытия/повторного свапа редактора статей в реальном браузере не проводилась.

### 4.2. Аудит `ogl.mjs` (130 КБ) и публичных скриптов

- [x] В `ui/components/cinematic/ogl_waves.templ` статический ESM `import` заменён на динамический `await import('/assets/js/ogl.mjs')` через `IntersectionObserver` с пропуском загрузки при `prefers-reduced-motion` и `a11y-mode`.

### 4.3. Замеры и фиксация базовых метрик

- [x] `sqlc vet`, `sqlc diff`, `go-arch-lint check`, `ast-grep scan`, `golangci-lint run ./...`, `go vet ./...`, `lint-tokens.sh`, `go test -race ./...` — зелёные.
- [x] `bin/server` пересобран: **24 MiB** (лимит `<= 28 MiB`).
- [ ] `mise run bench:http`, `mise run test:cover` и `mise run test:e2e` (с Lighthouse) не запускались.

## Контрольный чек-лист завершения

- [ ] `mise run check` проходит без ошибок.
- [ ] `mise run check:clean` подтверждает синхронность сгенерированных `sqlc`, `templ` и Tailwind CSS артефактов.
- [ ] Все новые миграции присутствуют в обеих директориях (`sqlite` и `postgres`).
- [ ] Обновлён ближайший `AGENTS.md` (DOX-проход), если изменилась структура файлов или контракты.

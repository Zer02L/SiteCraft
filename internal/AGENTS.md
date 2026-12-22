# internal

Go backend core of SiteCraft: Chi v5 HTTP routing, SQLite/PostgreSQL data layer via sqlc and goose, SCS session authentication, Pure-Go `golang.org/x/image` (`CGO=0`) media pipeline, in-memory caching, i18n, events, business modules, and background notifications.

## Purpose

Owns all server-side application logic, data persistence, HTTP routing, real-time messaging, and multi-tenant fleet data management in a single compiled Go binary.

## Ownership

- `internal/ai/` — Multi-provider AI engine (OpenAI, Anthropic Claude, Gemini, DeepSeek, Yandex GPT, GigaChat with 30m OAuth token cache, proactive refresh, 401 retry, and MinTsifry RF CA support via `BuildGigaChatTLSConfig` / `GIGACHAT_CA_BUNDLE`, custom OpenAI-compatible), pooled `http.Client`/`http.Transport` per `(proxyURL, timeout)` (`ClearHTTPClientCache`) + cached GigaChat TLS clients, universal Model Context Protocol (MCP v2.0.0) server over SSE/POST with Bearer auth predicate (`SetAuthCheck`), callback hooks (`SetChecklistFunc`, `SetMediaLister`), Draft-First article/page tools (`sitecraft_list_articles`, `sitecraft_get_article`, `sitecraft_list_blocks`, `sitecraft_update_block` with revisions, `sitecraft_list_pages`, `sitecraft_create_page`, `sitecraft_list_redirects`, `sitecraft_create_redirect`, `sitecraft_list_media`, `sitecraft_get_checklist`), MCP resources (`sitecraft://settings` with secrets omitted & PII masked, `sitecraft://checklist`, `sitecraft://blocks`), OpenAPI 3.1 agent schema, thin crypto wrappers delegating to `internal/secrets`, Draft-First policy enforcement, and 152-FZ PII masking.
- `internal/auth/` — Session authentication, idempotent `SQLStore.Close()` waiting for cleanup worker exit + `CloseSessionManager`, password hashing (`bcrypt`), route protection middleware (`RequireAdminAuth`), and `nosurf` CSRF protection (`CSRFProtection`, `CSRFTokenFromContext`).
- `internal/cache/` — In-memory caching with `sync.RWMutex`, page-scoped block caching (`blocksByPage`), lock-free `atomic.Pointer` redirect snapshot (`LookupRedirect`, `RedirectsStats`), and automatic invalidation on data mutations.
- `internal/checker/` — Site launch readiness verification engine (Setup Checklist: contacts, payment, 152-FZ, analytics, Telegram bot, SSL).
- `internal/cli/` — Unified Cobra CLI subcommands (`admin set-password`, atomic `VACUUM INTO` SQLite `backup`, `init` wizard, `fleet create|start|stop|restart|list|status|update|rollback|backup|export|caddyfile`, systemd/Caddyfile renderers).
- `internal/data/` — JSON preset loader (`preset.go`), shared `bluemonday` HTML sanitization (`sanitize.go`: `SanitizeArticleHTML`, `NewArticleHTMLPolicy`), and modular domain repository (`repository.go`, `repo_settings.go` with transparent AES-256-GCM encryption/decryption of secrets via `internal/secrets`, `repo_blocks.go` with page-scoped blocks, custom pages, and revision undo, `repo_articles.go`, `repo_services.go`, `repo_leads.go` including `GetLeadByID` and JSON payload attribution, `repo_notifications.go` with rolling 100-row `notification_logs`, `repo_reviews.go`, `repo_booking.go`, `repo_redirects.go` with zero-copy `FindRedirect` via `LookupRedirect`) bridging `internal/db` with domain models.
- `internal/db/` — Database connection management (`connection.go` normalizing `file:` URIs before `os.MkdirAll`), `PostgresDBTX` adapter (`postgres_adapter.go`: `RebindPostgres`, `WithTxAware`, `ResolveDSN`, `IsPostgresDSN`), `pg_advisory_lock` coordination for PostgreSQL goose migrations (`00001`–`00006`, including `page_block_revisions`, `media_meta`, `commerce_config`, `notification_logs`), goose migration runner, and sqlc-generated type-safe queries (`Querier`, `Queries`, models).
- `internal/events/` — Internal asynchronous event bus (`MemoryBus` with `SubscribeCancelable` for SSE cleanup; `LeadCreatedEvent`, `OrderPaidEvent`, `OrderUpdatedEvent`, `SiteMutatedEvent`, `ChatMessageEvent`).
- `internal/exporter/` — Full Static Site Generation (SSG) exporter (`ExportOptions{BaseURL, MediaDir}`, `ExportStaticSiteWithOptions` covering `/`, `/blog/*`, `/privacy`, `/terms`, `/shop`, `/careers`, published custom pages, `sitemap.xml`, `robots.txt`, embedded assets, and `/media/raw` + aliased cached thumbnails) and shared SEO builders (`seo.go`: `BuildSitemapXML`, `RobotsTxtContent`).
- `internal/i18n/` — Multi-language catalog, URL/cookie/header negotiation, request origin/path context propagation (`WithRequestURL`, `RequestURL` in `HTTPMiddleware` for absolute SEO `hreflang` URLs), and localized validation.
- `internal/importer/` — WXR/XML WordPress importer and parser, content transformer using `data.NewArticleHTMLPolicy()`, and 301-redirect generator.
- `internal/media/` — Pure-Go image processing, configurable path accessors (`BaseDir`, `OriginalsDir`, `CacheDir`), safe `DeleteFile` via `os.OpenRoot`, allowlisted thumbnail generation (`ParseAllowedDimensions`, `MaxThumbnailDimension = 2560`, aspect-ratio `fitWithinBounds`, `DecodeConfig` guard), optional `cwebp` sidecar WebP encoding (kept only when smaller than JPEG/PNG), sandboxed SVG serving (`Content-Security-Policy: sandbox` + `attachment`), and static media caching.
- `internal/models/` — Domain models and DTOs (booking, ecommerce including `CommerceConfig`, content including `CustomPage`, `PageBlockRevision`, `NotificationLog`, `LeadsAnalytics`, `IsReservedPageSlug`, fleet, seo, activity, chat, b2b, redirect).
- `internal/modules/` — Business logic extensions (payment processing via `PaymentProvider`, YooKassa `CreatePayment` metadata + `GetPaymentStatus` back-verification, `MockPaymentProvider` `/payment/success` redirect).
- `internal/notifications/` — Async notifications (HTML-escaped Telegram Bot relay, CRM webhooks, rolling `notification_logs` persistence via `RegisterSubscribersWithRepo`, RFC 5545 iCal `.ics` generator `GenerateICS` + booking reminders).
- `internal/secrets/` — Pure stdlib AES-256-GCM encryption/decryption (`enc:v1:`, legacy plaintext fallback, `SITECRAFT_SECRET_KEY` required in production, per-instance `.sitecraft_master.key` in dev/standalone) and domain-separated HMAC-SHA256 helpers (`DeriveSubkey`, `SignToken`, `VerifyToken`).
- `internal/server/` — Root Chi HTTP server, middleware stack (RequestID, RealIP, Slog, Recoverer, `HTTPMaxBodySizeMiddleware`, Compress, CSRF, UTM, `HTTPABTestingMiddleware`, i18n, 301-redirects), per-IP rate limiting (`ratelimit.go`), public SSR pages (`public_pages.go` including `GET /{slug}` custom pages and shared `exporter` sitemap/robots), public HTMX/JSON/SSE endpoints (`public_api.go` with UTM/AB attribution, Turnstile verification via `turnstile.go`, atomic double-booking guard, HMAC-signed `HandleBookingAction`), commercial flows (`commerce.go`: `commerce_config`, transactional `DecrementServiceStock` + order + coupon, `GET /payment/success`, back-verified idempotent `POST /api/payment/webhook`, B2B invoices), real depersonalized cached `HandleRecentActivity`, moderated `HandleSubmitReview`, EventBus-driven `HandleChatSSE`/`HandleTrackSSE`, admin-protected `/fleet` (`SITECRAFT_FLEET_DIR`), modular admin endpoints (`admin_routes.go`, `admin_auth.go`, `admin_blocks.go` with multi-page & revision undo, `admin_orders.go`, `admin_coupons.go`, `admin_directory.go` for careers/resources/branches, `admin_articles.go`, `admin_services.go`, `admin_theme.go`, `admin_leads.go`, `admin_importer.go`, `admin_ai.go`, `admin_media.go` with alt-meta/usage/delete, `admin_settings.go` with `commerce_config` & notification log retry, `admin_reviews.go`, `admin.go`) with `/admin/*` + `/client/*` aliases and `admin-toast` triggers, Bearer-protected MCP AI Agent API (`agent_api.go`), route registration, `NewHTTPServer` header/idle timeouts, and graceful shutdown.
- `internal/testutil/` — Test helpers and isolated database/session fixtures (`NewTestRepo(t)` and `NewTestSessionManager(t, sqlDB)` with automatic `t.Cleanup`).
- `internal/theme/` — Global theme preset switcher, token bridge (Modern Bright, Luxury Editorial, Dark Premium, Swiss Bold), and image palette extraction engine (`palette.go`) calculating 60-30-10 palettes from uploaded logos and images.
- `internal/typography/` — Safe article HTML sanitization (`SanitizeArticleHTML`, `NewArticleHTMLPolicy`) and Russian typographic formatting helpers shared cleanly with `ui/`.

## Local Contracts

- Go 1.27 standard library idioms; zero external CGO dependencies in default build (`modernc.org/sqlite`).
- Database Dual-Engine Ready: all DB interactions go through `db.Querier` or `data.Repository`. Schema changes are written as ANSI SQL migrations in `sql/migrations/sqlite/` and `sql/migrations/postgres/` using integer `0`/`1` flag columns (matching `= 0` / `= 1` predicates in shared `sql/queries/*.sql`). PostgreSQL connections wrap `sql.DB` and `sql.Tx` in `PostgresDBTX` (`WithTxAware(tx)`) to rebind `?` placeholders to `$1..$N`.
- Concurrency & Thread safety: shared in-memory state must be guarded by `sync.RWMutex` or channel coordination. SQLite connections configured with 1 writer and N readers in WAL mode.
- Structured logging: use standard `log/slog` for operational, audit, and security logs.
- Security & Sanitization:
  - `data.SanitizeArticleHTML` sanitizes `article.Content` on every `SaveArticle` call; `HandleBlogPost` hides drafts (`is_published == 0`) from unauthenticated visitors (`404`) and serves admin draft previews with `Cache-Control: private, no-cache, no-store, must-revalidate`.
  - `/api/v1/mcp*` and `/api/v1/agent/*` require constant-time Bearer token auth (`RequireAgentAuth`, fail-closed without `SITECRAFT_MCP_TOKEN_HASH` / `SITECRAFT_MCP_TOKEN`).
  - Admin/client routes and `/fleet` enforce SCS sessions (`RequireAdminAuth`), `auth.CSRFProtection` (`X-CSRF-Token` / `csrf_token`, `Path: "/"`), POST-only logout (`/admin/logout`, `/client/logout`), mandatory `current_password` on password changes, per-IP rate limiting (`loginLimiter`, `formLimiter`), and zero default passwords in production (`APP_ENV=production` / `SITECRAFT_ENV=production` require `ADMIN_PASSWORD` or generate a one-time startup bootstrap password).
  - `SITECRAFT_SECRET_KEY` (or `ADMIN_SECRET_KEY`) is required in production for encrypting secrets at rest (`internal/secrets/secrets.go`: `ai_api_key_encrypted`, `telegram_bot_token`, `payment_secret`, `turnstile_secret_key`) and HMAC booking action tokens; non-production uses a `0600` `.sitecraft_master.key` in the data dir (or ephemeral key under `go test`).
  - Public forms (`HandleCreateLead`, `HandleApplyVacancy`, `HandleSubmitReview`, `HandleCheckout`, `HandleCreatePayment`) enforce honeypots, rune-length bounds, and `HTTPMaxBodySizeMiddleware` (`http.MaxBytesReader`). `HandleSubmitReview` validates `rating` (1–5) and queues new reviews as `is_published = 0` for moderation. `HandleSetLang` validates local `Referer` targets; `HandleAdminExportLeadsCSV` uses `encoding/csv` with formula escaping; `NewHTTPServer` sets `ReadHeaderTimeout` and `IdleTimeout` with zero `WriteTimeout` for SSE.
- Granular Cache-Control: adhere to caching policies (`public, max-age=...` for static/public cacheable routes; `private, no-cache, no-store` for authenticated `/admin` routes).
- HTMX Responses: handlers return partial Templ components or OOB swaps for dynamic interactions. Admin mutation handlers emit `HX-Trigger-After-Settle` JSON `{"admin-toast":{"message":"...","tone":"success|error|warning|info"}}` (decoded on the client by `ui/assets/js/admin-ux.js` because htmx 4 ignores `HX-Trigger-After-Settle` and Fetch decodes headers as Latin-1); keep `HX-Trigger: refreshChecklist` separate.

## Work Guidance

- Grep all callers (`callers`) before modifying function signatures, route handlers, or service interfaces.
- Prioritize platform and Go stdlib capabilities before introducing external dependencies.
- Any non-trivial business logic, parser, auth check, or money-related calculation must include a focused unit test.
- Mark intentional shortcuts clearly: `// shortcut: <limit>, <upgrade condition>`.
- Never compromise trust boundary validation, error handling that prevents data loss, or user data privacy.
- **Recipe: How to add an HTMX / HTTP endpoint**:
  1. Define request DTO, validation, and sanitization (honeypot + `bluemonday`) in `internal/server/public_api.go` (or a dedicated `internal/server/<domain>.go` file).
  2. Implement handler returning a partial Templ component (e.g. `component.Render(ctx, w)` with HTTP 200/422).
  3. Register route in Chi router (`internal/server/server.go`).
  4. Write a compact integration test using `testutil.NewTestApp(t)` and `httptest.NewRecorder()`.
- **Recipe: How to write an isolated database test**:
  1. Initialize app with `app := testutil.NewTestApp(t)`.
  2. Cleanup is automatic via `t.Cleanup` (`app.Close()`).
  3. Query or mutate data via `app.Repo` or `app.DB` with complete isolation and migrations applied.
- **Testing & E2E notes**: Server-side HTML partials are verified via `httptest`, while real DOM flows, No-JS progressive enhancement, responsive/z-index/`prefers-reduced-motion` checks, and `axe-core` WCAG 2.1 AA audits run in `e2e/` under `//go:build e2e` (`chromedp` + vendored `axe.min.js`, zero Node.js in Go binaries) via `mise run test:e2e:browser`.
- **Validation shortcuts & risks**: Validation in `review.go` checks byte length `len(name) < 2` (UTF-8 Cyrillic 1 char = 2 bytes); upgrade to `utf8.RuneCountInString` when single-character Unicode validation is required.

## Verification

- Run internal tests & sqlc schema verification: `go test -v -race ./internal/...` and `mise run sqlc:check`
- Trust-boundary fuzzing & coverage gates: `mise run fuzz` and `mise run test:cover`
- HTTP load benchmark (`0 SQLITE_BUSY` / p95): `mise run bench:http`
- Live PostgreSQL integration: `TEST_POSTGRES_DSN=postgres://... go test -v -race -run TestPostgresIntegration ./internal/db/... ./internal/data/... ./internal/auth/...`
- Full package compilation: `go build -o /dev/null ./...`

## Child DOX Index

None. Flat Go package hierarchy owned collectively by `internal/AGENTS.md`.

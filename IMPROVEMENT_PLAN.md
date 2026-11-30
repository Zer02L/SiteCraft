# План улучшений SiteCraft

> Единый трекер задач по усилению безопасности, устранению сломанных сценариев, ускорению рендеринга и развитию инженерной инфраструктуры **SiteCraft**.
> Для отметки выполнения замените `- [ ]` на `- [x]` как у конкретных задач, так и у соответствующих разделов в сводке.

## Сводка по разделам

- [x] **Раздел P0:** Критичная безопасность (AI/MCP, XSS, CSRF, аутентификация, медиа, редиректы, CSV, HTTP-таймауты)
- [x] **Раздел P1:** Сломанные сценарии и заглушки (CRUD админки, PostgreSQL Dual-Engine, коммерческие эндпоинты, GigaChat)
- [x] **Раздел P2:** Производительность, PageSpeed 100/100 и архитектура (Zero-CDN, кэширование, горячие пути, Templ-фрагменты)
- [x] **Раздел P3:** Фронтенд (Modern Web), декомпозиция, тесты, CI и гигиена репозитория

### Рекомендуемая очерёдность спринтов

1. **Спринт 1 (Security & Admin Fix):** разделы **P0** + **P1.1** — закрытие уязвимостей и починка базового CRUD в админке.
2. **Спринт 2 (Data & Speed):** разделы **P1.2–P1.3** + **P2** — совместимость с PostgreSQL, замена коммерческих заглушек, ускорение публичных страниц и горячих путей.
3. **Спринт 3 (Polish & Gates):** раздел **P3** — нативные HTML/CSS-примитивы на витрине, декомпозиция, тесты, CI и обновление DOX.

---

## P0. Критичная безопасность

### P0.1. Авторизация MCP / Agent API и закрытие Stored XSS в блоге

- [x] Защитить `/api/v1/mcp`, `/api/v1/mcp/message` и `/api/v1/agent/*` Bearer-токеном (хранение хэша в `site_settings` или переменных окружения; файлы: [internal/server/server.go](internal/server/server.go) строки 164–172, [internal/server/agent_api.go](internal/server/agent_api.go), [internal/ai/mcp.go](internal/ai/mcp.go)).
- [x] Вынести общую политику `bluemonday` и санитизировать `article.Content` на уровне [internal/data/repo_articles.go](internal/data/repo_articles.go) (`SaveArticle`), а не только в [internal/importer/wordpress.go](internal/importer/wordpress.go).
- [x] В `HandleBlogPost` ([internal/server/server.go](internal/server/server.go), строки 532–548) запретить показ неопубликованных статей (`is_published == 0`) неавторизованным пользователям и проверить безопасный вывод в [ui/pages/blog_post.templ](ui/pages/blog_post.templ) (строка 76).
- [x] Добавить тесты: ответ `401 Unauthorized` без токена на `/api/v1/mcp` и `/api/v1/agent/*`, вырезание `<script>` при сохранении статьи, возврат `404` для черновика без админ-сессии.

### P0.2. Подключение CSRF и усиление аутентификации админки

- [x] Подключить `auth.CSRFProtection` ([internal/auth/auth.go](internal/auth/auth.go), строки 80–102) в [internal/server/admin_routes.go](internal/server/admin_routes.go) и передавать CSRF-токен во все HTML-формы и HTMX-запросы (`hx-headers` или meta-тег).
- [x] В `HandleAdminChangePassword` ([internal/server/admin_auth.go](internal/server/admin_auth.go), строки 72–84) сделать проверку `current_password` строго обязательной (убрать пропуск проверки при пустом поле).
- [x] Убрать небезопасные дефолтные пароли (`admin`, `sitecraft`, `admin123` в [internal/server/admin_auth.go](internal/server/admin_auth.go), строки 40–42) в production-режиме (генерировать одноразовый пароль при первом запуске или требовать `ADMIN_PASSWORD`), добавить rate-limiting на `POST /admin/login` и публичные формы (`/api/leads`, `/api/reviews`, `/api/careers/apply`).
- [x] Перевести выход из админки (`/admin/logout` и `/client/logout`) с `GET` на `POST` ([internal/server/admin_routes.go](internal/server/admin_routes.go), строки 16, 21).
- [x] Убрать захардкоженный fallback мастер-ключа в [internal/ai/crypto.go](internal/ai/crypto.go) (строка 25): требовать `SITECRAFT_SECRET_KEY` в production или генерировать уникальный файл-ключ в data-каталоге инстанса.

### P0.3. Уязвимости медиа-пайплайна, редиректов, CSV и HTTP-таймауты

- [x] Ограничить допустимые размеры миниатюр в `ParseDimensions` ([internal/media/media.go](internal/media/media.go), строки 131–154) разрешённым списком (allowlist) или верхним порогом (например, до `2560px`) для защиты от OOM DoS и переделать масштабирование с сохранением пропорций вместо растягивания `BiLinear.Scale`.
- [x] Ограничить отдачу загруженных `.svg` в [internal/media/media.go](internal/media/media.go) (строки 28, 89–91, 229–263): выставлять `Content-Security-Policy: sandbox` / `Content-Disposition: attachment` или санитизировать SVG при загрузке.
- [x] Исправить Open Redirect в `HandleSetLang` ([internal/server/server.go](internal/server/server.go), строки 267–283): валидировать `Referer`, разрешая только локальные пути того же хоста.
- [x] Переписать `HandleAdminExportLeadsCSV` ([internal/server/admin_leads.go](internal/server/admin_leads.go), строки 37–50) на стандартный `encoding/csv` и экранировать потенциальные формулы Excel (`=`, `+`, `-`, `@`).
- [x] Добавить `ReadHeaderTimeout` и `IdleTimeout` (а также `http.MaxBytesReader` для POST-форм) в `http.Server` ([internal/server/server.go](internal/server/server.go), строки 738–741), не нарушая долгие SSE-потоки.
- [x] Добавить проверку honeypot и валидацию/ограничение длины полей в публичных формах (`HandleCreateLead`, `HandleApplyVacancy`, `HandleSubmitReview`).

---

## P1. Сломанные сценарии и незавершённые модули

### P1.1. Починка CRUD статей, услуг, медиа и тостов в админке

- [x] Унифицировать пути HTMX в шаблонах админки на `/admin/*` или добавить недостающие POST-алиасы `/client/articles/*`, `/client/services/*`, а также реализовать ручки очистки/восстановления корзины (`trash/empty`) ([internal/server/admin_routes.go](internal/server/admin_routes.go), [ui/pages/client_admin_article_form.templ](ui/pages/client_admin_article_form.templ), [ui/pages/client_admin_service_form.templ](ui/pages/client_admin_service_form.templ), [ui/pages/client_admin_articles.templ](ui/pages/client_admin_articles.templ), [ui/pages/client_admin_services.templ](ui/pages/client_admin_services.templ)).
- [x] Перевести `HandleAdminTabArticles` ([internal/server/admin_articles.go](internal/server/admin_articles.go), строки 13–18) на выборку всех статей (включая черновики Draft-First и вкладку `?view=trash`) вместо `ListPublishedArticles` ([sql/queries/articles.sql](sql/queries/articles.sql)).
- [x] В `HandleAdminSaveArticle` ([internal/server/admin_articles.go](internal/server/admin_articles.go), строки 38–72) обрабатывать загрузку/удаление `cover_image`, сохранять `tags`, `seo_title` и `seo_description` (не затирать существующую обложку при редактировании).
- [x] В `HandleAdminTabServices` ([internal/server/admin_services.go](internal/server/admin_services.go), строки 14–19) поддержать фильтры `?filter=all|active|hidden|trash` и корректную выборку скрытых/удалённых услуг.
- [x] В `scanMediaFiles` ([internal/server/admin_media.go](internal/server/admin_media.go), строка 20) брать путь к оригиналам из `s.Media`, а не хардкодить `data/uploads/originals` (исправит multi-tenant запуск с `--dir`).
- [x] Исправить имя события тоста `adminToast` на `admin-toast` в [internal/server/admin_auth.go](internal/server/admin_auth.go) (строка 104) в соответствии с [ui/pages/client_admin.templ](ui/pages/client_admin.templ) (строка 390).

### P1.2. Реальная совместимость Dual-Engine с PostgreSQL

- [x] Убрать raw SQL с плейсхолдерами `?` в [internal/data/repo_reviews.go](internal/data/repo_reviews.go) (строки 44, 50) и [main.go](main.go) (строки 125, 232), перевести на `sqlc`-запросы.
- [x] Обеспечить корректные `$1`-плейсхолдеры для `pgx` (второй target `postgresql` в [sqlc.yaml](sqlc.yaml) за общим интерфейсом `db.Querier` или адаптер `DBTX` для Postgres) и добавить проверку совместимости миграций и запросов.

### P1.3. Замена заглушек в коммерческих модулях и интеграция GigaChat

- [x] Заменить выдуманные имена в `HandleRecentActivity` ([internal/server/server.go](internal/server/server.go), строки 256–264) на обезличенные реальные заявки/заказы с кэшированием через `cache.SetRecentActivity`.
- [x] В `HandleSubmitReview` ([internal/server/server.go](internal/server/server.go), строки 358–383) читать реальный `rating` (1–5) и сохранять отзыв на модерацию (`IsPublished: 0`), а не публиковать автоматически.
- [x] Связать `HandleCheckout`, `HandleValidateCoupon`, `HandleCreatePayment`, `HandlePaymentModal` и `HandleInvoice` с таблицами `orders`/`coupons` и модулем [internal/modules/payment.go](internal/modules/payment.go) (валидация срока/лимита промокодов, создание заказа, реальный расчёт счёта).
- [x] Реализовать динамический `HandleSitemap` (включая опубликованные статьи `/blog/{slug}`, `/shop`, `/careers`, абсолютный URL и `lastmod`) и корректный формат RFC 5545 в `HandleDownloadICS` (используя [internal/notifications/reminders.go](internal/notifications/reminders.go)).
- [x] Реализовать реальный SSE-стриминг в `HandleChatSSE` и `HandleTrackSSE` (подписка на `EventBus` + keepalive) и реальные данные в `HandleFleetDashboard` (закрыв `/fleet` админ-авторизацией).
- [x] В [internal/ai/gigachat.go](internal/ai/gigachat.go) добавить OAuth-обмен ключа на 30-минутный `access_token` с кэшированием, автообновлением и поддержкой сертификатов Минцифры РФ.

---

## P2. Производительность, PageSpeed 100/100 и архитектура

### P2.1. Zero-CDN и кэширование статики

- [x] Убрать синхронную загрузку `telegram-web-app.js` из `<head>` в [ui/layouts/base.templ](ui/layouts/base.templ) (строка 68) для обычных посетителей (подключать по флагу настройки TMA или динамически/лениво).
- [x] Добавить `defer` для `htmx.min.js` и `hx-alpine-compat.js` в [ui/layouts/base.templ](ui/layouts/base.templ) (строки 63–65).
- [x] Заменить захардкоженный `?v=preview_live_v2` ([ui/layouts/base.templ](ui/layouts/base.templ), строка 108) на content-hash ассетов из `ui.AssetsFS()`, вычисляемый один раз при старте бинарника.
- [x] Ограничить `HTTPABTestingMiddleware` ([internal/server/middleware.go](internal/server/middleware.go), строки 30–60): не ставить `Set-Cookie: sitecraft_ab` на `/assets/*`, `/media/*`, `/api/*`, `/health` и запросы ботов, чтобы не ломать кэш Nginx/CDN.
- [x] Пересмотреть приоритет `localStorage.getItem('sitecraft_theme')` в [ui/layouts/base.templ](ui/layouts/base.templ) (строка 129), чтобы смена темы сайта в админке применялась и у вернувшихся посетителей.

### P2.2. Горячий путь, память и корректное завершение ресурсов

- [x] Убрать полное копирование map редиректов на каждом HTTP-запросе в `FindRedirect` ([internal/data/repo_redirects.go](internal/data/repo_redirects.go), строки 70–71; [internal/cache/cache.go](internal/cache/cache.go), строки 173–184) — заменить на `LookupRedirect(key)` под `RLock` или `atomic.Pointer`.
- [x] Кэшировать `http.Client` и `http.Transport` в [internal/ai/provider.go](internal/ai/provider.go) (строка 199), чтобы не создавать новый пул соединений при каждом вызове `GetAIProvider`.
- [x] Вызывать `SQLStore.Close()` ([internal/auth/store.go](internal/auth/store.go), строки 22, 104) при graceful shutdown в [main.go](main.go) и в `t.Cleanup` внутри [internal/testutil/testapp.go](internal/testutil/testapp.go).

### P2.3. Отказ от сырого HTML в Go-хендлерах

- [x] Вынести инлайновые HTML-ответы из [internal/server/server.go](internal/server/server.go) (`HandleCreateLead`, `HandleApplyVacancy`, `HandleSubmitReview`, `HandleCheckout`, `HandleValidateCoupon`, `HandleBookingAction`, `HandleTrackStatusPartial`) в типизированные Templ-фрагменты на семантических токенах (убрать захардкоженные `text-white`, `bg-slate-900`, `text-slate-300`).

---

## P3. Фронтенд, декомпозиция, тесты, CI и гигиена

### P3.1. Закрыть все 13 замечаний Modern Web Linter

- [x] Перевести 6 оставшихся публичных оверлеев `fixed inset-0 z-50` на нативный `<dialog>` ([ui/components/base/modal.templ](ui/components/base/modal.templ), [ui/components/cart_drawer.templ](ui/components/cart_drawer.templ), [ui/components/payment.templ](ui/components/payment.templ), [ui/components/cinematic/view_transitions.templ](ui/components/cinematic/view_transitions.templ), [ui/pages/shop_catalog.templ](ui/pages/shop_catalog.templ), [ui/pages/fleet.templ](ui/pages/fleet.templ)).
- [x] Заменить `@click.outside` в [ui/components/header.templ](ui/components/header.templ) (строка 127) на нативный Popover API (`popover="auto"`).
- [x] Проверить 6 случаев `window.addEventListener('resize')` в `base.templ`, `admin-blocks-editor.js` и cinematic-компонентах — перевести раскладку на CSS Container Queries (`@container`) или `ResizeObserver` для canvas/WebGL.

### P3.2. Декомпозиция разросшихся файлов

- [x] Разбить [ui/pages/admin_blocks/token_tuner.templ](ui/pages/admin_blocks/token_tuner.templ) (1 092 строки) на подкомпоненты (пресеты, экстрактор палитры, тонкие токены, типографика).
- [x] Модуляризировать [ui/assets/js/admin-blocks-editor.js](ui/assets/js/admin-blocks-editor.js) (1 080 строк).
- [x] Вынести публичные страницы и публичные HTMX/API-хендлеры из [internal/server/server.go](internal/server/server.go) (799 строк) в отдельные файлы пакета `server` (`public_pages.go`, `public_api.go`).

### P3.3. Тесты и CI Quality Gates

- [x] Поднять тестовое покрытие критичных пакетов: интеграционные тесты на все CRUD-сценарии админки (статьи, услуги, медиа, отзывы, настройки, смена пароля), а также тесты для `internal/ai`, `internal/exporter`, `ui/pages` и `ui/sections`.
- [x] Обновить [mise.toml](mise.toml) (строки 105–125) и [.github/workflows/ci.yml](.github/workflows/ci.yml): добавить `go test -race ./...`, `lint:modern-web` и `agnix:check` в `check`; исправить glob в `check:clean` на рекурсивную проверку всех `*_templ.go`.

### P3.4. Актуализация DOX и зачистка наследия PocketBase

- [x] Обновить [AGENTS.md](AGENTS.md) и [internal/AGENTS.md](internal/AGENTS.md): убрать устаревшие упоминания удалённого `internal/handlers/` и `bimg` (зафиксировать Pure-Go `golang.org/x/image` и `CGO=0`).
- [x] Перевести дефолтный путь БД с `pb_data/sitecraft.db` ([internal/db/connection.go](internal/db/connection.go), строка 34; [main.go](main.go), строка 307) на `data/sitecraft.db` с мягким фоллбэком, если `pb_data/sitecraft.db` уже существует.

---

## Контрольная проверка

После завершения каждого этапа прогонять полный набор проверок:

```bash
mise run check
go test -race ./...
mise run lint:modern-web
mise run md:lint
mise run links:check
```

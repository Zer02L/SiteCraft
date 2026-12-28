# План безопасности сайтов на SiteCraft

Документ фиксирует текущее состояние защиты сайтов, уже выполненные меры и пошаговый план усиления безопасности (SSR, HTMX API, админка, платежи, деплой и SSG-экспорт).

## 1. Что уже реализовано

### До и во время базового аудита

- Админ-панель и `/fleet`: SCS-сессии (`HttpOnly`, `SameSite=Lax`), `bcrypt`, `nosurf` CSRF, POST-only logout, обязательный `current_password` при смене пароля, отсутствие дефолтного пароля в production, `loginLimiter` (5/мин).
- Секреты и интеграции: шифрование ключей в БД (`enc:v1:`, AES-256-GCM через `internal/secrets`), fail-closed Bearer-авторизация MCP/Agent API, HMAC-подпись для `/api/booking/action`, обратная верификация платежей ЮKassa.
- Контент и формы: `bluemonday` для статей и блоков, `os.OpenRoot` и CSP-sandbox + `attachment` для SVG, honeypot + опциональный Turnstile, `http.MaxBytesReader`, экранирование формул в CSV, защита от open redirect в `/api/lang/{code}`.

### Уже закрыто (Волна 0)

- `HTTPSecurityHeadersMiddleware` (`internal/server/middleware.go`, подключён в `internal/server/server.go`): `X-Content-Type-Options: nosniff`, `X-Frame-Options: SAMEORIGIN`, `Referrer-Policy: strict-origin-when-cross-origin`, `Permissions-Policy: camera=(), microphone=(), geolocation=()`, `Strict-Transport-Security` при HTTPS.
- Единая проверка production-режима через `secrets.IsProductionEnv()` в `internal/auth/auth.go` (`APP_ENV=production` / `SITECRAFT_ENV=production`).
- `APP_ENV=production` прописан в `deploy/systemd/sitecraft.service`, `deploy/systemd/sitecraft@.service` и `deploy/podman/sitecraft.container`.
- В `deploy/nginx/sitecraft.conf` добавлены `server_tokens off`, `Permissions-Policy` и `Strict-Transport-Security`.
- Санитизация цветов в `RenderCustomTokens` (`ui/layouts/seo.go`), строгая проверка цифр для `yandex_metrika_id` (`internal/server/admin_settings.go`), проверка цели редиректа в `HandleAdminCreateRedirect` (`internal/server/admin_importer.go`).
- Проверка `e.origin === window.location.origin` и отказ от `'*'` в `postMessage` (`ui/layouts/base.templ`, `ui/assets/js/admin-blocks-editor.js`, `ui/assets/js/admin-palette-extractor.js`).
- `formLimiter` подключён к `/api/cart/checkout`, `/api/cart/validate-coupon`, `/api/payment/create` и `/api/chat/send`; `/health` больше не отдаёт сырой `err.Error()`.

## 2. Волна 1 — Обязательные исправления (деньги, ПДн / 152-ФЗ, SSRF)

### 2.1. Целостность цен в коммерческих эндпоинтах

- **Проблема:** в `internal/server/commerce.go` (`HandleCheckout`, строки 219–253) при неизвестном `id` позиции (не найдена в `services` и `upsellMap`) принимается `it.Price` от клиента. В `HandleCreatePayment` при переданном `service_id` клиентский `amount` может переопределять цену услуги.
- **Решение:**
  - В `HandleCheckout` возвращать `422 Unprocessable Entity`, если `id` пустой или не найден ни в `services`, ни в `upsellMap`.
  - В `HandleCreatePayment`: при непустом `service_id` брать цену строго из БД (если услуга не найдена — `404`/`422`), игнорируя клиентский `amount`. Свободную сумму разрешать только без `order_code` и без `service_id`.
- **Тесты:** обновить `internal/server/p2_test.go` (если используется несуществующий `svc-p2-1`), добавить тест на отклонение подменённой/неизвестной позиции в `HandleCheckout` и переопределения цены в `HandleCreatePayment`.

### 2.2. Закрытие IDOR и утечек ПДн (152-ФЗ)

- **Проблема 1 — `calendar.ics`:** `/api/booking/calendar.ics?lead_id=...` (`internal/server/public_api.go`) читает `lead.Name` и `lead.Source` из БД без проверки подписи.
  - **Решение:** перевести чтение по `lead_id` на HMAC-подпись (`exp` + `sig` через `secrets.VerifyToken("booking_ics", ...)`), как в `HandleBookingAction`. Без подписи генерировать `.ics` только из явных `date`/`time` без обращения к БД. Обновить `internal/server/p1_test.go` (строки 745–765).
- **Проблема 2 — трекер и счета (`/track/{code}`, `/invoice/{code}`, `/api/track/status/{code}`):** код заказа `ORD-XXXXXX` (6 hex-символов ≈ 16.7 млн комбинаций) без rate limit, а страницы отдают ФИО, телефон и заметки полностью.
  - **Решение:**
    - Добавить отдельный `lookupLimiter` (30 req/min с IP) на `/track/{code}`, `/track`, `/invoice/{code}` и `/api/track/status/{code}`.
    - Для **новых** заказов генерировать `order_code` длиной 10–12 символов (криптостойкий hex/base32); старые 6-символьные коды оставить рабочими.
    - Для неавторизованных посетителей маскировать ФИО и телефон (`Иван П.`, `+7 *** ***-77-66`); полные данные показывать только при активной админ-сессии.
- **Проблема 3 — живой чат (`/api/chat/history`, `/api/chat/sse`, `/api/chat/send`):** `ui/components/chat_widget.templ` (строка 19) генерирует `session_id` через `Math.random().toString(36)` (~36 бит энтропии), а сервер отдаёт историю любому по открытому `?session_id=`.
  - **Решение:**
    - Выдавать и проверять `session_id` через серверную `HttpOnly; SameSite=Lax` cookie (`sitecraft_chat_sid`, CSPRNG `crypto/rand` 128+ бит), с `Secure` в production/HTTPS.
    - Игнорировать чужой `session_id` из query/form для неавторизованных пользователей; убрать генерацию ID через `Math.random()` из `chat_widget.templ`.
    - Добавить тест, что запрос с чужим `session_id` не возвращает чужую историю и не подключается к чужому SSE-каналу.

### 2.3. SSRF-защита исходящих вебхуков

- **Проблема:** `sendWebhook` в `internal/notifications/notifications.go` делает `POST` на `settings.WebhookURL` без проверки схемы и целевого IP (риск доступа к `169.254.169.254`, `127.0.0.1`, внутренним сервисам).
- **Решение:**
  - Проверять схему URL: только `http` или `https`, непустой host.
  - В кастомном `http.Transport.DialContext` резолвить адрес, проверять **каждый** IP и блокировать: loopback (`127.0.0.0/8`, `::1`), RFC1918 (`10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`), link-local / cloud metadata (`169.254.0.0/16`, `fe80::/10`), multicast и unspecified (`0.0.0.0`, `::`).
  - Отключать автоматический редирект (или перепроверять цель каждого редиректа).
  - Не включать жёсткую блокировку `localhost` по умолчанию для `internal/ai`, чтобы сохранить совместимость с локальными Ollama / LM Studio (вынести опциональную защиту AI за флаг окружения при необходимости).
  - Сохранить возможность тестовой подмены транспорта через `notifications.SetHTTPClient` (`notifications_test.go`, `delivery_log_test.go`).

### 2.4. Инвалидация прочих сессий при смене пароля

- **Проблема:** `HandleAdminChangePassword` (`internal/server/admin_auth.go`) меняет хэш пароля, но остальные активные сессии админа в таблице `sessions` (`internal/auth/store.go`) остаются действительными до 24 часов.
- **Решение:**
  - Добавить в `auth.SQLStore` метод `DeleteAllExcept(keepToken string) error` (с учётом `$1` для PostgreSQL и `?` для SQLite).
  - После успешной смены пароля вызывать `RenewToken` и удалять все остальные строки в `sessions`.
  - В production учитывать, что логи с `bootstrap_password` могут попадать во внешние агрегаторы: документировать обязательное задание `ADMIN_PASSWORD` через env/secret.

### 2.5. Rate limit на `/api/payment/webhook`

- **Проблема:** эндпоинт защищён обратной проверкой через `GetPaymentStatus`, но не ограничен по частоте — злоумышленник может спамить исходящими запросами к API ЮKassa.
- **Решение:** добавить `webhookLimiter` (например, 60 req/min с IP) на `POST /api/payment/webhook`.

## 3. Волна 2 — Браузерная и сетевая защита (без поломки UX и кэша)

### 3.1. Защита публичных POST-эндпоинтов от CSRF через `http.CrossOriginProtection`

- **Почему не `nosurf` на публичных страницах:** `nosurf` требует CSRF-cookie и токен в HTML, что мешает CDN/кэшированию и статическому экспорту (SSG).
- **Решение:** использовать встроенный в Go 1.27 `http.NewCrossOriginProtection()` на группе публичных мутирующих маршрутов (`/api/leads`, `/api/careers/apply`, `/api/reviews`, `/api/cart/checkout`, `/api/cart/validate-coupon`, `/api/payment/create`, `/api/chat/send`). Внешний `/api/payment/webhook` оставить в исключении (`AddInsecureBypassPattern`).
- **Тесты:** проверить, что cross-origin `Origin: https://evil.example` + `Sec-Fetch-Site: cross-site` отклоняется с `403`, а same-origin и запросы без `Origin`/`Sec-Fetch-Site` (curl/клиентские тесты) проходят штатно.

### 3.2. Поэтапный Content-Security-Policy (CSP)

- **Шаг 1 (сразу в enforcing):** добавить в `HTTPSecurityHeadersMiddleware` безопасный минимум, который не ломает Alpine/HTMX/виджеты:
  - `frame-ancestors 'self'; object-src 'none'; base-uri 'self'; form-action 'self'`
- **Шаг 2 (report-only):** собрать динамический `Content-Security-Policy-Report-Only` из настроек сайта (`settings`), добавляя только включённые интеграции:
  - `https://mc.yandex.ru` при `YandexMetrikaID != ""`
  - `https://challenges.cloudflare.com` при `EnableTurnstile`
  - `https://telegram.org` при `EnableTMA`
  - домен из `MapIframe` (после allowlist-проверки)
- **Примечание:** не включать строгий CSP с nonce для всех inline-скриптов сразу — Alpine.js использует `'unsafe-eval'`, а набор внешних виджетов зависит от сайта.

### 3.3. Allowlist для `map_iframe`

- **Проблема:** `content.MapIframe` рендерится напрямую в `<iframe src={...}>` (`ui/sections/map.templ`).
- **Решение:** валидировать URL при сохранении и перед рендером (`https://` и allowlist доменов: `yandex.ru`, `yandex.com`, `2gis.ru`, `google.com`, `www.google.com`, `openstreetmap.org`, `www.openstreetmap.org`). Для остальных значений очищать `src` и не рендерить iframe.

### 3.4. Защита от спуфинга `X-Forwarded-For` (`RealIP`)

- **Проблема:** `middleware.RealIP` в `internal/server/server.go` доверяет заголовкам `X-Forwarded-For` / `X-Real-IP` безусловно. Если бинарник доступен напрямую без Caddy/Nginx, клиент может подменять IP и обходить `loginLimiter`/`formLimiter`.
- **Решение:** заменить безусловный `middleware.RealIP` на обёртку `TrustedProxyRealIP`: применять `X-Forwarded-For`/`X-Real-IP` только если исходный `RemoteAddr` принадлежит loopback (`127.0.0.1`, `::1`), приватной сети прокси/контейнеров (`10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`) или явному списку CIDR из `TRUSTED_PROXIES`.

### 3.5. Security headers для SSG-экспорта (`internal/exporter/`)

- Если сайт выгружается в статику на Cloudflare Pages / Netlify, генерировать рядом файл `_headers` с тем же базовым набором заголовков (`X-Content-Type-Options`, `X-Frame-Options`, `Referrer-Policy`, `Permissions-Policy`, базовый CSP).

## 4. Чек-лист приёмки и верификации

- [x] Цены в `HandleCheckout` и `HandleCreatePayment` не принимаются с клиента при наличии/ожидании каталога.
- [x] `calendar.ics?lead_id=...` без HMAC не читает БД; `/track/{code}` и `/invoice/{code}` ограничены `lookupLimiter` и маскируют ПДн.
- [x] Чат использует CSPRNG `HttpOnly` cookie, а не `Math.random()` + открытый `?session_id=`.
- [x] `sendWebhook` блокирует private/loopback/metadata IP и не-HTTP(S) схемы.
- [x] Смена пароля админа завершает все остальные сессии в `sessions`.
- [x] `http.CrossOriginProtection` включён на публичных POST-формах (кроме `/api/payment/webhook`).
- [x] Базовый enforcing CSP (`frame-ancestors`, `object-src`, `base-uri`, `form-action`) активен; `map_iframe` ограничен allowlist.
- [x] `TrustedProxyRealIP` не даёт спуфить IP при прямом подключении.
- [x] Обновлены `internal/AGENTS.md`, `ui/AGENTS.md`, `deploy/AGENTS.md` (DOX pass).
- [ ] Проходят `mise run check` и при изменении UI/форм — `mise run test:e2e:browser`.

## 5. Осознанные исключения (YAGNI / не делать сейчас)

- **Принудительная капча для всех сайтов:** не включать по умолчанию — связка honeypot + rate limit + `CrossOriginProtection` + опциональный Turnstile защищает формы без падения конверсии.
- **Полный nonce-based CSP:** не внедрять до перехода Alpine.js на CSP-сборку (иначе высокий риск поломок на лендингах).
- **Жёсткий SSRF-блок для `internal/ai` по умолчанию:** оставляет невозможной работу с локальными Ollama/LM Studio; при необходимости включать отдельным флагом в production.

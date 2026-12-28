# Единый бэклог и дорожная карта SiteCraft

Единственный живой трекер **всех невыполненных задач, техдолга и будущих фич**, собранный из разрозненных `.md`-файлов репозитория.

> **Как вести файл:**
>
> - Отмечайте выполненные пункты `- [ ]` → `- [x]` (или переносите в раздел истории/удаляйте после релиза).
> - Новые идеи добавляйте по шаблону в конце документа, указывая приоритет (`P0`–`P3`) и затронутые пути.
> - Соблюдайте инварианты из [AGENTS.md](AGENTS.md): `CGO=0`, единый бинарник `<= 28 MiB`, Zero-Node.js в продакшене, Dual-Engine SQLite/PostgreSQL (`sqlc`), `bluemonday`, 152-ФЗ, ГОСТ Р 52872-2019 и Ponytail.

---

## 1. Проверка и приёмка (незакрытые верификации)

Источники: [SECURITY_PLAN.md](SECURITY_PLAN.md), [OPTIMIZATION_PLAN_V2.md](OPTIMIZATION_PLAN_V2.md).

- [x] **Полный прогон проверок (`mise run check`)** — убедиться, что проходят все статические, SQL-, токен-, шаблон- и race-гейты.
- [ ] **Синхронность артефактов (`mise run check:clean`)** — подтвердить актуальность сгенерированных `sqlc`, `templ` и Tailwind CSS файлов.
- [ ] **Браузерный E2E и Lighthouse (`mise run test:e2e:browser`, `mise run test:e2e`)** — прогон после изменений UI, форм, `client_admin_shell.templ` и `quill.min.js`.
- [ ] **Ручная проверка редактора статей в браузере** — проверить открытие и повторный HTMX-свап после удаления дубля `quill.min.js` из `ui/pages/client_admin_article_form.templ`.
- [ ] **Нагрузка и покрытие (`mise run bench:http`, `mise run test:cover`)** — зафиксировать свежий baseline после оптимизаций v2.
- [ ] **Живой PostgreSQL + `EXPLAIN QUERY PLAN`** — прогнать `TEST_POSTGRES_DSN=... go test -race ./internal/db/... ./internal/data/... ./internal/auth/...` и проверить использование индексов из `00007_perf_indexes.sql`.
- [x] **Негативные unit-тесты записи в БД** — добавлены тесты с SQLite-триггерами `RAISE(ABORT, ...)` для `internal/server/admin_auth.go` и `internal/server/admin_settings.go` (`TestAdminWriteErrors_NegativeDBTriggers`).

---

## 2. Техдолг и точечный рефакторинг

Источники: [OPTIMIZATION_PLAN_V2.md](OPTIMIZATION_PLAN_V2.md), [internal/AGENTS.md](internal/AGENTS.md), [SECURITY_PLAN.md](SECURITY_PLAN.md).

- [x] **Общий `renderHTMXError`** — вынесены общие хелперы `renderHTMXFeedback`/`renderHTMXError` в `internal/server/public_api.go` и применены в `public_api.go`, `commerce.go` и `ratelimit.go`.
- [x] **Выделить `calculateCartTotals`** — расчёт корзины, доставки и купонов вынесен из `HandleCheckout` в `internal/server/commerce.go`.
- [ ] **Опциональная декомпозиция `internal/cli/fleet.go`** — при дальнейшем росте отделить рендереры Caddy/systemd от lifecycle-команд.
- [x] **Unicode-валидация имени в отзывах** — `HandleSubmitReview` использует `utf8.RuneCountInString`; устаревшее примечание удалено из [internal/AGENTS.md](internal/AGENTS.md).
- [ ] **Строгий nonce-based CSP** — перевести `script-src` из `Content-Security-Policy-Report-Only` в enforcing после перехода на CSP-сборку Alpine.js и выноса inline-скриптов из `ui/layouts/base.templ`.
- [ ] **Опциональный флаг SSRF-блокировки для `internal/ai`** — по умолчанию отключено для совместимости с локальными Ollama / LM Studio; включать отдельным env-флагом в production.
- [ ] **KDF для `SITECRAFT_SECRET_KEY`** — при следующем мажорном обновлении схемы шифрования добавить путь миграции с `sha256.Sum256(seed)` на KDF (`scrypt` / `argon2id` / HKDF) с сохранением обратной совместимости со старыми `enc:v1:`.

---

## 3. Продуктовые фичи и безопасность

Источники: [PROJECT_DOCUMENTATION.md](PROJECT_DOCUMENTATION.md) (§18), [BUSINESS_MODULES.md](BUSINESS_MODULES.md), аудит безопасности.

- [ ] **Расширенные SEO-настройки в `/admin`:**
  - [ ] визуальный счётчик оптимальной длины для Meta Title и Meta Description (зелёный/красный бейдж);
  - [ ] выбор кастомного Open Graph превью (VK, Telegram) и настройка canonical URL.
- [ ] **Встроенный дашборд аналитики и конверсий:**
  - [ ] график динамики заявок по дням/неделям (чистый SVG/HTML без внешних JS-библиотек);
  - [ ] расширенная разбивка конверсий по `utm_source` и `utm_campaign`.
- [ ] **Пакетная оптимизация изображений и AVIF** — фоновая обработка загруженных оригиналов и генерация AVIF в дополнение к WebP (с сохранением `CGO=0`).
- [ ] **Двухфакторная аутентификация (2FA / TOTP) для `/admin`** — миграции БД (SQLite + Postgres), QR-настройка, проверка кода при входе и одноразовые коды восстановления.
- [ ] **Режим Telegram Webhook для live-чата** — опциональный публичный `/api/chat/telegram-webhook` вместо polling (снижение задержки ответа с ~3 с до ~0.1 с).
- [ ] **Тонкая настройка интервала напоминаний о записях** — при необходимости снизить cron-интервал сканера в `main.go` с `*/10 * * * *` до `*/2 * * * *` (или вынести в конфиг).

---

## 4. Масштабирование списков админки (отложено до триггера)

Источники: [ADMIN_LISTS_PLAN.md](ADMIN_LISTS_PLAN.md) (Этап 5), [ADMIN_LISTS_SCALING_IDEAS.md](ADMIN_LISTS_SCALING_IDEAS.md).

**Триггер возврата:** `leads` или `orders` > 300–500 записей либо заметная потеря фокуса/скролла при массовой модерации на медленном VPS.

- [ ] **Ленивая загрузка в `GET /admin`** — грузить только активную вкладку + лёгкие `COUNT(*)` для бейджей сайдбара (вместо одновременной загрузки `leads`, `articles`, `reviews`, `services`).
- [ ] **Серверная пагинация и фильтры (50/стр., `hx-push-url`)** — для бесконечно растущих таблиц (`leads`, `orders`, при необходимости `reviews`), не трогая небольшие справочники (`services`, `coupons`, `careers`, `branches`):
  - [ ] расширить `ListLeadsPaged` и `CountLeads` (`sql/queries/leads.sql`) фильтрами статуса и поиска;
  - [ ] добавить постраничный запрос и фильтр `stage` / `paid` в `sql/queries/orders.sql`;
  - [ ] при необходимости добавить пагинацию и фильтр `is_published` в `sql/queries/reviews.sql`;
  - [ ] пробросить `?page=&status=&q=` в мутации (с откатом на `page - 1` при удалении последней строки на странице).
- [ ] **Регистронезависимый поиск по кириллице и SQL-агрегаты KPI:**
  - [ ] добавить нормализованное поле `search_text` в нижнем регистре (или FTS5 для SQLite) с миграциями для SQLite и PostgreSQL;
  - [ ] вынести расчёт `computeLeadsAnalytics` (`ui/pages/helpers.go`) и счётчиков статусов в `GROUP BY` SQL-запросы.
- [ ] **Точечные HTMX-свопы строк (`outerHTML settle:0` + `hx-swap-oob`)** — опционально после пагинации для `orders`, `coupons`, `leads` и `reviews` (с проверкой фильтра и обновлением KPI/empty-state + E2E-тестами).

---

## 5. Архитектурный и инфраструктурный горизонт (Future Tech Backlog)

Источники: [MIGRATION_ROADMAP.md](MIGRATION_ROADMAP.md) (Фаза 8), [PROJECT_DOCUMENTATION.md](PROJECT_DOCUMENTATION.md) (§18.4), [deploy/AGENTS.md](deploy/AGENTS.md), [AGENTS.md](AGENTS.md).

- [ ] **API Design-First на `TypeSpec` + `vacuum`** — при развитии публичного партнёрского REST API / внешних SDK перейти на контракты TypeSpec с валидацией через `vacuum` и автогенерацией Go DTO / OpenAPI.
- [ ] **`ansible-lint` (DevOps Quality Gate)** — статическая проверка идемпотентности и безопасности Ansible playbooks/ролей (хосты, Caddy/Nginx, fleet, systemd).
- [ ] **`kubeconform` (DevOps Quality Gate)** — потоковая валидация Kubernetes-манифестов и CRD в CI/CD без подключения к живому кластеру.

---

## 6. Заметки о статусе исходных планов (что НЕ дублировано)

- **[IMPROVEMENT_PLAN_V2.md](IMPROVEMENT_PLAN_V2.md):** в сводке (строки 22–23) остались неотмеченными `- [ ]` пункты «Фаза 3» и «Фаза 4», но все их подзадачи (`3.1`–`3.4`, `4.1`–`4.4`) фактически уже выполнены (`[x]`).
- **[OPTIMIZATION_PLAN_V2.md](OPTIMIZATION_PLAN_V2.md):** парные миграции `00007_perf_indexes.sql` уже присутствуют в обеих директориях (`sql/migrations/sqlite/` и `sql/migrations/postgres/`), а DOX-файлы (`internal/AGENTS.md`, `ui/AGENTS.md`) уже обновлялись.
- **Полностью завершённые документы:** [IMPROVEMENT_PLAN.md](IMPROVEMENT_PLAN.md), [OPTIMIZATION_PLAN.md](OPTIMIZATION_PLAN.md), [QUALITY_TOOLS_PLAN.md](QUALITY_TOOLS_PLAN.md), [ROADMAP_WP_AI_INTEGRATION.md](ROADMAP_WP_AI_INTEGRATION.md), этапы 1–4 в [ADMIN_LISTS_PLAN.md](ADMIN_LISTS_PLAN.md), фазы 1–7 в [MIGRATION_ROADMAP.md](MIGRATION_ROADMAP.md).
- **Осознанные исключения (YAGNI — не в бэклоге):** принудительная капча на всех сайтах, тяжёлые вложения в онлайн-чате, полигоны зон доставки на Leaflet, внешний платный GeoIP для FOMO-виджета, PDF-генерация через headless Chromium.

---

## Шаблон для новой фичи

```markdown
- [ ] **[P1/P2/P3] Краткое название фичи**
  - **Цель / проблема:** ...
  - **Затрагивает:** `internal/...`, `ui/...`, `sql/migrations/{sqlite,postgres}/...`
  - **Критерий приёмки:** ...
```

# План улучшений SiteCraft v2

> Продолжение завершённого [IMPROVEMENT_PLAN.md](IMPROVEMENT_PLAN.md) — документ фиксирует следующий виток развития **SiteCraft**: починку скрытых багов в связках модулей, доведение админки и CMS до полноценного продукта для SMB, замыкание платёжных и антиспам-сценариев, усиление AI/MCP, SSG, медиа-пайплайна и консолидацию CLI.
> Для каждой задачи выбраны лучшие варианты реализации с учётом отклонённых альтернатив и архитектурных инвариантов репозитория.
> Для отметки выполнения замените `- [ ]` на `- [x]` у конкретных задач и в сводке по фазам.

## Архитектурные инварианты

Любое решение в этом плане обязано соблюдать базовые контракты проекта:

- **Единый бинарник (`CGO=0`)**: никаких обязательных C-библиотек и CGO-зависимостей в сборке по умолчанию (`modernc.org/sqlite`, Pure-Go `golang.org/x/image`).
- **Zero-Node.js в продакшене**: шаблоны и стили компилируются заранее (`templ generate`, `tailwindcss`), интерактив работает на HTMX + Alpine.js + нативных HTML/CSS-примитивах (`<dialog>`, Popover API, CSS Anchor, `@container`).
- **Dual-Engine ANSI SQL**: все запросы проходят через `sqlc` (`sql/queries/*.sql`) и `db.Querier` с одинаковой работой на SQLite (WAL) и PostgreSQL (`PostgresDBTX` + миграции в `sql/migrations/sqlite/` и `sql/migrations/postgres/`).
- **Изоляция слоёв**: строгий контроль через [`.go-arch-lint.yml`](.go-arch-lint.yml) (например, `internal/data` не импортирует `internal/ai`).
- **Принцип Ponytail**: переиспользовать существующие пакеты, stdlib и установленные зависимости; минимум нового кода без преждевременных абстракций.
- **Комплаенс и доступность**: 152-ФЗ (маскирование ПДн, шифрование секретов, санитизация `bluemonday`, CSRF, rate limiting) и ГОСТ Р 52872-2019 (`body.a11y-mode`, `prefers-reduced-motion`).

## Сводка по фазам

- [x] **Фаза 1 (P0):** Критические фиксы связок, изоляции Fleet и багов админки
- [x] **Фаза 2 (P1):** Полноценная CMS для SMB (редактор `Payload`, многостраничность, недостающие разделы админки)
- [ ] **Фаза 3 (P2):** Коммерция (ЮKassa webhook, склад, доставка), запись, шифрование секретов и реальный WebP
- [ ] **Фаза 4 (P3):** MCP Server v2, полный SSG Exporter, единый Go CLI и мини-аналитика

### Рекомендуемая очерёдность спринтов

1. **Спринт 1 (Стабилизация и Quick Wins):** Фаза **1** (`1.1`–`1.3`) — возврат уведомлений о заявках, изоляция и рабочий откат Fleet, фикс вложенной формы контактов и выравнивание с чек-листом запуска.
2. **Спринт 2 (Редактор контента и SEO):** Фаза **2.1**–**2.2** — типизированный редактор `Payload` секций с Undo и полноценная многостраничность `/{slug}`.
3. **Спринт 3 (Операционная админка SMB):** Фаза **2.3** — заказы, промокоды, удаление/инспекция медиатеки и справочники (мастера, филиалы, вакансии).
4. **Спринт 4 (Коммерция, безопасность и скорость):** Фаза **3** (`3.1`–`3.4`) — ЮKassa webhook + `/payment/success`, склад, Turnstile, защита от double-booking, единый пакет `internal/secrets` и WebP.
5. **Спринт 5 (Дифференциаторы и DX):** Фаза **4** (`4.1`–`4.4`) — MCP v2, полный SSG, консолидация `fleet.sh`/`init-project.sh` в Go CLI и аналитика A/B + журнал доставки уведомлений.

---

## Фаза 1 (P0 — Спринт 1): Критические фиксы связок, изоляции Fleet и багов админки

### 1.1. Уведомления о заявках (Telegram/CRM) и сквозная UTM/A/B-атрибуция

- [x] **Проблема:**
  - `HandleCreateLead` в [internal/server/public_api.go](internal/server/public_api.go) (строка 324) публикует `events.LeadCreatedEvent{Lead: created}` без поля `Settings`. Подписчики `TelegramNotifier.NotifyLead` и `WebhookNotifier.NotifyLead` в [internal/notifications/notifications.go](internal/notifications/notifications.go) (строки 37, 48) видят пустые `TelegramBotToken` и `WebhookURL` и молча ничего не отправляют.
  - `HandleApplyVacancy` в [internal/server/public_api.go](internal/server/public_api.go) (строка 333) вообще не публикует `LeadCreatedEvent`.
  - `CreateLead` в [internal/data/repo_leads.go](internal/data/repo_leads.go) (строка 55) хардкодит `Payload: "{}"`, а `GetLeads` не читает `row.Payload`.
  - `HTTPUTMMiddleware` и `HTTPABTestingMiddleware` кладут UTM-метки и вариант A/B в `context`, но `HandleCreateLead` не переносит их в `lead.Payload`, хотя `sendTelegram` в [internal/notifications/notifications.go](internal/notifications/notifications.go) (строки 112–137) ожидает именно `utm_source`, `utm_campaign`, `quiz_summary` и `ab_variant`.
- [x] **Рассмотренные варианты и выбор лучшего:**
  - *Вариант A (отклонён):* ходить в БД/репозиторий прямо из `TelegramNotifier`/`WebhookNotifier`. Усложняет тестирование нотификаторов и связывает слой доставки с хранилищем.
  - *Вариант B (выбран):* загружать кэшированные `settings` в HTTP-хендлерах через `s.Repo.GetSiteSettings(ctx)` и передавать их в `LeadCreatedEvent` (единый контракт с `HandleCheckout`).
- [x] **Детали реализации:**
  - Экспортировать `GetUTMData(ctx context.Context) UTMData` в [internal/server/middleware.go](internal/server/middleware.go).
  - В [internal/data/repo_leads.go](internal/data/repo_leads.go) сериализовать `lead.Payload` в JSON (с fallback `"{}"`) в `CreateLead` и десериализовать `row.Payload` в `GetLeads`.
  - В `HandleCreateLead` ([internal/server/public_api.go](internal/server/public_api.go)) заполнять `lead.Payload` ключами `utm_source`, `utm_medium`, `utm_campaign`, `utm_content`, `utm_term`, `yclid`, `gclid`, `ab_variant` и (при наличии валидного JSON) `quiz_summary`.
  - Передавать `Settings: settings` в `events.LeadCreatedEvent` в `HandleCreateLead` и добавить публикацию события (с `InvalidateRecentActivity()`) в `HandleApplyVacancy`.
  - Экранировать пользовательские поля через `html.EscapeString` в `sendTelegram` (защита от поломанной HTML-разметки Telegram при символах `<`, `>`, `&`).
- [x] **Критерии приёмки и тесты:**
  - Интеграционные тесты в `internal/server` и `internal/data` подтверждают, что `POST /api/leads` и `POST /api/careers/apply` публикуют `LeadCreatedEvent` с заполненным `Settings`, сохраняют `utm_source` и `ab_variant` в `leads.payload` и корректно возвращают `Payload` из `GetLeads`.

### 1.2. Изоляция тенантов, рабочий автооткат во Fleet CLI и починка `init-project.sh`

- [x] **Проблема:**
  - В [scripts/fleet/cmd_instance.sh](scripts/fleet/cmd_instance.sh) (строка 74) сгенерированный `run.sh` запускает бинарник с `--db="${SITE_PATH}/data/sitecraft.db"`, но без `--dir="${SITE_PATH}/data"`. Из-за этого в [main.go](main.go) (строка 250) все инстансы делят общие `data/uploads` и `.sitecraft_master.key`. Флаг `--admin-pass` (строка 34) парсится, но не применяется.
  - В [scripts/fleet/cmd_snapshot.sh](scripts/fleet/cmd_snapshot.sh) (строки 27, 35) `take_sqlite_snapshot` печатает цветные статусные сообщения в `stdout` вместе с путём снимка. В [scripts/fleet/cmd_update.sh](scripts/fleet/cmd_update.sh) (строка 32) переменная `SNAPSHOT_FILE` получает многострочный текст, и проверка `[ -f "$SNAPSHOT_FILE" ]` при автооткате всегда ложна.
  - `cmd_export` ([scripts/fleet/cmd_snapshot.sh](scripts/fleet/cmd_snapshot.sh), строка 70) всё ещё обращается к `pb_data` вместо `data`, а `cmd_rollback` (строка 103) копирует снимок поверх `sitecraft.db`, не удаляя старые `-wal` и `-shm`.
  - `update_single_instance` ([scripts/fleet/cmd_update.sh](scripts/fleet/cmd_update.sh), строки 68–69) вызывает `systemctl reload`, посылающий `SIGHUP`, тогда как обработчик `SIGHUP` в [main.go](main.go) (строка 278) только сбрасывает in-memory кэш и не запускает новый бинарник.
  - [init-project.sh](init-project.sh) вызывает несуществующую команду `superuser upsert` (строка 161), опирается на `devenv` вместо `mise` (строки 125–127), отправляет пользователя на `/_/` вместо `/admin` (строки 189, 199) и перечисляет только 5 пресетов из 15.
  - В [README.md](README.md) остались устаревшие упоминания `bimg` (строка 3) и узлы `PB` в Mermaid-диаграмме (строки 128–136).
- [x] **Рассмотренные варианты и выбор лучшего:**
  - *Вариант A (отклонён):* сразу переписать всё на Go и оставить сломанные Bash-скрипты до Спринта 5. Оставляет продакшен-риск утечки между тенантами и нерабочего отката.
  - *Вариант B (выбран):* точечный фикс Bash-скриптов и [README.md](README.md) сейчас (в рамках P0), а полная консолидация в Go CLI — планово в Фазе 4.3.
- [x] **Детали реализации:**
  - Добавить `--dir="${SITE_PATH}/data"` в шаблон `run.sh` внутри [scripts/fleet/cmd_instance.sh](scripts/fleet/cmd_instance.sh); применять `--admin-pass` через новую CLI-подкоманду `sitecraft admin set-password` без хранения пароля открытым текстом в `site.env`.
  - В `take_sqlite_snapshot` ([scripts/fleet/cmd_snapshot.sh](scripts/fleet/cmd_snapshot.sh)) перенаправить все информационные `echo -e` в `>&2`, оставив в `stdout` строго путь к созданному файлу снимка.
  - В `cmd_export` заменить `pb_data` на `data`.
  - В `cmd_rollback` и блоке автоотката `cmd_update.sh` удалять `${DB_FILE}-wal` и `${DB_FILE}-shm` перед копированием снимка (и проверять существование снимка после `kill`).
  - В [scripts/fleet/cmd_update.sh](scripts/fleet/cmd_update.sh) для systemd-сервиса выполнять `systemctl restart "sitecraft@${SITE_ID}"` при замене бинарника, оставив `reload` только для сброса кэша/конфигурации.
  - Обновить [init-project.sh](init-project.sh): перевести на `mise` (с fallback на прямой `templ`/`tailwindcss`/`go`), динамически считывать список `presets/*.json`, заменить `superuser upsert` на `admin set-password`, поправить ссылки `/_/` → `/admin`.
  - Заменить в [README.md](README.md) упоминания `bimg` на `golang.org/x/image (Pure-Go, CGO=0)` и обновить Mermaid-диаграмму (`PB` → `sqlc` / `SQLite WAL` / `Cache`).
- [x] **Критерии приёмки и тесты:**
  - `mise run sh:lint` и `mise run mermaid:check` проходят без ошибок.
  - Локальный smoke-тест на временном инстансе подтверждает: отдельные `data/uploads` и `.sitecraft_master.key` для двух сайтов, корректный `SNAPSHOT_FILE` (ровно одна строка — существующий файл), успешный `update → rollback` (без мусора в `-wal`/`-shm`) и рабочий `export`.

### 1.3. Фикс дублирования формы контактов и выравнивание админки с Setup Checklist

- [x] **Проблема:**
  - Форма в [ui/pages/client_admin_contacts.templ](ui/pages/client_admin_contacts.templ) (строка 19) задаёт `hx-target="#contacts-save-status"`, но `HandleAdminSaveContacts` в [internal/server/admin_settings.go](internal/server/admin_settings.go) (строка 126) рендерит всю вкладку `ClientContactsTab` целиком — после сохранения форма дублируется внутрь панели сохранения.
  - `EvaluateSiteHealth` в [internal/checker/checker.go](internal/checker/checker.go) (строки 215–224, 280–287) требует заполнить `EnableCookieConsent`, реквизиты (`legal_address`, `kpp`, `ogrn`, `bank_*`) и эквайринг (`PaymentShopID`/`PaymentSecret`), но в [ui/pages/client_admin_contacts.templ](ui/pages/client_admin_contacts.templ) и [ui/pages/client_admin_settings.templ](ui/pages/client_admin_settings.templ) соответствующих полей нет.
- [x] **Рассмотренные варианты и выбор лучшего:**
  - *Вариант A (отклонён):* вернуть маленький HTML-бейдж в `#contacts-save-status`. Не решает проблему отсутствующих полей и оставляет расхождение со стандартом других вкладок админки.
  - *Вариант B (выбран):* унифицировать форму контактов на `hx-post="/admin/contacts"` + `hx-target="#admin-tab-content"` + `HX-Trigger-After-Settle` (`admin-toast`), по аналогии с настройками, и сразу добавить недостающие поля из чек-листа и модели `SiteSettings`.
- [x] **Детали реализации:**
  - В [ui/pages/client_admin_contacts.templ](ui/pages/client_admin_contacts.templ) поменять `hx-target` на `#admin-tab-content` (с `hx-swap="innerHTML"`), перевести action на `/admin/contacts` и добавить секцию «Реквизиты, банк и 152-ФЗ» (`legal_entity`, `legal_address`, `inn`, `kpp`, `ogrn`, `bank_name`, `bank_bik`, `bank_account`, `bank_corr`, `contact_email`, чекбокс `enable_cookie_consent`).
  - В [internal/server/admin_settings.go](internal/server/admin_settings.go) сохранять все добавленные поля в `HandleAdminSaveContacts` и выставлять `HX-Trigger-After-Settle` с `admin-toast` и `refreshChecklist`.
  - В [ui/pages/client_admin_settings.templ](ui/pages/client_admin_settings.templ) добавить секции «Интернет-эквайринг» (`enable_payment`, `payment_sandbox`, `payment_shop_id`, `payment_secret`), «Антиспам (Cloudflare Turnstile)» (`enable_turnstile`, `turnstile_site_key`, `turnstile_secret_key`) и переключатели бизнес-модулей (`enable_blog`, `enable_cart`, `enable_tracker`, `enable_careers`, `enable_live_chat`, `enable_tma`, `enable_floating_contact`, `enable_recent_activity`, `booking_mode`, `enable_i18n`, `default_lang`).
  - Перегенерировать Templ и Tailwind (`mise run generate`).
- [x] **Критерии приёмки и тесты:**
  - Сохранение контактов не создаёт вложенную форму в DOM; `HandleAdminSaveContacts` и `HandleAdminSaveSettings` сохраняют новые поля и чек-лист готовности достигает 100% исключительно через UI админки.

---

## Фаза 2 (P1 — Спринты 2–3): Полноценная CMS для SMB

### 2.1. Schema-driven редактор `Payload` секций, отвязка cinematic-блоков от хардкода и Undo

- [x] **Проблема:**
  - [internal/server/admin_blocks.go](internal/server/admin_blocks.go) и [ui/pages/admin_blocks/edit_modal.templ](ui/pages/admin_blocks/edit_modal.templ) позволяют менять только `title`, `content` и `variant` для Hero. Вопросы FAQ, пункты преимуществ, шаги квиза, кейсы «До/После» и метрики нельзя править из админки.
  - В [ui/registry/registry.go](ui/registry/registry.go) блоки `cinematic_odometer`, `cinematic_spotlight`, `cinematic_sticky_stack`, `cinematic_sticky_cards` и `cinematic_marquee` целиком захардкожены юридическими текстами и игнорируют `b.Payload`.
  - Нет истории правок блока (ошибка при редактировании необратима).
- [x] **Рассмотренные варианты и выбор лучшего:**
  - *Вариант A (отклонён):* только `<textarea>` с сырым JSON. Слишком высокий порог для владельца малого бизнеса, высокий риск сломать синтаксис.
  - *Вариант B (отклонён):* тяжёлый JS visual page-builder (GrapesJS/Craft.js). Ломает Zero-Node.js, раздувает бандл и конфликтует с Templ/Tailwind-токенами.
  - *Вариант C (выбран):* серверный HTMX-редактор по типу блока (типизированные Templ-формы + лёгкие Alpine-списки для добавления/перестановки пунктов) + вкладка «Экспертный JSON» с серверной валидацией + таблица `page_block_revisions` (хранение последних 10 снимков на блок для Undo в 1 клик).
- [x] **Детали реализации:**
  - В новой ANSI SQL миграции `00004_cms_extensions.sql` (для `sqlite` и `postgres`) добавить таблицу:

    ```sql
    CREATE TABLE IF NOT EXISTS page_block_revisions (
        id TEXT PRIMARY KEY,
        block_id TEXT NOT NULL,
        title TEXT NOT NULL DEFAULT '',
        content TEXT NOT NULL DEFAULT '',
        payload TEXT NOT NULL DEFAULT '{}',
        created_at TEXT NOT NULL DEFAULT (CURRENT_TIMESTAMP)
    );
    CREATE INDEX IF NOT EXISTS idx_block_revisions_block ON page_block_revisions (block_id, created_at DESC);
    ```

  - Добавить SQL-запросы `CreateBlockRevision`, `ListBlockRevisions`, `TrimBlockRevisions` в `sql/queries/pages.sql` и перегенерировать `sqlc`.
  - В [ui/registry/registry.go](ui/registry/registry.go) перевести `cinematic_odometer`, `cinematic_spotlight`, `cinematic_sticky_stack`, `cinematic_sticky_cards` и `cinematic_marquee` на чтение `ParsePayload[T](b.Payload)`, сохранив текущие тексты только как fallback при пустом payload.
  - Добавить типизированные payload-структуры в `internal/models/` (если отсутствуют) и хендлеры `GET /admin/blocks/{id}/editor`, `GET /admin/blocks/{id}/revisions`, `POST /admin/blocks/{id}/revert/{revID}` в [internal/server/admin_blocks.go](internal/server/admin_blocks.go).
  - Создать партиалы форм в `ui/pages/admin_blocks/` для `hero`, `faq`, `features`, `steps`, `quiz`, `before_after` и `cinematic_*` (с выбором картинок из Медиатеки) + JSON-fallback для редких/кастомных блоков.
  - В `HandleAdminUpdateBlock` принимать `payload_json`, валидировать по типу блока, прогонять текстовые HTML-поля через `data.SanitizeArticleHTML`, записывать предыдущее состояние в `page_block_revisions` и обрезать историю до 10 ревизий.
- [x] **Критерии приёмки и тесты:**
  - Тесты `internal/server` и `ui/registry` проверяют сохранение и рендер пользовательских пунктов FAQ/Quiz/Cinematic, отклонение невалидного JSON с HTTP `422`, санитизацию `<script>` в payload и корректный откат через `revert`.
  - Смена метрик `cinematic_odometer` из админки сразу отображается в Live Preview без правки Go-кода.

### 2.2. Многостраничность (Multi-Page Sites и SEO)

- [x] **Проблема:**
  - Таблица `pages`, колонка `page_blocks.page_id` и даже вывод кастомных страниц в `HandleSitemap` ([internal/server/public_pages.go](internal/server/public_pages.go)) уже есть, но публичного роута `/{slug}` нет, а конструктор и кэш работают только с главной страницей.
  - Критическая ловушка: в [sql/queries/pages.sql](sql/queries/pages.sql) (строка 34) запрос `ListPageBlocks` написан как `WHERE (page_id = ? OR page_id = '') AND active = 1` — при передаче `page_id` дочерней страницы он подмешает туда все блоки главной страницы.
- [x] **Рассмотренные варианты и выбор лучшего:**
  - *Вариант A (отклонён):* жёсткие Go-роуты под каждый тип посадочной страницы. Требует перекомпиляции под каждую SEO-страницу услуги или города.
  - *Вариант B (выбран):* динамический fallback-роут `GET /{slug}` с явным списком зарезервированных системных путей + строгая изоляция блоков по `page_id` + селектор страницы в конструкторе.
- [x] **Детали реализации:**
  - Разделить запрос в [sql/queries/pages.sql](sql/queries/pages.sql) на `ListHomePageBlocks` (`(page_id = '' OR page_id = 'home') AND active = 1`) и `ListPageBlocksByPageID` (`page_id = ? AND active = 1`), а также `ListAllPageBlocksByPageID`.
  - Перевести кэш блоков в [internal/cache/cache.go](internal/cache/cache.go) с плоского среза на `map[string][]models.PageBlock` (ключ `""` для главной, `page.ID` для остальных) с точечной инвалидацией по `page_id`.
  - Добавить `HandleCustomPage` (`GET /{slug}`) в [internal/server/public_pages.go](internal/server/public_pages.go) и зарегистрировать его последним в [internal/server/server.go](internal/server/server.go) (проверка `is_published == 1` для гостей, черновики видны только админу с `Cache-Control: private, no-cache, no-store`).
  - Завести общий словарь зарезервированных slug'ов (`admin`, `client`, `api`, `assets`, `media`, `blog`, `shop`, `track`, `careers`, `privacy`, `terms`, `invoice`, `vip`, `fleet`, `health`, `payment`, `sitemap.xml`, `robots.txt`, `favicon.ico`) и проверять его при создании/редактировании страницы в админке.
  - В [ui/pages/admin_blocks/toolbar.templ](ui/pages/admin_blocks/toolbar.templ) добавить переключатель текущей страницы (`Главная` + список созданных страниц) и диалог `<dialog>` создания/редактирования страницы (`slug`, `title`, `seo_title`, `seo_description`, `is_published`).
- [x] **Критерии приёмки и тесты:**
  - Блоки дочерней страницы не смешиваются с блоками главной.
  - Попытка создать страницу с зарезервированным slug (`admin`, `blog`, `api`) возвращает `422`.
  - Опубликованная страница доступна по `/{slug}` и автоматически попадает в `/sitemap.xml` со своими `seo_title`/`seo_description`; черновик отдаёт `404` гостю.

### 2.3. Недостающие админ-разделы (Заказы, Промокоды, Управление Медиатекой, Справочники)

- [x] **Проблема:**
  - В БД уже созданы и используются таблицы `service_orders`, `coupons`, `resources`, `branches`, `vacancies`, `chat_messages`, но в `initAdminModules` ([internal/server/admin_registry.go](internal/server/admin_registry.go)) для них нет вкладок.
  - Вкладка Медиатеки ([internal/server/admin_media.go](internal/server/admin_media.go)) умеет только загружать файлы: нет удаления, размера/разрешения и проверки, используется ли файл на сайте.
- [x] **Рассмотренные варианты и выбор лучшего:**
  - *Вариант A (отклонён):* добавить сразу 6 новых верхнеуровневых пунктов в сайдбар независимо от настроек. Перегружает админку для простых сайтов-визиток.
  - *Вариант B (выбран):* подключать разделы по On-Demand модели `AdminModuleRegistry` (строго при включённых флагах `site_settings`), а компактные справочники (`resources`, `branches`) размещать подвкладками внутри существующих разделов.
- [x] **Детали реализации:**
  - **Модуль `orders`** (активен при `EnableCart || EnableTracker || EnablePayment`): список `service_orders` с фильтром по стадии/оплате, смена стадии с дописыванием `stages_history` и публикацией `events.OrderUpdatedEvent` (живой push в `/track/{code}` через SSE), отметка оплаты, прямая ссылка на `/invoice/{code}`.
  - **Модуль `coupons`** (активен при `EnableCart`): CRUD промокодов (`percent`/`fixed`, `min_order_amount`, `valid_until`, `usage_limit`, `used_count`, toggle активности).
  - **Расширение `media`**: `DELETE /admin/media/{filename}` с защитой от path traversal через `os.OpenRoot` и удалением всех кэшированных миниатюр из `cache/*/filename`; проверка ссылок на файл в `articles`, `page_blocks`, `site_content` (предупреждение перед удалением); вывод размера файла, разрешения и кнопок копирования URL для `thumb`/`md`/`lg`/`raw`; сохранение `alt`-текста в таблице `media_meta` (в миграции `00004_cms_extensions.sql`).
  - **Справочники**:
    - `resources` — подвкладка внутри «Входящих заявок» (при `booking_mode == "slots"`).
    - `branches` — подвкладка внутри «Контактов и реквизитов».
    - `vacancies` — отдельный модуль `careers` (активен при `EnableCareers`).
- [x] **Критерии приёмки и тесты:**
  - При выключенных `EnableCart`/`EnableTracker`/`EnablePayment` роуты `/admin/tab/orders` и `/admin/tab/coupons` возвращают `404` (`RequireModule`).
  - Смена стадии заказа из админки доходит до открытого SSE-потока `/api/track/sse/{code}`.
  - Удаление файла из медиатеки очищает оригинал и все размеры миниатюр и не позволяет удалить путь `../`.

---

## Фаза 3 (P2 — Спринт 4): Коммерция, Запись, Безопасность секретов и Медиа

### 3.1. Замыкание платёжного цикла ЮKassa, учёт остатков и настраиваемая доставка

- [x] **Проблема:**
  - `HandleCreatePayment` в [internal/server/commerce.go](internal/server/commerce.go) помечает заказ оплаченным только при синхронном статусе `succeeded`, но у redirect-платежей ЮKassa всегда возвращает `pending`.
  - `MockPaymentProvider` в [internal/modules/payment.go](internal/modules/payment.go) перенаправляет на `/payment/success`, которого нет в роутере (возвращается `404`).
  - `HandleCheckout` не проверяет и не списывает `services.stock_count` (кроме флага `is_preorder`).
  - Цены допродаж (`upsell_express = 390`, `upsell_warranty = 590`) и тарифы доставки (`city`, `suburb`, `region`) захардкожены в [internal/server/commerce.go](internal/server/commerce.go) (строки 172–174, 216, 259–299).
- [x] **Рассмотренные варианты и выбор лучшего:**
  - *Вариант A (отклонён):* доверять входящему телу webhook только по IP-allowlist ЮKassa. Хрупко за реверс-прокси и при изменении подсетей провайдера.
  - *Вариант B (выбран):* `POST /api/payment/webhook` извлекает `object.id`, выполняет обратный серверный запрос `GET` к API ЮKassa (`https://api.yookassa.ru/v3/payments/{id}`) с Basic Auth (`ShopID:Secret`), сверяет `status == "succeeded"`, сумму и `metadata.order_code`, после чего идемпотентно обновляет `service_orders` и публикует `OrderPaidEvent`.
- [x] **Детали реализации:**
  - Добавить `Metadata` (`order_code`) и метод `GetPaymentStatus(ctx, paymentID)` в `PaymentProvider` ([internal/modules/payment.go](internal/modules/payment.go)).
  - Реализовать `POST /api/payment/webhook` (вывести из-под CSRF, защитить `http.MaxBytesReader` и обязательной обратной сверкой с API ЮKassa) и страницу `GET /payment/success` (показывает статус заказа по `order_code`/`payment_id` и ссылку на `/track/{code}`).
  - В `HandleCheckout` проверять и атомарно списывать остатки в транзакции SQL (`UPDATE services SET stock_count = stock_count - ? WHERE id = ? AND is_preorder = 0 AND stock_count >= ?`, плюс возврат ошибки `409 Conflict` при нехватке).
  - Вынести тарифы доставки (порог бесплатной доставки, стоимость зон) и список upsell-позиций в JSON-поле `commerce_config` в `site_settings` (с текущими значениями как defaults) и добавить простую форму в настройки.
- [x] **Критерии приёмки и тесты:**
  - Юнит- и интеграционные тесты с `httptest.Server` (мок API ЮKassa) проверяют: поддельный webhook с неверным статусом не меняет `is_paid`, повторный валидный webhook идемпотентен, `MockPaymentProvider` ведёт на рабочий `200 OK` `/payment/success`, конкурентный чекаут не уводит `stock_count` в минус.

### 3.2. Серверная валидация Cloudflare Turnstile, защита от double-booking и `HandleBookingAction`

- [x] **Проблема:**
  - Скрипт Turnstile подключается на клиенте при включении `EnableTurnstile`, но серверной проверки токена `cf-turnstile-response` нет ни в одном хендлере.
  - При создании записи со слотами нет проверки, что слот `(resource_id, booking_date, booking_time)` ещё свободен (возможен double-booking при одновременных запросах).
  - `HandleBookingAction` в [internal/server/public_api.go](internal/server/public_api.go) (строка 539) остаётся заглушкой.
- [x] **Рассмотренные варианты и выбор лучшего:**
  - *Вариант A (отклонён):* передавать в ссылке отмены только `?lead_id=...`. Создаёт уязвимость IDOR (любой может отменить чужую запись перебором).
  - *Вариант B (выбран):* общий helper `verifyTurnstile` (3с таймаут к `https://challenges.cloudflare.com/turnstile/v0/siteverify`), атомарная проверка занятости слота в транзакции + HMAC-подписанные ссылки для действий клиента (`cancel`/`confirm`).
- [x] **Детали реализации:**
  - Реализовать `verifyTurnstile(ctx, settings, token, clientIP)` и вызывать его (если `settings.EnableTurnstile && settings.TurnstileSecretKey != ""`) в `HandleCreateLead`, `HandleApplyVacancy`, `HandleSubmitReview` и `HandleCheckout`.
  - В `sql/queries/leads.sql` добавить запрос проверки занятого слота и в транзакции `HandleCreateLead` (при непустых `booking_date` + `booking_time`) отклонять повторную запись с `409 Conflict` и понятным сообщением пользователю.
  - Реализовать `HandleBookingAction` с проверкой HMAC-SHA256 подписи (`lead_id|action|exp`, ключ из `internal/secrets`), обновлением статуса (`отменена`/`подтверждена`), инвалидацией кэша слотов и публикацией события.
- [x] **Критерии приёмки и тесты:**
  - Тест с фейковым Turnstile-сервером подтверждает отказ при невалидном токене и пропуск при валидном.
  - Два запроса на один и тот же слот создают ровно одну запись; второй получает `409`.
  - Неподписанный или просроченный запрос к `/api/booking/action` возвращает `403`.

### 3.3. Шифрование всех секретов в БД без нарушения `.go-arch-lint.yml`

- [x] **Проблема:**
  - `ai_api_key_encrypted` шифруется AES-256-GCM, тогда как `telegram_bot_token`, `payment_secret` и `turnstile_secret_key` хранятся в открытом виде в БД и выводятся в `<input type="text">` в админке.
  - По правилам [`.go-arch-lint.yml`](.go-arch-lint.yml) пакет `internal/data` не имеет права импортировать `internal/ai`.
- [x] **Рассмотренные варианты и выбор лучшего:**
  - *Вариант A (отклонён):* разрешить `internal/data` импортировать `internal/ai`. Ломает чистую иерархию зависимостей (слой данных начинает зависеть от AI-провайдеров).
  - *Вариант B (выбран):* вынести логику ключа и AES-256-GCM из [internal/ai/crypto.go](internal/ai/crypto.go) в новый чистый stdlib-пакет `internal/secrets` (добавить в `commonComponents` в [`.go-arch-lint.yml`](.go-arch-lint.yml)), оставив в `internal/ai/crypto.go` тонкие обёртки для обратной совместимости.
- [x] **Детали реализации:**
  - Создать `internal/secrets/secrets.go` (`Encrypt`, `Decrypt`, `SetKeyDir`, `DeriveSubkey` для HMAC).
  - В `internal/data/repo_settings.go` прозрачно шифровать при записи и расшифровывать при чтении `TelegramBotToken`, `PaymentSecret`, `TurnstileSecretKey` (и при необходимости `AIAPIKeyEncrypted`) с сохранением совместимости для старых незашифрованных строк (без префикса `enc:v1:`).
  - В шаблонах админки поменять поля секретов на `type="password"` с подсказкой «Ключ сохранён — оставьте пустым, чтобы не менять»; в `HandleAdminSaveSettings` не перезаписывать существующий секрет пустым значением.
- [x] **Критерии приёмки и тесты:**
  - `mise run arch:lint` проходит без нарушений.
  - В сыром дампе SQLite значения `telegram_bot_token`, `payment_secret`, `turnstile_secret_key` имеют префикс `enc:v1:`; пустой ввод при сохранении настроек не затирает ранее сохранённый токен.

### 3.4. Реальный WebP в Pure-Go медиа-пайплайне (`CGO=0`)

- [x] **Проблема:**
  - В `ServeMediaHandler` ([internal/media/media.go](internal/media/media.go), строка 373) уже реализована отдача WebP по заголовку `Accept: image/webp`, но `GetOrGenerateThumbnail` кодирует только JPEG, PNG и GIF — ветка WebP фактически мертва.
- [x] **Рассмотренные варианты и выбор лучшего:**
  - *Вариант A (отклонён):* вернуть `bimg`/`libvips`. Требует CGO и ломает автономный бинарник `CGO=0`.
  - *Вариант B (отклонён):* pure-Go lossless WebP-энкодер. Для фотографий файлы получаются в 3–5 раз больше JPEG, что ухудшает LCP/PageSpeed.
  - *Вариант C (выбран):* опциональный вызов системного `cwebp` (`exec.LookPath("cwebp")`) рядом с кэшированной JPEG/PNG-миниатюрой при первом запросе с `Accept: image/webp`, с прозрачным fallback на JPEG/PNG, если утилита не установлена, + Templ-компонент `@components.ResponsiveImage` с `srcset` (`sm`/`md`/`lg`).
- [x] **Детали реализации:**
  - При генерации миниатюры в [internal/media/media.go](internal/media/media.go) (и при наличии `cwebp` в `PATH`) создавать парный `.webp` файл через `exec.CommandContext` (с таймаутом 10с и проверкой размера результата — сохранять только если WebP меньше оригинала).
  - Добавить `apk add --no-cache libwebp-tools` в runtime-стадию [Containerfile](Containerfile) (опциональный минимальный пакет ~200 КБ; Go-бинарник остаётся `CGO=0`).
  - Добавить `@components.ResponsiveImage(src, alt, sizes, lazy)` в `ui/components/` и перевести на него карточки блога, галереи и `before_after`.
- [x] **Критерии приёмки и тесты:**
  - При отсутствии `cwebp` сервис без ошибок отдаёт JPEG/PNG; при наличии — создаёт `.webp`, отдаёт `Content-Type: image/webp` и `Vary: Accept`.
  - `go build` работает с `CGO_ENABLED=0` и размер бинарника остаётся в лимите `<= 28 MiB`.

---

## Фаза 4 (P3 — Спринт 5): AI/MCP v2, Полный SSG Exporter, Единый Go CLI и Аналитика

### 4.1. MCP Server v2

- [x] **Проблема:**
  - В [internal/ai/mcp.go](internal/ai/mcp.go) инструменты `sitecraft_list_articles` и `sitecraft_get_article` вызывают `GetArticles` (только опубликованные статьи), поэтому внешний AI-агент не видит созданные им же Draft-First черновики.
  - Агент не может работать со структурой блоков, страницами, редиректами, медиатекой и чек-листом запуска.
- [x] **Рассмотренные варианты и выбор лучшего:**
  - *Вариант A (отклонён):* отдельный REST-демон для агентов. Лишний процесс и дублирование авторизации.
  - *Вариант B (выбран):* расширение существующего [internal/ai/mcp.go](internal/ai/mcp.go) под защитой `RequireAgentAuth` с жёстким соблюдением Draft-First и 152-ФЗ.
- [x] **Детали реализации:**
  - Перевести `sitecraft_list_articles` и `sitecraft_get_article` на `GetAllArticles` (с опциональным параметром `include_drafts: true` и `status`).
  - Добавить MCP-инструменты: `sitecraft_list_blocks`, `sitecraft_update_block` (автоматически пишет снимок в `page_block_revisions`), `sitecraft_list_pages`, `sitecraft_create_page` (строго `is_published: false`), `sitecraft_list_redirects`, `sitecraft_create_redirect`, `sitecraft_list_media`, `sitecraft_get_checklist`.
  - Реализовать `resources/list` и `resources/read` для URI `sitecraft://settings` (с маскированием секретов и ПДн), `sitecraft://checklist` и `sitecraft://blocks`.
- [x] **Критерии приёмки и тесты:**
  - Агент создаёт черновик статьи через `sitecraft_create_article` и сразу находит его через `sitecraft_list_articles`/`sitecraft_get_article`.
  - Все новые инструменты возвращают `401` без Bearer-токена и не отдают расшифрованные секреты.

### 4.2. Полный Static SSG Exporter

- [x] **Проблема:**
  - `ExportStaticSite` в [internal/exporter/export.go](internal/exporter/export.go) выгружает только `/`, `/blog/*` и встроенные `assets` — теряются `/shop`, `/careers`, `/privacy`, `/terms`, кастомные страницы, `sitemap.xml`, `robots.txt` и загруженные картинки `/media/`.
- [x] **Рассмотренные варианты и выбор лучшего:**
  - *Вариант A (отклонён):* краулить собственный HTTP-сервер (`wget`). Медленно, ненадёжно и требует запущенного порта.
  - *Вариант B (выбран):* расширить прямой Templ-рендеринг в [internal/exporter/export.go](internal/exporter/export.go) структурой `ExportOptions{BaseURL, MediaDir}` и переиспользовать общий генератор sitemap/robots.
- [x] **Детали реализации:**
  - Добавить экспорт `/privacy`, `/terms`, `/careers` (при `EnableCareers`), `/shop`, всех опубликованных кастомных страниц `pages`, `/sitemap.xml` (с абсолютным `BaseURL`), `/robots.txt` и `/media/raw/*` (плюс существующий кэш миниатюр) из `MediaDir`.
  - Добавить флаг `--base-url` к команде `export` в [main.go](main.go).
- [x] **Критерии приёмки и тесты:**
  - Тест экспорта во временный каталог проверяет наличие всех HTML-страниц, валидного XML `sitemap.xml`, `robots.txt` и скопированного загруженного изображения из `MediaDir`.

### 4.3. Консолидация `fleet.sh` и `init-project.sh` в единый Go CLI (`cobra`)

- [x] **Проблема:**
  - Сложная оркестрация в Bash (`scripts/fleet/*.sh`, `init-project.sh`) уже привела к тихим багам (парсинг `stdout`, забытые флаги, расхождения путей `pb_data`/`data`, зависимость от системного `sqlite3`).
- [x] **Рассмотренные варианты и выбор лучшего:**
  - *Вариант A (отклонён):* вечно поддерживать две реализации логики (Bash и Go) параллельно.
  - *Вариант B (выбран):* перенести операции в подкоманды существующего `cobra`-бинарника (`internal/cli/`), а [fleet.sh](fleet.sh) и [init-project.sh](init-project.sh) превратить в тонкие совместимые обёртки над `./bin/sitecraft`.
- [x] **Детали реализации:**
  - Реализовать подкоманды:
    - `sitecraft admin set-password --db=...` (bcrypt без попадания пароля в историю/env — чтение из stdin или флага `--password-stdin`).
    - `sitecraft backup --db=... --out=...` (горячий атомарный снимок SQLite через `VACUUM INTO` без внешней утилиты `sqlite3`).
    - `sitecraft init` (интерактивный мастер выбора любого из `presets/*.json`, темы, порта и пароля).
    - `sitecraft fleet create|start|stop|list|status|update|rollback|caddyfile` (валидация `--test-config`, строгие пути `--dir`, чистый откат `-wal`/`-shm`, автогенерация конфига Caddy и systemd-юнита).
- [x] **Критерии приёмки и тесты:**
  - Юнит-тесты в `internal/cli/` на `backup` (`VACUUM INTO`), `admin set-password` и генерацию `Caddyfile`/`site.env`.
  - [fleet.sh](fleet.sh) и [init-project.sh](init-project.sh) остаются рабочими и проходят `mise run sh:lint`.

### 4.4. Встроенная мини-аналитика A/B-тестов и журнал доставки уведомлений

- [x] **Проблема:**
  - После починки записи `ab_variant` и `utm_*` (задача 1.1) владельцу сайта нужен простой способ увидеть эффективность вариантов A/B и узнать, если Telegram-бот или CRM-вебхук начал возвращать ошибки.
- [x] **Рассмотренные варианты и выбор лучшего:**
  - *Вариант A (отклонён):* подключать Prometheus/Grafana или внешний сервис очередей. Нарушает концепцию RAM ~20 МБ и одного бинарника.
  - *Вариант B (выбран):* лёгкая таблица `notification_logs` (кольцевая ротация до последних 100 записей) и простая SQL-агрегация по `leads.payload` прямо в админке.
- [x] **Детали реализации:**
  - Добавить таблицу `notification_logs` (`id`, `lead_id`, `channel`, `status`, `error_message`, `created_at`) в миграцию и писать в неё результат отправки из `TelegramNotifier` и `WebhookNotifier`.
  - Добавить в [internal/server/admin_leads.go](internal/server/admin_leads.go) сводку конверсий A vs B / топ `utm_source` (если включён сбор лидов) и компактную панель последних ошибок доставки в Настройках с кнопкой «Повторить отправку».
- [x] **Критерии приёмки и тесты:**
  - При симуляции `500` от webhook-эндпоинта запись попадает в `notification_logs`, а ротация не даёт таблице расти сверх 100 строк.

---

## Контрольная проверка

После завершения каждой фазы запускать профильные проверки и финальный прогон:

```bash
export PATH="$HOME/.local/share/mise/shims:$PATH"
mise run check
mise run fuzz
mise run test:cover
mise run test:e2e
mise run check:clean
```

Для документационных и shell-правок дополнительно:

```bash
mise run sh:lint
mise run md:lint
mise run links:check
mise run mermaid:check
```

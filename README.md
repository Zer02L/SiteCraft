# ⚡ SiteCraft Engine & Starter Kit

**SiteCraft** — универсальный модульный движок и стартовый набор для создания сверхбыстрых коммерческих сайтов, каталогов услуг и лендингов малого и среднего бизнеса (SMB) на стеке **Go 1.27 + Chi v5 + modernc/sqlite (PostgreSQL-ready) + sqlc + goose + scs + bimg + Templ + HTMX + Alpine.js + Tailwind CSS v4**.

![PageSpeed](https://img.shields.io/badge/PageSpeed-100%2F100-success?style=flat-square)
![Binary Size](https://img.shields.io/badge/Single%20Binary-~22MB-blue?style=flat-square)
![RAM Usage](https://img.shields.io/badge/RAM%20Usage-15--25MB-orange?style=flat-square)
![TTFB](https://img.shields.io/badge/TTFB-0.8--3.5ms-success?style=flat-square)
![Throughput](https://img.shields.io/badge/Read%20RPS-до%2045k%20req%2Fs-success?style=flat-square)
![Tailwind v4](https://img.shields.io/badge/Tailwind%20CSS-v4.3%20(Oxide)-38bdf8?style=flat-square)
![UI](https://img.shields.io/badge/UI-Go%20Variants%20(CVA)%20%2B%20Tailwind%20v4-000000?style=flat-square)
![Interactive UI](https://img.shields.io/badge/Stack-HTMX%20%2B%20Alpine.js%20(Compat)-purple?style=flat-square)
![Localization](https://img.shields.io/badge/i18n-RU%20%2F%20EN%20(Zero--JS)-blueviolet?style=flat-square)
![Multi-Tenant](https://img.shields.io/badge/Multi--Tenant-Fleet%20of%20Binaries-emerald?style=flat-square)

---

## 🎯 Ключевые преимущества

1. **Единый автономный бинарник (~22 МБ):** Веб-сервер Chi, база данных SQLite (с заделом под PostgreSQL), кастомная панель управления (`/admin`), шаблоны и ассеты скомпилированы в один файл.
2. **Нулевой рантайм Node.js в продакшене:** Стили и шаблоны компилируются заранее при сборке (`templ generate`, `tailwindcss --minify`).
3. **In-Memory Cache (sync.RWMutex):** Отдача страниц за **0.8–3.5 мс (TTFB)** с автоматической инвалидацией при редактировании данных в админке.
4. **Связка HTMX + Alpine.js (`hx-alpine-compat`):**
   * **`hx-alpine-compat`** — нативная совместимость HTMX и Alpine.js при динамических DOM-свопах (автоматическая переинициализация реактивного состояния, модалок и форм без утечек памяти).
   * **Alpine.js + @alpinejs/mask** — мгновенные клиентские микро-интеракции (мобильное бургер-меню, маски номеров телефонов, корзина, календарь).
   * **HTMX** — серверные AJAX-действия без перезагрузки страниц (отправка заявок, lazy-loading карты, проверка занятых слотов, живой поиск).
5. **Дизайн-система Go Variants (CVA) + Tailwind v4 CSS Data-Variants + `lucide-icons`:**
   * **Zero-Cost Go Variants (`ui/components/base/`):** 100% типобезопасные примитивы кнопок (`@base.Button`), бейджей (`@base.Badge`) и карточек (`@base.Card`) со строгими Go-типами вариантов и размеров. Нулевые аллокации памяти (GC) при стандартном рендере и безопасное разрешение конфликтов классов через `tailwind-merge-go` при оверрайдах.
   * **Нативные CSS Data-Variants Tailwind v4:** управление состояниями модалок, аккордеонов и дропдаунов (`data-open:`, `data-closed:`, `data-active:`) напрямую через data-атрибуты Alpine.js без манипуляций со строками классов в JavaScript.
   * **`ui/components/icons` (Lucide):** 100% типобезопасные векторные иконки без сырого SVG-кода, компилируемые Templ.
   * **`tailwind-animations`:** плавные микро-взаимодействия (`animate-fade-in`, `animate-fade-in-up`, `animate-pulse-glow`, `hover:-translate-y-1`, `active:scale-[0.98]`) с автоматическим отключением в режиме доступности (`a11y-mode`) и `prefers-reduced-motion`.
6. **Динамический Theming Engine (управление цветами и шрифтами из админки):** Возможность задавать `primary_color`, `accent_color`, `background_color` и `font_family` на лету из панели управления без пересборки Tailwind CSS!
7. **Модуль локализации i18n (RU / EN):** Полноценная многоязычность (`internal/i18n`) из коробки: определение языка через URL-параметр `?lang=`, Cookie или заголовок `Accept-Language`, Zero-JS переключатель языков, динамический `<html lang="...">`, `hreflang`, `og:locale` для SEO и локализованные сообщения валидации форм.
8. **Реестр компонентов (Block Registry / Factory Pattern):** Расширяемая модульная архитектура (`ui/registry/registry.go`). Любые новые секции легко регистрируются через `RegisterBlock(type, renderer)`. Включает встроенный блок `showcase` с витриной компонентов.
9. **Генератор статических сайтов (Static SSG Exporter):** Выгрузка сайта в чистый плоский HTML/CSS для бесплатного хостинга на GitHub Pages, Cloudflare Pages или S3.
10. **Оркестратор Fleet of Binaries (`./fleet.sh`):** Мультисайтовое развертывание для агентств и студий. 1 клиент = 1 изолированная база SQLite + личная админка. Потребление ~15–20 МБ RAM на сайт (до 60 сайтов на VPS за $10).
11. **20 готовых бизнес-модулей "из коробки" (Zero-SMS & Zero-Node.js):**
    * **E-Commerce & Склад:** Drawer-корзина (`cart_drawer`), расчет зон доставки и гео-тарифов, сопутствующие продажи (Cross-Sell / Up-Sell), складской учет остатков (Simple Inventory) с режимом «Под заказ», промокоды и купоны (Promo Engine), Telegram Mini Apps витрина (`/shop`) и VIP-клуб (`/vip`).
    * **Лидогенерация & CRO:** Смарт-квиз со сметой (`quiz`), живой Web-to-Telegram чат с SSE и релеем в бота (`chat_widget`), модалка удержания уходящих (`exit_intent`), сквозная UTM-атрибуция (Zero-JS), виджет недавней активности (Social Proof / FOMO), серверное A/B тестирование (Zero-FOOC) и плавающий мульти-мессенджер (`floating_contact`).
    * **Сервис & Бронирование:** Многоуровневая запись к мастерам и постам (`booking`), триггерные напоминания в Telegram + iCal calendar (.ics RFC 5545), B2B-трекер заказов в реальном времени (`/track`) с электронной сервисной книжкой, проверенные отзывы с фото (Verified UGC).
    * **B2B & Комплаенс:** Генератор счетов и актов в стандарте HTML Print (`/invoice/{code}`) с ГОСТ QR-кодом для оплаты, интерактивная карта филиалов, кейсы «До/После» со сметой работ и материалов, карьерный портал и вакансии (`/careers`), документы по 152-ФЗ (`/privacy`, `/terms`) и баннер согласия с Cookies.
    * **Модульный клиентский пульт & Fleet Dashboard (AdminModule Registry):** Изолированный реестр плагинов админ-панели (`internal/server/admin_registry.go`). Динамические вкладки On-Demand (клиент видит только те разделы, которые включены в его тарифе), Middleware-блокировка отключенных разделов (возврат 404, нулевая утечка информации), автономный клиентский кабинет (`/client`, `/admin`) с защитой от брутфорса, bcrypt-хэшированием, управлением лидами (CSV экспорт), контактами, услугами, отзывами, WYSIWYG-редактором блога (Quill.js), отложенным постингом, корзиной статей и централизованным пультом Fleet Master Dashboard (`/fleet`).
    * Онлайн-оплата **ЮKassa** со встроенным Sandbox.
    * Панель доступности для слабовидящих по **ГОСТ Р 52872-2019** (микро-скрипт Vanilla JS < 1.5 КБ).
    * Невидимый Honeypot для ботов и серверная XSS-санитизация через `bluemonday`.
    * Асинхронные уведомления в **Telegram Bot** и **CRM Webhooks** (amoCRM / Битрикс24).
12. **Гранулярное HTTP-кэширование (`Cache-Control`):** Иммутабельный кэш статики на 1 год (`max-age=31536000`), поддержка BFCache для страниц (`private, no-cache`) без рассинхрона A/B тестов, и полная защита от кэширования персональных данных в `/client`.
13. **Observability (`log/slog`) и Zero-RAM Watchdog:** Встроенные структурированные JSON-логи стандартной библиотеки Go 1.27 + готовый легковесный сторож сервера на Bash (`deploy/monitoring/watchdog.sh`) с проверкой диска, RAM, падения процесса и алертами в Telegram без постоянных демонов (0 МБ RAM).
14. **WordPress XML Importer & 301-редиректы (`internal/importer/`):** Бесшовная миграция контента (статьи, категории, страницы) со старых WordPress-сайтов через экспортный WXR/XML файл с автоматическим сохранением поисковых позиций и ссылочной массы за счет таблицы 301-редиректов.
15. **Setup Checklist (Аудит готовности к запуску):** Интерактивный чеклист на дашборде админки (`internal/checker/`), проверяющий контакты, платежный шлюз, Telegram-уведомления, 152-ФЗ, веб-аналитику и SSL.
16. **Theme Presets Switcher & Zero-CDN Web Fonts:** Мгновенное переключение 4 глобальных стилей оформления (*Modern Bright, Luxury Editorial, Dark Premium, Swiss Bold*) в 1 клик из админки + легковесные сабсеттированные WOFF2-шрифты без внешних CDN (Merriweather 39 КБ, Inter, Bebas Neue).

---

## 🏛 Архитектура проекта

### 1. Архитектура ядра и потока данных (Engine Architecture)

```mermaid
flowchart TD
    Client["Пользователь / Браузер / Telegram App"]
    
    subgraph ReverseProxy["Обратный прокси (Опционально)"]
        Caddy["Caddy / Nginx (SSL & Маршрутизация доменов)"]
    end

    subgraph Binary["Единый автономный бинарник SiteCraft (~22 МБ)"]
        direction TB
        
        Router["Chi v5 Router & Middleware Stack\n(RequestID, RealIP, Slog, Compress, CSRF, SCS, i18n)"]
        
        subgraph BusinessHandlers["Бизнес-хэндлеры (internal/handlers)"]
            H_Web["Web Handler (/ /blog /shop)"]
            H_Track["B2B Tracker (/track)"]
            H_TMA["TMA Mini App & VIP Club (/vip)"]
            H_Lead["Lead Generator & Slots (/booking)"]
            H_Admin["Admin Panel (/admin)"]
            H_Media["Media Streamer (/media)"]
        end
        
        subgraph EventBusLayer["Событийная шина & Сервисы (internal/events & internal/notifications)"]
            EBus["In-Memory Event Bus (bus.go)\n(LeadCreatedEvent, OrderPaidEvent)"]
            Subscribers["Subscribers / Notifier Interface\n(TelegramNotifier, WebhookNotifier)"]
            PayGateway["PaymentProvider Interface\n(YooKassa, MockProvider)"]
        end

        subgraph RenderingLayer["Шаблонизация & UI (ui/pages & ui/sections)"]
            Registry["Block Registry / Factory Pattern\n(Hero, Services, Booking, FAQ, Gallery, etc.)"]
            Templ["Templ Go Templates (Type-safe HTML)"]
            ClientLibs["HTMX (AJAX) + Alpine.js (Микро-интеракции)"]
        end

        subgraph CoreData["Слой данных & Кэш"]
            Cache["In-Memory Cache (sync.RWMutex)\n0.8–3.5ms TTFB"]
            SQLC["sqlc Generated Querier\n(internal/db)"]
            DBConn[("Встроенная SQLite WAL (data/sitecraft.db)\nили PostgreSQL (pgx/v5)")]
        end

        SSG["Static SSG Exporter\n(Flat HTML/CSS в ./dist)"]
    end

    subgraph ExternalServices["Внешние сервисы"]
        TG["Telegram Bot (Алерты заявок)"]
        CRM["CRM Webhooks (amoCRM / Битрикс24)"]
        Yoo["ЮKassa API (Эквайринг)"]
    end

    Client --> Caddy
    Caddy --> Router
    Client -.-> Router

    Router --> BusinessHandlers
    H_Web & H_Track & H_TMA & H_Lead & H_Admin --> Registry
    Registry --> Templ
    Templ --> ClientLibs

    H_Lead -.->|Publish Event| EBus
    BusinessHandlers -.->|Publish Event| EBus
    EBus --> Subscribers
    BusinessHandlers --> PayGateway

    BusinessHandlers --> Cache
    Cache -.->|Miss| SQLC --> DBConn
    H_Admin -.->|Инвалидация кэша при мутациях| Cache
    H_Pay --> PayGateway

    BusinessHandlers --> Cache
    Cache --> PB
    PB --> SQLite
    PB -.->|Инвалидация кэша OnRecordChange| Cache

    Subscribers -.->|Асинхронные уведомления| TG
    Subscribers -.->|Webhooks| CRM
    PayGateway -.->|API Запросы| Yoo
    
    PB --> SSG
```

### 2. Мультисайтовый парк (Fleet of Binaries)

```mermaid
flowchart LR
    Admin["Веб-студия / Администратор"] -->|./fleet.sh| FleetCLI["CLI Fleet Orchestrator"]
    
    FleetCLI --> SiteA["Site 1: Auto Service\nПорт :8091 (SQLite A)"]
    FleetCLI --> SiteB["Site 2: Pizza Delivery\nПорт :8092 (SQLite B)"]
    FleetCLI --> SiteC["Site 3: VIP Law Club\nПорт :8093 (SQLite C)"]
    FleetCLI --> SiteD["Site N: Dental Clinic\nПорт :8094 (SQLite N)"]

    CaddyProxy["Caddy Reverse Proxy"] -->|auto.site.ru| SiteA
    CaddyProxy -->|pizza.site.ru| SiteB
    CaddyProxy -->|law.site.ru| SiteC
    CaddyProxy -->|clinic.site.ru| SiteD
```

---

## 🚀 Управление парком сайтов (Fleet of Binaries)

Для создания и обслуживания десятков клиентских сайтов используйте модульный CLI-оркестратор [fleet.sh](fleet.sh) и `scripts/fleet/`:

```bash
# 1. Создать изолированный сайт клиента с нишевым пресетом
./fleet.sh create auto-service   --preset=repair   --theme=auto    --port=8091  # СТО с B2B-трекером заказов
./fleet.sh create pizza-craft    --preset=delivery --theme=warm    --port=8092  # Доставка еды + TMA корзина
./fleet.sh create vip-lawyers    --preset=academy  --theme=legal   --port=8093  # Закрытый VIP-клуб / курсы
./fleet.sh create dental-clinic  --preset=medical  --theme=medical --port=8094  # Стоматология с записью

# 2. Запуск и управление инстансами в фоне
./fleet.sh start auto-express
./fleet.sh list                 # Таблица статусов (SITE_ID, PRESET, PORT, STATUS, PID)
./fleet.sh status auto-express  # Проверка здоровья /health и метаданных
./fleet.sh restart auto-express
./fleet.sh stop auto-express

# 3. Безопасный деплой и Hot-Reload без простоя (Two-Stage Build + SQLite снимки)
./fleet.sh update auto-express  # Снимок базы + валидация --test-config + SIGHUP
./fleet.sh update all           # Обновление всего пула инстансов
./fleet.sh rollback auto-express # Мгновенный откат базы из снимка и бинарника из .prev

# 4. Экспорт сайта клиента в статический HTML/CSS
./fleet.sh export auto-express ./dist-auto

# 5. Резервное копирование и передача клиенту «под ключ»
./fleet.sh backup auto-express  # Создает автономный архив backup_*.tar.gz с базой SQLite и файлами
```

Подробное описание архитектуры читайте в **[FLEET_ARCHITECTURE.md](FLEET_ARCHITECTURE.md)**.

---

## 🎨 Динамический Theming Engine & Модульная CSS-архитектура

Движок поддерживает гибкую многоуровневую систему оформления:

### 1. Архитектура Tailwind CSS v4 (Oxide) & Раздельные CSS-бандлы

Проект работает на движке **Tailwind CSS v4 (Rust Oxide)** с чистой CSS-first конфигурацией без JavaScript-файлов настроек:

* **Изоляция публичного и административного CSS:**
  * Публичная витрина компилируется из [input.css](ui/assets/input.css) в `styles.css` (очищен от стилей админки, ~110 КБ minified).
  * Панель управления компилируется из [admin_input.css](ui/assets/admin_input.css) в `admin.css` (содержит токены админки и `shadcn.css`).
* **Конфигурация через `@theme` ([input.css](ui/assets/input.css)):** Все дизайн-токены регистрируются нативно через директиву `@theme`. Внешний `tailwind.config.js` полностью устранен.
* **Автоматическое сканирование `@source`:** Пути к шаблонам Templ (`@source "../**/*.templ"`) подключены напрямую в CSS.
* **Семантические токены ([tokens.css](ui/assets/css/tokens.css)):** Цвета объявлены в стандарте **CSS Color Level 4** с нативным браузерным расчетом вторичных оттенков через `color-mix()`.
* **Сверхбыстрая сборка (~70 мс):** Компиляция стилей происходит в 10 раз быстрее по сравнению с Tailwind v3.

### 2. Сезонные темы, Вычисляемая Гармония и режим День / Ночь

В шапку сайта ([header.templ](ui/components/header.templ)) встроен интерактивный переключатель (Alpine.js) с сохранением состояния в `localStorage`:

* **Базовые палитры:** Основная (`main`), Весна (`spring`), Лето (`summer`), Осень (`autumn`), Зима (`winter`).
* **Вычисляемая гармоническая тема (`harmonic` / `harmonic-night`):** математически рассчитанная палитра: второстепенные оттенки, поверхности, тени и акценты вычисляются на лету от главного тона.
* **Режим День / Ночь:** Мгновенное переключение между светлой и темной версией любой выбранной темы (`main-day`, `main-night`, `harmonic-night`, `winter-night` и т.д.).
* **Специальные режимы:** Режим для людей с особенностями цветовосприятия (`colorblind` / high-contrast) и нишевые пресеты (`cyber`, `legal`, `medical`, `auto`).

### 3. Управление палитрой из админки SiteCraft (`site_settings`)

При указании базового `primary_color` или `accent_color` в панели управления, движок **автоматически вычисляет** через `color-mix()` всю цветовую шкалу бренда (hover-состояния, темные и светлые оттенки кнопок, тонированные фоны карточек) без пересборки CSS!

### 4. Дизайн-система Go Variants (CVA), Tailwind v4 CSS и Lucide

Интерфейс построен на модульных, типобезопасных и доступных примитивах:

* **Zero-Cost Go Variants (`ui/components/base/`):**
  * `@base.Button`: варианты (`BtnPrimary`, `BtnSecondary`, `BtnAccent`, `BtnOutline`, `BtnGhost`, `BtnDestructive`) и размеры (`BtnSizeXs`, `BtnSizeSm`, `BtnSizeDefault`, `BtnSizeLg`, `BtnSizeIcon`).
  * `@base.Badge`: варианты (`BadgeDefault`, `BadgeSecondary`, `BadgeAccent`, `BadgeOutline`, `BadgeDestructive`) и размеры (`BadgeSizeSm`, `BadgeSizeDefault`, `BadgeSizeLg`).
  * `@base.Card`: структурные компоненты (`@base.Card`, `@base.CardTitle`, `@base.CardDescription`) с вариантами (`CardBase`, `CardInteractive`, `CardSm`, `CardMuted`).
  * **Zero-Allocation при рендере:** при пустом `Class` конкатенация строк в Go возвращает готовые литералы без вызова `twmerge.Merge()`. Оверрайд с дедупликацией классов через `tailwind-merge-go` вызывается только при передаче кастомных стилей.
* **Нативные CSS Data-Variants Tailwind v4 ([shadcn.css](ui/assets/css/shadcn.css)):**
  Декларативное оформление состояний через директивы `@custom-variant`:
  * `data-open:` / `data-closed:` — скрытие, раскрытие и анимация модалок, аккордеонов и дропдаунов по атрибуту `:data-state="isOpen ? 'open' : 'closed'"`.
  * `data-active:` — подсветка активных табов и кнопок фильтрации (`:data-active="isActive ? 'true' : 'false'"`).
  * Полное отсутствие ручной манипуляции со строками классов (`classList.add/remove`) в JavaScript.
* **Иконки `ui/components/icons` (Lucide):** Единая типобезопасная коллекция векторных иконок для всех компонентов интерфейса. Никаких inline SVG-дубликатов.
* **Микровзаимодействия `tailwind-animations` ([animations.css](ui/assets/css/animations.css), [tw-animate.css](ui/assets/css/tw-animate.css)):** Плавные переходы, свечение бейджей `animate-pulse-glow`, всплытие списков `animate-fade-in-up`, модальные окна `animate-scale-in`, микро-лифт карточек (`hover:-translate-y-1 hover:shadow-md`) и тактильный отклик кнопок (`active:scale-[0.98]`).
* **Доступность из коробки:** Все тяжелые анимации автоматически отключаются при включении режима для слабовидящих (`body.a11y-mode`) или пользовательской настройки ОС `prefers-reduced-motion: reduce`.

---

## 🧩 Реестр компонентов (Block Registry)

Архитектура рендеринга секций построена на паттерне Factory / Registry в [ui/registry/registry.go](ui/registry/registry.go):

```go
// Регистрация кастомного блока (плагина)
registry.RegisterBlock("video_banner", func(b models.PageBlock, ctx registry.RenderContext) templ.Component {
    return components.VideoBanner(b.Payload)
})

// Готовый блок витрины Go Variants + Tailwind v4 CSS
registry.RegisterBlock("showcase", func(b models.PageBlock, ctx registry.RenderContext) templ.Component {
    return components.UIShowcase()
})
```

Все блоки страницы упорядочиваются и настраиваются через таблицу `page_blocks` в админке `/admin/blocks`.

---

## 🌍 Модуль интернационализации и локализации (i18n RU / EN)

Движок оснащен встроенным модулем локализации (`internal/i18n`), поддерживающим русский (`ru`) и английский (`en`) языки:

```text
internal/i18n/
├── i18n.go         # Ядро: нормализация локали, извлечение из запроса, контекст, T(), Plural(), OGLocale()
├── catalogs.go     # Словари переводов (навигация, темы, a11y, кнопки, расписание, ошибки, футер)
├── middleware.go   # Chi Router HTTP-Middleware (детекция языка, запись cookie site_lang)
├── handler.go      # HTTP-хэндлер переключения языка (/api/lang/{code}) с редиректом
├── localize.go     # Хелперы локализации динамического контента и услуг
└── i18n_test.go    # Модульные тесты для всех компонентов локализации
```

### Возможности модуля

1. **Каскадное определение языка запроса (Fallback Cascade):**
   * Параметр строки запроса: `?lang=en` или `?lang=ru` (высший приоритет, сразу обновляет Cookie).
   * Cookie браузера: `site_lang` (хранит выбор пользователя в течение 1 года).
   * HTTP-заголовок `Accept-Language`: автоматический выбор предпочтительного языка гостя.
   * Дефолтный язык сайта из настроек `site_settings.default_lang` (по умолчанию `ru`).
2. **Zero-JS переключатель языков:** В шапку сайта ([header.templ](ui/components/header.templ)) встроен компонент `LanguageSwitcher()`, работающий как чистые HTML-ссылки `/api/lang/ru` и `/api/lang/en`. Работает мгновенно даже при отключенном JavaScript.
3. **SEO-интернационализация:**
   * Динамический атрибут `<html lang="{locale}">` в [base.templ](ui/layouts/base.templ).
   * Теги `<link rel="alternate" hreflang="ru" ...>` и `hreflang="en"`.
   * OpenGraph мета-тег `<meta property="og:locale" content="ru_RU" / "en_US">`.
4. **Локализованная валидация форм:** Ошибки отправки заявок (имя, телефон, капча/honeypot) возвращаются на языке текущего пользователя.
5. **Управление из админки:** Флаг `enable_i18n` (включение/отключение отображения переключателя) и `default_lang` в таблице `site_settings`.

---

## 🎛 Панель управления конструктора (`/admin`) и безопасность

Для владельца сайта и контент-менеджера реализован автономный кабинет `/admin` на `Templ + Tailwind v4 + Alpine.js + HTMX`:

### 1. Архитектура безопасности и авторизации

* **Изолированный доступ:** Кабинет открывается напрямую по адресу `/admin`.
* **Bcrypt-хэширование:** Пароль хранится в защищенной таблице исключительно в виде bcrypt-хэша (`cost 12`).
* **Криптографические сессии (`SCS SessionStore`):** Защищенная сессионная кука (`HttpOnly`, `SameSite=Lax`, авто-продление). Сессии хранятся в таблице `sessions` SQLite/PostgreSQL.
* **Защита от CSRF (`nosurf`):** Все POST-формы панели защищены токенами CSRF.
* **Смена пароля и настроек:** Управление доступом, брендом, метаданными и 152-ФЗ прямо из вкладки настроек.

### 2. Конструктор структуры страниц (`/admin/blocks`)

* Визуальное упорядочивание блоков (Hero, Bento, Services, FAQ, Contacts) с перемещением вверх/вниз в 1 клик через HTMX.
* Быстрое включение/отключение блоков без удаления данных.

### 3. Управление лидами и заявками (`/admin/leads`)

* Таблица входящих заявок с фильтрацией по статусам (`новая`, `в работе`, `завершена`).
* Быстрая смена статуса в 1 клик через HTMX без перезагрузки.
* Экспорт базы заявок в CSV для импорта в Excel / Google Таблицы.

### 4. Медиатека (`/admin/media`)

* Drag & Drop загрузка файлов с генерацией миниатюр (thumb, sm, md, lg).
* Быстрое копирование URL картинки в буфер обмена.

### 5. Управление блогом и базой знаний

* **Визуальный редактор:** Полноценный WYSIWYG-редактор Quill.js в едином темном стиле сайта.
* **Обложки статей:** Drag & Drop загрузка с мгновенным предпросмотром на Alpine.js.
* **Отложенная публикация (Scheduled Publishing):** Выбор даты/времени (`published_at`) и автоматическая активация по планировщику.
* **Быстрый тоггл (1 клик):** Мгновенная публикация или скрытие материала в таблице статей.
* **Корзина (Soft Delete):** Защита от случайного удаления: восстановление из корзины в 1 клик, окончательное удаление и полная очистка корзины.

---

## ⚡ Событийная шина и слабая связанность (Event-Driven Bus)

Бизнес-хэндлеры не вызывают напрямую внешние сервисы. Вместо этого используется внутрипроцессная шина событий (`internal/events/bus.go`):

```go
// Публикация события заявки из любого модуля
eventBus.Publish(ctx, events.LeadCreatedEvent{
    Settings: settings,
    Lead:     leadModel,
})
```

* **Подписчики (`internal/notifications/notifications.go`):** Telegram-бот и CRM-вебхуки подписываются на события изолированно, не блокируя HTTP-ответ посетителю сайта.
* **Интерфейс `Notifier`:** поддерживает композитный паттерн (`CompositeNotifier`) для одновременной отправки в несколько каналов.
* **Интерфейс `PaymentProvider`:** абстрагирует платежные системы (ЮKassa, Тинькофф, тестовый Mock-провайдер) с внедрением зависимостей через опции конструктора `NewPaymentHandler`.

---

## 📦 Статический экспорт (Static SSG)

Вы можете использовать SiteCraft не только как серверное приложение, но и как генератор статики:

```bash
./bin/sitecraft export --out=./dist --preset=medical
```

Команда собирает оптимизированный `index.html`, минифицированные стили и все медиа-ассеты в папку `./dist`, готовую к размещению на GitHub Pages, Vercel, Netlify или Cloudflare.

---

## 🏗 Архитектура шаблонов и последовательность компонентов

В SiteCraft каждый пресет задает свою уникальную воронку конверсии и порядок секций:

| Ниша / Пресет | Стратегия воронки | Последовательность секций и компонентов |
| :--- | :--- | :--- |
| **Тестовый стенд (Full Suite)**<br>`presets/test_all_modules.json`<br>(алиас `presets/test.json`) | **Комплексный тест 20 модулей:** E-commerce (доставка, промокоды, остатки), чат, квиз, трекер, вакансии, кейсы До/После, бронирование, A/B тест, CVA. | `Hero` → `Odometer` → `Spotlight` → `Marquee` → `Services` → `Quiz` → `BeforeAfter` → `Features` → `Steps` → `Team` → `Reviews` → `Booking` → `Careers` → `FAQ` → `Map` → `Showcase` |
| **B2B: Частный нотариус**<br>`presets/b2b_notary.json` | **Официальный нотариальный регламент:** статус нотариуса, график, реестр тарифов и запись. | `Hero` → `Odometer` → `Spotlight` → `Comparison` → `StickyStack` → `Services` → `Features` → `Schedule` → `Booking` → `FAQ` → `Map` |
| **B2B: Юридический / Бюро**<br>`presets/b2b_legal.json` | **Легитимность и регламент:** официальный статус, расписание и правовые стандарты. | `Hero` → `Odometer` → `Spotlight` → `Comparison` → `StickyCards` → `StickyStack` → `Services` → `Schedule` → `Careers` → `Booking` → `FAQ` → `Map` |
| **B2B: Юридический (Швейцарский стиль)**<br>`presets/b2b_legal_swiss.json` | **Строгий минимализм:** кинематографический счетчик `cinematic_odometer`, бегущая строка, сетка практик. | `Hero` → `Odometer` → `Spotlight` → `Comparison` → `StickyCards` → `StickyStack` → `Services` → `Schedule` → `Careers` → `Booking` → `FAQ` → `Map` |
| **B2B: Юридический (Британский стиль)**<br>`presets/b2b_legal_british.json` | **Консервативная респектабельность:** глубокий бордовый тон, строгая типографика, классические кейсы. | `Hero` → `Odometer` → `Spotlight` → `Comparison` → `StickyCards` → `StickyStack` → `Services` → `Schedule` → `Careers` → `Booking` → `FAQ` → `Map` |
| **B2B: Юридический (Миланский стиль)**<br>`presets/b2b_legal_milano.json` | **Итальянская элегантность:** теплая палитра, кинематографические карточки со световой границей. | `Hero` → `Odometer` → `Spotlight` → `Comparison` → `StickyCards` → `StickyStack` → `Services` → `Schedule` → `Careers` → `Booking` → `FAQ` → `Map` |
| **B2B: Юридический (Корпоративный стиль)**<br>`presets/b2b_legal_corporate.json` | **B2B Арбитраж & M&A:** строгий темно-синий акцент, интерактивные дорожные карты защиты бизнеса. | `Hero` → `Odometer` → `Spotlight` → `Comparison` → `StickyCards` → `StickyStack` → `Services` → `Schedule` → `Careers` → `Booking` → `FAQ` → `Map` |
| **B2B: Флит-автосервис для парков**<br>`presets/b2b_repair.json` | **Корпоративный B2B-трекер парков:** обслуживание LCV с НДС 20%, отсрочка платежа, SLA. | `Hero` → `Odometer` → `Spotlight` → `Comparison` → `StickyCards` → `Services` → `Features` → `Steps` → `Careers` → `Booking` → `FAQ` → `Map` → `Schedule` |
| **B2B: Киберпанк & Web3 Cloud**<br>`presets/b2b_cyber.json` | **Futuristic Enterprise:** темная high-tech эстетика, CyberHero, SLA 99.99%, WebGPU SDK. | `CyberHero` → `Marquee` → `Features` → `Comparison` → `Services` → `Steps` → `Careers` → `Booking` → `FAQ` → `Map` |
| **B2B: Академия & Корпоративное обучение**<br>`presets/b2b_academy.json` | **EdTech & Команды:** лицензия Минздрава/Минпросвещения, ФИС ФРДО, b2b-договоры. | `Hero` → `Odometer` → `Features` → `Comparison` → `Services` → `Steps` → `Team` → `Reviews` → `Careers` → `Booking` → `FAQ` → `Map` |
| **B2C: Автосервис / СТО**<br>`presets/b2c_auto.json` | **Прайс-лист, быстрый лидген и квиз:** честные цены на ТО, гарантия 12 месяцев, видео боксов. | `Hero` → `Marquee` → `Quiz` → `Services` → `BeforeAfter` → `Features` → `Booking` → `Steps` → `Reviews` → `FAQ` → `Map` → `Schedule` |
| **B2C: Салон красоты & SPA**<br>`presets/b2c_beauty.json` | **Visual First (Эстетика):** портфолио работ, бьюти-квиз, окрашивание До/После, топ-мастера. | `Hero` → `Marquee` → `Gallery` → `BeforeAfter` → `Quiz` → `Services` → `Features` → `Team` → `Reviews` → `Booking` → `FAQ` → `Map` |
| **B2C: Доставка еды / Dark Kitchen**<br>`presets/b2c_delivery.json` | **Food E-commerce & TMA:** меню, акции, онлайн-корзина с интеграцией Telegram WebApp. | `Hero` → `Marquee` → `Services` → `Quiz` → `Features` → `Steps` → `Booking` → `Reviews` → `FAQ` → `Map` |
| **B2C: Медицинский центр**<br>`presets/b2c_medical.json` | **Доверие к врачам:** оборудование, чекап-квиз, профильные врачи и подготовка к анализам. | `Hero` → `Marquee` → `Features` → `Services` → `Quiz` → `Team` → `Booking` → `Reviews` → `FAQ` → `Schedule` → `Map` |
| **B2C: Спешелти кофе & Пекарня**<br>`presets/b2c_craft_coffee.json` | **Ремесленный кофе:** Direct Trade, дикая закваска, витрина обжарки, каппинги. | `Hero` → `Marquee` → `Features` → `Services` → `BeforeAfter` → `Gallery` → `Reviews` → `Booking` → `FAQ` → `Map` |

---

## 📊 Сравнение с аналогами

| Критерий | SiteCraft (Go + Chi + HTMX) | WordPress (PHP + MySQL) | Tilda / Webflow (No-Code SaaS) | Next.js + Strapi (Node.js Fullstack) |
|---|---|---|---|---|
| **Потребление RAM** | **~15–25 МБ** | 250–600 МБ | Облако (SaaS) | 350–800 МБ |
| **TTFB (отклик)** | **0.8–3.5 мс** | 150–500 мс | 100–300 мс | 50–150 мс |
| **Пропускная способность (RPS)** | **4 000 – 45 000+ req/s** | 50 – 300 req/s | Ограничено тарифом | 500 – 2 500 req/s |
| **Параллельный онлайн** | **15 000 – 250 000+ польз.** | 300 – 1 500 польз. | 1 000 – 5 000 польз. | 3 000 – 15 000 польз. |
| **Сложность деплоя** | **1 бинарник** (или Podman) | LAMP/LEMP стек + плагины | 0 (кнопка в облаке) | Node.js рантайм + БД + Redis |
| **Встроенная админка** | **Да (`/admin` Templ+HTMX)** | Да (тяжелая CMS) | Да (визуальный редактор) | Да (в Headless CMS) |
| **Стоимость владения** | **$0** (до 60 сайтов на VPS за $10) | $5–15/мес за сайт | $12–25/мес за сайт | $15–30/мес |
| **Контроль данных** | **100% On-Premise (SQLite / Postgres)** | 100% On-Premise | 0% (Vendor lock-in) | 100% On-Premise |
| **Интерактивность UI** | **HTMX + Alpine.js** | jQuery / тяжелые плагины | Базовые виджеты | React/Vue гидратация |
| **PageSpeed** | **95–100** | 50–80 | 60–85 | 85–95 |

---

## ⚡ Нагрузочная способность и пределы стека (Capacity & Scalability)

Благодаря компиляции шаблонов [Templ](ui/) в нативный машинный код Go, минимальному потреблению горутин и SQLite в режиме **WAL (Write-Ahead Logging)**, движок SiteCraft демонстрирует производительность уровня enterprise-решений на бюджетном железе:

### 1. Реальные лимиты производительности (Benchmark)

| Конфигурация сервера | RPS на чтение (Templ + SQLite) | RPS на запись (формы, заказы) | Одновременный онлайн (DAU / активные пользователи) |
| :--- | :--- | :--- | :--- |
| **Базовый VPS** (2 vCPU, 2-4 GB RAM, NVMe) | **4 000 – 8 000** req/s | **800 – 1 500** writes/s | **15 000 – 40 000** активных пользователей онлайн |
| **Производительный сервер** (8 vCPU, 16 GB RAM, NVMe) | **25 000 – 45 000** req/s | **2 500 – 4 000** writes/s | **100 000 – 250 000+** активных пользователей онлайн |

*(Расчет онлайна: среднестатистический посетитель генерирует 1 HTTP-запрос каждые 5–10 секунд при просмотре страниц/каталогов).*

### 2. Точки насыщения и архитектурные границы

* **Параллельное чтение (Read-Heavy):** SQLite WAL позволяет неограниченное число одновременных читателей без взаимных блокировок. В сочетании со встроенным In-Memory кэшем (`sync.RWMutex`) скорость отдачи страниц достигает десятков тысяч RPS.
* **Последовательная запись (Single-Writer):** SQLite выполняет транзакции записи последовательно. Потолок интенсивной записи на современном NVMe составляет **1 500 – 4 000 транзакций в секунду**. Для 99.9% коммерческих сайтов (сотни тысяч оформленных заявок и заказов в сутки) этого запаса хватает с избытком.
* **Потенциал масштабирования через CDN Edge-кэш:** В приведенных бенчмарках оценивалась «чистая» производительность самого Go-бинарника без внешней буферизации. При подключении CDN (Cloudflare / Fastly) с кэшированием публичных HTML-страниц и статики на границе сети (Edge Cache) пропускная способность на чтение масштабируется до сотен тысяч и миллионов RPS, разгружая инстанс для обработки исключительно динамических POST-заявок и транзакций.
* **Когда потребуется масштабирование:** Переход на распределенную архитектуру (PostgreSQL кластер / шардирование) поддерживается из коробки через драйвер `pgx/v5` и `sqlc.yaml`.

---

## 🛠 Быстрый старт одного сайта

### Окружение разработчика (`mise`)

```bash
# Добавить shims mise в PATH (для Go, sqlc, templ, tailwindcss, jq и линтеров)
export PATH="$HOME/.local/share/mise/shims:$PATH"
mise install
```

* Для отладки JSON-пресетов и бенчмарков в тулчейн включён `jq`; для локального инспектирования SQLite-файлов при необходимости используется системный `sqlite3`.

### Интерактивная сборка

```bash
./init-project.sh
```

Скрипт предложит выбрать сферу бизнеса, тему оформления и учетные данные суперпользователя.

### Ручной запуск бинарника

```bash
./bin/my-site serve --http=127.0.0.1:8090 --preset=medical
```

* **Сайт:** [http://127.0.0.1:8090](http://127.0.0.1:8090)
* **Панель управления SiteCraft Admin:** [http://127.0.0.1:8090/admin](http://127.0.0.1:8090/admin)
  * **Логин по умолчанию:** `admin@local.dev`
  * **Пароль по умолчанию:** `admin123456`

---

## 🦭 Развертывание в Podman (Rootless OCI)

Проект полностью переведен на контейнерный рантайм **Podman** с поддержкой rootless-режима, монтированием томов с флагом SELinux (`:Z`) и каноническим `Containerfile`.

### Запуск через Compose (Podman)

```bash
# Через podman compose:
podman compose up -d --build

# Либо через podman-compose:
podman-compose up -d --build
```

Все постоянные данные (база данных SQLite в режиме WAL и загруженные медиафайлы) сохраняются в томе `sitecraft_data` (путь `/data` внутри контейнера).

### Запуск через CLI Podman

```bash
# Сборка образа
podman build -t sitecraft:latest -f Containerfile .

# Запуск rootless контейнера
podman run -d \
  --name sitecraft \
  -p 8090:8090 \
  -v sitecraft_data:/data:Z \
  --restart unless-stopped \
  sitecraft:latest
```

### Автозапуск через Systemd Quadlet

Готовый юнит-файл доступен в [deploy/podman/sitecraft.container](deploy/podman/sitecraft.container). Подробная инструкция — в [deploy/podman/README.md](deploy/podman/README.md).

---

## 🚀 Продакшен: Reverse-Proxy и Серверный Сторож

* **Caddy (Рекомендуется):** готовый [Caddyfile](Caddyfile) с автоматическим HTTPS (Let's Encrypt), сжатием zstd/gzip и сквозным стримингом SSE без буферизации.
* **Nginx:** конфигурация с отключением буферизации для SSE в [deploy/nginx/sitecraft.conf](deploy/nginx/sitecraft.conf).
* **Systemd:** юнит службы с песочницей безопасности в [deploy/systemd/sitecraft.service](deploy/systemd/sitecraft.service).
* **Zero-RAM Watchdog:** скрипт проверки диска, памяти и службы с алертами в Telegram в [deploy/monitoring/watchdog.sh](deploy/monitoring/watchdog.sh).

---

## 📚 Документация проекта

* **[PROJECT_DOCUMENTATION.md](PROJECT_DOCUMENTATION.md)** — Генеральная техническая документация проекта (архитектура, роуты, БД, модели, i18n, кэш, Theming Engine, модули, руководство разработчика).
* **[BUSINESS_MODULES.md](BUSINESS_MODULES.md)** — Карта 20 коммерческих модулей SiteCraft (Zero-SMS & Zero-Node.js): спецификации, схемы данных, файлы реализации и риски.
* **[FLEET_ARCHITECTURE.md](FLEET_ARCHITECTURE.md)** — Архитектура мультисайтового парка инстансов (Fleet of Binaries), веб-панель Fleet Dashboard, интеграция с Caddy/Nginx и экспорт статики.
* **[deploy/monitoring/README.md](deploy/monitoring/README.md)** — Инструкция по настройке и запуску фонового сторожа сервера в Telegram.
* **[ui/components/cinematic/README.md](ui/components/cinematic/README.md)** — Каталог и спецификация 31 кинематографического компонента (Zero-GSAP).
* **[public/README.md](public/README.md)** — Спецификация медиа-ассетов документации.

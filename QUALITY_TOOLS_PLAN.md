# План развития инструментов и контроля качества SiteCraft

> Поэтапный трекер усиления инженерной инфраструктуры, статического анализа, CI/CD, производительности и браузерного контроля качества **SiteCraft**.
> Для отметки выполнения замените `- [ ]` на `- [x]` у конкретных задач и в сводке ниже.

## Сводка по фазам

- [x] **Фаза 0:** Гигиена репозитория, закрепление `sqlc` и починка существующих тасков (`file:` DSN, `rumdl`, `lychee`, `PATH`)
- [x] **Фаза 1:** Усиление Go-аналитики, границ слоёв и AST-правил безопасности
- [x] **Фаза 2:** Покрытие неохваченных типов файлов (Shell, JS/CSS/JSON, контейнеры, пресеты, дизайн-токены)
- [x] **Фаза 3:** Усиление CI/CD и реальная интеграция PostgreSQL (Dual-Engine)
- [x] **Фаза 4:** Надёжность, Go Fuzzing, пороги покрытия, бенчмарки и HTTP-нагрузка *(уже выполнена до паузы)*
- [x] **Фаза 5:** Браузерный E2E, визуальный контроль, ГОСТ Р 52872-2019 a11y и PageSpeed 100/100
- [x] **Фаза 6:** DOX Closeout и синхронизация контрактов `AGENTS.md`

### Рекомендуемая очерёдность спринтов

1. **Спринт 1 (быстрая победа):** **Фаза 0 + Фаза 1** — устранение сломанных проверок и усиление Go-линтеров на уже имеющемся стеке без новых зависимостей.
2. **Спринт 2 (полный статический периметр и CI):** **Фаза 2 + Фаза 3** — линтеры для скриптов, JS/CSS/JSON, контейнеров, пресетов, рекурсивный контроль токенов и прогон живого PostgreSQL в CI.
3. **Спринт 3 (динамика, perf и браузер):** **Фаза 4 + Фаза 5 + Фаза 6** — fuzz-тесты, бенчмарки, реальный браузерный/a11y/Lighthouse-контур и актуализация DOX.

---

## Отправная точка (факты из аудита)

### Что уже работает

- В [mise.toml](mise.toml), [lefthook.yml](lefthook.yml) и [.github/workflows/ci.yml](.github/workflows/ci.yml) настроены: `templ`, `tailwindcss` v4, `air`, `heavy`, `golangci-lint` (5 базовых линтеров), `go-arch-lint`, `ast-grep` (1 правило), `betterleaks`, `govulncheck`, `typos`, `agnix`, `mermaid-check`, `modern_web_lint.py`, `lint-tokens.sh`, `go test -race`.

### Выявленные пробелы и базовые замеры

1. **Баг с `file:` DSN в SQLite:** [internal/db/connection.go](internal/db/connection.go) перед `os.MkdirAll` не удаляет URI-префикс `file:`, из-за чего тесты создали 5 мусорных каталогов `internal/{ai,data,exporter,notifications,server}/file:`.
2. **Дрейф `sqlc`:** `sqlc` не закреплён в [mise.toml](mise.toml), а `sqlc diff` уже выявляет расхождение в [internal/db/articles.sql.go](internal/db/articles.sql.go).
3. **Нерабочие таски документации и ссылок:**
   - `mise run md:lint` падает (1948 замечаний в 52 файлах) из-за устаревшей секции `[rules]` в [.rumdl.toml](.rumdl.toml) для `rumdl v0.3` и сканирования `.agents/skills/`.
   - `mise run links:check` ([lychee.toml](lychee.toml)) падает с 77 ошибками из-за абсолютных локальных путей в `.md`-файлах проекта.
4. **Неполный охват токенов дизайна:** [scripts/lint-tokens.sh](scripts/lint-tokens.sh) проверяет только 3 плоских шаблона путей и пропускает 156 захардкоженных утилит цвета (`bg/text/border-(gray|slate|zinc|neutral|stone)-*`) в 13 `.templ`-файлах подпапок.
5. **Резерв усиления Go-линтера:** при тестовом прогоне дополнительных встроенных линтеров `golangci-lint v2` получено ~67 контролируемых срабатываний:
   - `bodyclose`, `sqlclosecheck`, `rowserrcheck`, `durationcheck`, `thelper`: `0`;
   - `gocritic`: `3`, `errorlint`: `4`, `nilerr`: `4`;
   - `noctx`: `18`, `gosec`: `38`.
6. **Базовое покрытие и отсутствие perf/fuzz-тестов:**
   - В кодовой базе `0` бенчмарков (`Benchmark*`) и `0` fuzz-тестов (`Fuzz*`).
   - Базовое покрытие по `go test -cover ./...`: `internal/auth` — `50.9%`, `internal/data` — `42.2%`, `internal/db` — `19.7%`, `internal/ai` — `46.5%`, `internal/events` — `48.1%`, `internal/models` — `32.4%`, `internal/server` — `70.9%`, `ui/pages` — `21.9%`, `ui/sections` — `9.0%`, `ui/layouts` — `8.6%`, `ui/pages/admin_*` — `0.0%`.
7. **Пробел по интеграции и браузеру:** [internal/db/postgres_compat_test.go](internal/db/postgres_compat_test.go) тестирует `RebindPostgres` на моке без живого PostgreSQL; реальный DOM, HTMX/Alpine-сценарии, вёрстка `390/768/1440px`, ГОСТ Р 52872-2019 и PageSpeed 100/100 в браузере автоматически не проверяются.

---

## Фаза 0. Гигиена базы, `sqlc` и починка существующих тасков

> **Цель:** убрать «сломанные окна» и сделать все уже настроенные инструменты воспроизводимо зелёными.

- [x] **0.1. Исправить обработку `file:` DSN в SQLite:** в [internal/db/connection.go](internal/db/connection.go) перед `os.MkdirAll` отрезать префикс `file:` (`strings.TrimPrefix`), пропускать создание директории для `:memory:` и DSN с параметром `mode=memory`.
- [x] **0.2. Зачистить мусорные каталоги и закрепить регрессионным тестом:** удалить каталоги `internal/{ai,data,exporter,notifications,server}/file:` и добавить тест в [internal/db/db_test.go](internal/db/db_test.go), проверяющий, что `db.Open("file:...")` не создаёт папку `file:` в текущей рабочей директории.
- [x] **0.3. Закрепить `sqlc` в тулчейне:** добавить `"github:sqlc-dev/sqlc" = "1.31.1"` (и `"aqua:jqlang/jq" = "latest"` для работы с JSON-пресетами) в [mise.toml](mise.toml).
- [x] **0.4. Подключить проверки `sqlc`:** добавить в [mise.toml](mise.toml) таск `sqlc:check` (`sqlc vet` + `sqlc diff`), включить `sqlc generate` в `tasks.generate`, а проверку дрейфа `internal/db/*.sql.go` — в `tasks."check:clean"`.
- [x] **0.5. Синхронизировать дрейф `sqlc`:** аккуратно сверить запросы в `sql/queries/` с ручными изменениями в [internal/db/articles.sql.go](internal/db/articles.sql.go) (не потеряв фиксы из [IMPROVEMENT_PLAN.md](IMPROVEMENT_PLAN.md)) и перегенерировать `internal/db/*.sql.go` через `sqlc generate`.
- [x] **0.6. Починить Markdown-линтинг:** перевести [.rumdl.toml](.rumdl.toml) на актуальный синтаксис `rumdl v0.3` (`[global]` с `exclude = [".agents/skills/**", "openspec/**", ".worktrees/**"]` и `disable = ["MD013", "MD033", "MD024", "MD041"]`), исправить реальные замечания в проектной документации.
- [x] **0.7. Починить проверку ссылок:** заменить в проектных `.md`-документах абсолютные пути к рабочему каталогу на относительные ссылки от корня репозитория и актуализировать [lychee.toml](lychee.toml).
- [x] **0.8. Улучшить эргономику окружения агента:** зафиксировать добавление shims `mise` (`$HOME/.local/share/mise/shims`) в `PATH` и доступность `sqlite3` / `jq` в документации разработки.

### Верификация Фазы 0

- `mise exec -- sqlc vet && mise exec -- sqlc diff` — пустой вывод, код возврата `0`.
- `mise run md:lint && mise run links:check` — код возврата `0`.
- `mise run test` — в подпапках репозитория не появляются каталоги `file:`.

---

## Фаза 1. Усиление Go-аналитики, архитектуры и правил безопасности

> **Цель:** поднять глубину статического анализа Go без добавления новых внешних бинарников.

- [x] **1.1. Расширить [.golangci.yml](.golangci.yml):** включить встроенные в `golangci-lint v2` линтеры `gosec`, `bodyclose`, `sqlclosecheck`, `rowserrcheck`, `noctx`, `errorlint`, `nilerr`, `durationcheck`, `gocritic`, `thelper`.
- [x] **1.2. Закрыть срабатывания новых линтеров (~67 шт.):**
  - перевести HTTP/SQL-вызовы (`noctx`) на контекстные варианты;
  - исправить проверки обёрнутых ошибок (`errorlint`), возврат `nil` при ненулевой ошибке (`nilerr`) и подсказки `gocritic`;
  - провести аудит предупреждений `gosec` — реальные риски устранить (включая Open Redirect в `internal/i18n/handler.go` и OOB guard в `ui/registry/helpers.go`), осознанные исключения (например, права тестовых артефактов) оформить точечными комментариями или правилами исключений.
- [x] **1.3. Добавить AST-правила в `.ast-grep-rules/`** (рядом с [.ast-grep-rules/no-raw-sql-fmt.yml](.ast-grep-rules/no-raw-sql-fmt.yml)):
  - `no-http-default-client.yml` — запрет `http.Get`, `http.Post`, `http.DefaultClient` (требовать явные таймауты);
  - `no-ctx-background-in-http.yml` — запрет `context.Background()` внутри HTTP-хендлеров `internal/server/` (использовать `r.Context()`);
  - `audit-templ-raw.yml` — контроль `templ.Raw(...)` (выполнена сквозная санитизация `block.Content` в `internal/data/repo_blocks.go` и `internal/typography/sanitize.go`).
- [x] **1.4. Сузить зависимости слоя `ui` в [.go-arch-lint.yml](.go-arch-lint.yml):** заменить `anyProjectDeps: true` у компонента `ui` на явный allowlist (`ui`, `models`, `i18n`, `theme`, `typography`, `auth`, `ai`, `checker`) и вынести вспомогательную санитизацию HTML в `internal/typography`, чтобы `ui` не импортировал слой `data`.

### Верификация Фазы 1

- `mise run lint && mise run arch:lint && mise run ast:lint` — `0` ошибок.
- `mise run test` — все тесты проходят.

---

## Фаза 2. Покрытие неохваченных типов файлов

> **Цель:** охватить статической проверкой скрипты, клиентские JS/CSS, конфиги ниш, контейнеры и все вложенные `.templ`-шаблоны без Node.js в продакшне.

- [x] **2.1. Линтинг и форматирование Bash-скриптов:** добавить в [mise.toml](mise.toml) инструменты `"aqua:koalaman/shellcheck"` и `"aqua:mvdan/sh"` (`shfmt`), завести таск `sh:lint` и исправить замечания в [fleet.sh](fleet.sh), [init-project.sh](init-project.sh), [scripts/dev-port-guard.sh](scripts/dev-port-guard.sh), [scripts/lint-tokens.sh](scripts/lint-tokens.sh), `scripts/fleet/*.sh` и [deploy/monitoring/watchdog.sh](deploy/monitoring/watchdog.sh).
- [x] **2.2. Линтинг кастомных JS, CSS и JSON через `biome`:** добавить `"aqua:biomejs/biome"` в [mise.toml](mise.toml), создать [biome.json](biome.json) для `ui/assets/js/*.js`, `ui/assets/css/*.css` и `presets/*.json` со строгим исключением vendor/сгенерированных файлов (`*.min.js`, `ogl.mjs`, `styles.css`, `admin.css`, `quill.snow.css`) и завести таск `biome:lint`.
- [x] **2.3. Проверка контейнеров и безопасности образов:** добавить `"aqua:hadolint/hadolint"` и `"aqua:aquasecurity/trivy"` в [mise.toml](mise.toml), завести таски `container:lint` (`hadolint Dockerfile Containerfile`) и `container:scan` (`trivy config .` + `trivy fs --scanners vuln,misconfig .`). *(Обновлён `golang.org/x/net` до `v0.62.0` для закрытия CVE-2026-78661).*
- [x] **2.4. Рекурсивный контроль дизайн-токенов в [scripts/lint-tokens.sh](scripts/lint-tokens.sh):** перейти на рекурсивный поиск `find ui/ -name '*.templ'` и перевести захардкоженные утилиты цвета в 12 файлах на семантические токены в [ui/assets/css/tokens.css](ui/assets/css/tokens.css), зафиксировав явное задокументированное исключение для печатной вёрстки [ui/pages/invoice.templ](ui/pages/invoice.templ).
- [x] **2.5. Автовалидация всех пресетов в каталоге (`presets/*.json`, 16 шт.):** добавить [internal/theme/presets_strict_test.go](internal/theme/presets_strict_test.go) и [ui/registry/presets_test.go](ui/registry/presets_test.go) со строгой проверкой JSON (`DisallowUnknownFields`), обязательных полей, валидности hex/RGB/oklch-палитр, минимального контраста WCAG AA и рендера всех `block.type` в `ui/registry` *(уточнён `accent_color` в [presets/b2b_cyber.json](presets/b2b_cyber.json))*.

### Верификация Фазы 2

- `mise run sh:lint && mise run biome:lint && mise run container:lint && mise run lint:tokens` — `0` ошибок.
- `mise exec -- go test ./internal/theme/... ./ui/registry/...` — все 17 пресетов проходят валидацию.

---

## Фаза 3. Усиление CI/CD и реальное тестирование PostgreSQL

> **Цель:** автоматизировать весь контур проверок в CI и проверять реальную совместимость SQLite и PostgreSQL.

- [x] **3.1. Разделить [.github/workflows/ci.yml](.github/workflows/ci.yml) на 3 параллельных джоба:**
  - `quality-gates`: `mise run check` (с `sqlc vet/diff`, `sh:lint`, `biome check`, `actionlint`, `rumdl check`, `lychee --offline`, `lint-tokens`, `modern_web_lint`, `agnix`, `go test -race`) + проверка чистоты сгенерированных артефактов;
  - `build-and-security`: `mise run build` + контроль бюджета размера бинарника (`<= 28 MiB`, факт `23.94 MB`) + `mise run container:lint` (`hadolint`) + `mise run container:scan` (`trivy config` + `trivy fs`);
  - `postgres-integration`: сервис-контейнер `postgres:17-alpine`, запуск интеграционных тестов при `TEST_POSTGRES_DSN=postgres://...` (реальные миграции `sql/migrations/postgres/` через `db.Open`, CRUD репозитория, сессии SCS и `RebindPostgres`).
- [x] **3.2. Добавить интеграционный тест живого PostgreSQL:** в `internal/db`, `internal/data` и `internal/auth` добавлены `postgres_integration_test.go` (`TEST_POSTGRES_DSN` / PostgreSQL `DATABASE_URL`). На реальном PostgreSQL выявлена и устранена гонка параллельных миграций `goose.Up` (`pg_advisory_lock` + `sync.Mutex` в [internal/db/connection.go](internal/db/connection.go)).
- [x] **3.3. Дополнить быстрый `pre-commit` в [lefthook.yml](lefthook.yml):** добавлены таргетные правила с `glob`-фильтрами (`shellcheck` + `shfmt` для `**/*.sh`, `biome check` для `ui/assets/**/*.{js,css}` и `presets/*.json`, `actionlint` для `.github/workflows/*.{yml,yaml}`).

### Верификация Фазы 3

- `mise exec -- actionlint` — `0` ошибок.
- `mise run check && mise run check:clean && mise run build` — полностью зелёный прогон.
- Локальный тест с Postgres-контейнером: `podman run --rm -e POSTGRES_PASSWORD=test -p 54329:5432 postgres:17-alpine` и прогон `DATABASE_URL=... go test -race ./internal/db/... ./internal/data/...`.

---

## Фаза 4. Надёжность, Go Fuzzing, покрытие и производительность

> **Цель:** защитить границы доверия от аномального ввода, закрепить пороги покрытия и подтвердить SLA (`TTFB < 5ms`, стабильность SQLite WAL).

- [x] **4.1. Добавить Go Fuzzing-тесты на границы доверия:**
  - `FuzzParseDimensions` ([internal/media/fuzz_test.go](internal/media/fuzz_test.go));
  - `FuzzSanitizeArticleHTML` ([internal/data/fuzz_test.go](internal/data/fuzz_test.go));
  - `FuzzRebindPostgres` ([internal/db/fuzz_test.go](internal/db/fuzz_test.go));
  - `FuzzSafeRedirectReferer` ([internal/server/fuzz_test.go](internal/server/fuzz_test.go));
  - `FuzzWordPressImport` ([internal/importer/fuzz_test.go](internal/importer/fuzz_test.go));
  - добавлен таск `fuzz` в [mise.toml](mise.toml) (`-fuzztime=5s`, все 5 таргетов проходят без ошибок).
- [x] **4.2. Ввести контроль покрытия кода (`test:cover`):**
  - добавлен [scripts/check-coverage.sh](scripts/check-coverage.sh) и таск `test:cover` в [mise.toml](mise.toml);
  - достигнуты и проверены пороги покрытия: `internal/auth` — `90.18%` (`>= 70%`), `internal/data` — `78.25%` (`>= 65%`), `ui/sections` — `53.99%` (`>= 50%`), `ui/sections/hero` — `65.81%` (`>= 50%`), `ui/pages/admin_articles` — `87.50%`, `ui/pages/admin_blocks` — `77.35%`, `ui/pages/admin_leads` — `84.92%`.
- [x] **4.3. Добавить Go-бенчмарки и нагрузочное тестирование HTTP:**
  - добавлены `Benchmark*`-тесты в [internal/cache/cache_bench_test.go](internal/cache/cache_bench_test.go) (`25.87 ns/op` `GetSettings`, `1.617 ns/op` `LookupRedirect/ParallelHit`), [internal/media/media_bench_test.go](internal/media/media_bench_test.go) и [internal/server/server_bench_test.go](internal/server/server_bench_test.go) (`/health` `16330 ns/op`, `/` `651034 ns/op`, `/blog` `293184 ns/op`);
  - добавлен `"aqua:hatoo/oha" = "1.17.0"` в [mise.toml](mise.toml), [scripts/bench-http.sh](scripts/bench-http.sh) и таск `bench:http` (`500/500 OK`, `0 SQLITE_BUSY`, `RPS=1960–2848`).
- [x] **4.4. Добавить опциональный dev-профилировщик:** флаг `--pprof` / `DEV_PPROF=1` в [main.go](main.go) с выделенным `*http.Server` строго на `127.0.0.1:6060` (выключен по умолчанию).

### Верификация Фазы 4

- `mise run fuzz` — `0` паник и ошибок.
- `mise run test:cover` — соблюдение целевых порогов покрытия.
- `mise exec -- go test -bench=. -benchmem ./internal/cache/... ./internal/media/... ./internal/server/...` — зафиксированный baseline производительности.

---

## Фаза 5. Браузерный E2E, визуальный контроль, ГОСТ a11y и PageSpeed 100/100

> **Цель:** закрыть главный слепой участок — проверку реального DOM, CSS, HTMX/Alpine-интерактива, адаптивной вёрстки, доступности по ГОСТ Р 52872-2019 и PageSpeed в настоящем браузере.

### Выбранная архитектура и реализация

- [x] **5.0. Выбрать и реализовать браузерный раннер** *(утверждён **Вариант A (Zero-Node, Go-нативный)**)*:
  - **Вариант A (реализован):** тесты под `//go:build e2e` в [e2e/harness_test.go](e2e/harness_test.go) на `github.com/chromedp/chromedp v0.24.6` + вендоризованный `axe-core v4.10.3` ([e2e/vendor/axe.min.js](e2e/vendor/axe.min.js)) + системный Chromium (`CACHE`/isolation: `.go-arch-lint.yml` исключает `e2e/**`, бинарник `bin/server` — `23,953,671` байт <= `28 MiB`, ноль `package.json`/`node_modules` в репозитории).
  - **Вариант B:** не выбран (Zero-Node сохранён; `@lhci/cli` в CI ставится только в отдельный job `browser-e2e-and-lighthouse`).

### Сценарии покрытия и проверки

- [x] **5.1. Функциональные E2E-потоки:** [e2e/flows_test.go](e2e/flows_test.go) (`TestE2EFunctionalFlows` — витрина, блог, каталог, отправка заявки с CSRF + honeypot + HTMX-фрагмент, корзина, вход в админку, CRUD статьи/блока/галереи, переключение темы/пресета с фиксацией `parseFormOrMultipart`, 0 JS-ошибок).
- [x] **5.2. Progressive Enhancement (No-JS):** [e2e/nojs_test.go](e2e/nojs_test.go) (`TestE2EProgressiveEnhancementNoJS` — CDP `SetScriptExecutionDisabled(true)`, `[x-cloak]`/`[data-reveal]` видимость без JS, нативная навигация `/blog` и POST `/api/leads`).
- [x] **5.3. Адаптивность, z-index и Reduced Motion (`390px` / `768px` / `1440px`):** [e2e/layout_test.go](e2e/layout_test.go) (`TestE2EResponsiveAndZIndex`, `TestE2EReducedMotion` — `scrollWidth <= innerWidth`, отсутствие перекрытий header/drawer/a11y-bar, остановка `.animate-*` при `prefers-reduced-motion: reduce`).
- [x] **5.4. Аудит доступности (`axe-core`):** [e2e/a11y_test.go](e2e/a11y_test.go) (`TestE2EAccessibilityAxe` — `0` `critical` и `serious` нарушений WCAG 2.1 AA / ГОСТ Р 52872-2019 по светлой, тёмной `main-night`, 3 ГОСТ-схемам и страницам `/`, `/blog`, `/shop`, `/admin/login`).
- [x] **5.5. Контроль PageSpeed (`lhci`):** [.lighthouserc.json](.lighthouserc.json), [scripts/check-lighthouse.sh](scripts/check-lighthouse.sh), таски `test:lighthouse`/`test:e2e` в [mise.toml](mise.toml) и 4-й job в [.github/workflows/ci.yml](.github/workflows/ci.yml); исправлен абсолютный SEO `hreflang` в [internal/i18n/middleware.go](internal/i18n/middleware.go) и [ui/layouts/base.templ](ui/layouts/base.templ). Замер для `/`, `/blog`, `/shop`: `Performance=100`, `Accessibility=98`, `Best Practices=100`, `SEO=100` (порог `>= 95` пройден по всем 4 категориям).
- [x] **5.6. Опциональная интеграция `ui-craft`:** [scripts/lint-ui-craft.sh](scripts/lint-ui-craft.sh) и таск `lint:ui-craft` (Floor `0 FAIL`, Reflex `0`, exit `0`).

### Верификация Фазы 5

- `mise run test:e2e` против свежесобранного `bin/server` с изолированной временной БД — 100% прохождение Go E2E (`5/5`), `axe-core` и Lighthouse-порогов.

---

## Фаза 6. DOX Closeout и синхронизация контрактов

> **Цель:** привести документацию и иерархию `AGENTS.md` в полное соответствие внедрённым инструментам и гейтам.

- [x] **6.1. Обновить корневой [AGENTS.md](AGENTS.md):** актуализирован раздел Verification (таски `mise`, `sqlc:check`, `sh:lint`, `biome:lint`, `container:lint`, `container:scan`, `lint:tokens`, `lint:ui-craft`, `fuzz`, `test:cover`, `bench:http`, `test:e2e:browser`, `test:lighthouse`, `test:e2e`, 4 job в CI и prerequisites окружения).
- [x] **6.2. Обновить дочерние DOX-контракты:** синхронизированы [internal/AGENTS.md](internal/AGENTS.md), [ui/AGENTS.md](ui/AGENTS.md), [presets/AGENTS.md](presets/AGENTS.md) и [deploy/AGENTS.md](deploy/AGENTS.md); [ui/components/cinematic/AGENTS.md](ui/components/cinematic/AGENTS.md) и [ui/components/cinematic_2/AGENTS.md](ui/components/cinematic_2/AGENTS.md) намеренно оставлены без изменений.
- [x] **6.3. Проверить спецификации и финальные гейты:** пройдены `mise run agnix:check`, `mise run check`, `golangci-lint --build-tags=e2e ./e2e/...`, `mise run build` (`bin/server <= 28 MiB`), `mise run test:e2e`, `mise run lint:ui-craft`, `mise run container:lint`, `mise run container:scan` и повторная идемпотентность `mise run generate && mise run sqlc:check`.

---

## Матрица рисков и ключевых ограничений

| Этап | Фазы | Основные риски и меры защиты |
|---|---|---|
| **Спринт 1** | Фаза 0 + Фаза 1 | При устранении `sqlc diff` сверить ручные запросы в [internal/db/articles.sql.go](internal/db/articles.sql.go), чтобы не потерять правки CRUD и безопасности |
| **Спринт 2** | Фаза 2 + Фаза 3 | В [scripts/lint-tokens.sh](scripts/lint-tokens.sh) не сломать печатную вёрстку [ui/pages/invoice.templ](ui/pages/invoice.templ); в `biome.json` жёстко исключить `*.min.js` и скомпилированные CSS |
| **Спринт 3** | Фаза 4 + Фаза 5 + Фаза 6 | Тяжёлые прогоны (`trivy`, `fuzz`, `lhci`, `test:e2e`) не включать в `pre-commit`, запускать только в CI и явными тасками; перед Фазой 5 утвердить Вариант A или B |

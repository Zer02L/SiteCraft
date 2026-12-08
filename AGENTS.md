# DOX framework

- DOX is highly performant AGENTS.md hierarchy installed here
- Agent must follow DOX instructions across any edits

## Core Contract

- AGENTS.md files are binding work contracts for their subtrees
- Work products, source materials, instructions, records, assets, and durable docs must stay understandable from the nearest applicable AGENTS.md plus every parent AGENTS.md above it

## Read Before Editing

1. Read the root AGENTS.md
2. Identify every file or folder you expect to touch
3. Walk from the repository root to each target path
4. Read every AGENTS.md found along each route
5. If a parent AGENTS.md lists a child AGENTS.md whose scope contains the path, read that child and continue from there
6. Use the nearest AGENTS.md as the local contract and parent docs for repo-wide rules
7. If docs conflict, the closer doc controls local work details, but no child doc may weaken DOX

Do not rely on memory. Re-read the applicable DOX chain in the current session before editing.

## Update After Editing

Every meaningful change requires a DOX pass before the task is done.

Update the closest owning AGENTS.md when a change affects:

- purpose, scope, ownership, or responsibilities
- durable structure, contracts, workflows, or operating rules
- required inputs, outputs, permissions, constraints, side effects, or artifacts
- user preferences about behavior, communication, process, organization, or quality
- AGENTS.md creation, deletion, move, rename, or index contents

Update parent docs when parent-level structure, ownership, workflow, or child index changes. Update child docs when parent changes alter local rules. Remove stale or contradictory text immediately. Small edits that do not change behavior or contracts may leave docs unchanged, but the DOX pass still must happen.

## Hierarchy

- Root AGENTS.md is the DOX rail: project-wide instructions, global preferences, durable workflow rules, and the top-level Child DOX Index
- Child AGENTS.md files own domain-specific instructions and their own Child DOX Index
- Each parent explains what its direct children cover and what stays owned by the parent
- The closer a doc is to the work, the more specific and practical it must be

## Child Doc Shape

- Create a child AGENTS.md when a folder becomes a durable boundary with its own purpose, rules, responsibilities, workflow, materials, or quality standards
- Work Guidance must reflect the current standards of the project or user instructions; if there are no specific standards or instructions yet, leave it empty
- Verification must reflect an existing check; if no verification framework exists yet, leave it empty and update it when one exists

Default section order:

- Purpose
- Ownership
- Local Contracts
- Work Guidance
- Verification
- Child DOX Index

## Style

- Keep docs concise, current, and operational
- Document stable contracts, not diary entries
- Put broad rules in parent docs and concrete details in child docs
- Prefer direct bullets with explicit names
- Do not duplicate rules across many files unless each scope needs a local version
- Delete stale notes instead of explaining history
- Trim obvious statements, repeated rules, misplaced detail, and warnings for risks that no longer exist

## Closeout

1. Re-check changed paths against the DOX chain
2. Update nearest owning docs and any affected parents or children
3. Refresh every affected Child DOX Index
4. Remove stale or contradictory text
5. Run existing verification when relevant
6. Report any docs intentionally left unchanged and why

## User Preferences

- **SiteCraft Architecture**: Go 1.27 + Chi v5 + modernc/sqlite (PostgreSQL-ready) + sqlc + goose + scs + Pure-Go `golang.org/x/image` (`CGO=0`) + Templ + HTMX + Alpine.js + Tailwind CSS v4. Single binary (~22 MB), RAM ~15-20 MB, TTFB < 5ms, PageSpeed 100/100, zero Node.js runtime in production, Zero-GSAP animations, type-safe Templ, Tailwind v4 design tokens.
- **Templ & Source Mapping Contracts**:
  - STRICT: Never edit generated `*_templ.go` files directly. Always edit the source `*.templ` file and re-generate via `templ generate`.
  - DOM Source Mapping: Base components and dynamic blocks must maintain `data-component`, `data-source`, and `data-field` attributes to allow 1:1 visual element mapping in T3 Code preview and AI inspectors.
- **Generated Styles Exclusion**:
  - STRICT: `ui/assets/styles.css` and `ui/assets/admin.css` are automatically compiled build artifacts. AI agents must NEVER inspect, read, view, or edit them. All styling and token edits belong strictly in `ui/assets/input.css`, `ui/assets/admin_input.css`, or `ui/assets/css/tokens.css`.
- **Anti-Slop Guard (Design & Copy Integrity)**:
  - Strict protection against generic AI templates, visual noise, and hallucinated marketing slop across all B2B/B2C components.
  - **Palettes & Tokens**: Ban default purple-to-indigo gradients (`from-indigo-500 to-purple-600`) and arbitrary blurred background orbs (`blur-3xl`). Color schemes must originate from `presets/*.json` or explicit project briefs.
  - **Copywriting**: Ban abstract marketing filler ("инновационные решения", "лидеры рынка", "революционный подход"). Headings and offers must follow the factual formula: specific service/product + measurable benefit/timeline/standard.
  - **Proof & Trust**: Ban fake testimonials with stock photos. Use real case studies (estimate, scope, timeline, materials), verified UGC reviews from SQLite/PostgreSQL, or external review links (Yandex/Avito).
  - **Layout Rhythm**: Avoid monotonous 3-identical-card grids. Vary structural density (split heroes, asymmetrical bento, interactive quizzes, accent timelines).
  - **Tactile Performance (60 FPS)**: Content must be readable instantly without waiting for scroll animations. Animations limited to `transform` and `opacity` (150–200ms) with full `prefers-reduced-motion` and No-JS progressive enhancement.
  - **Craft & Heuristic Audit**: Use the shared `ui-craft` skill (`ui-lint.py preflight`, `ui-lint.py lint --profile commercial|editorial|app` for 0-token deterministic Floor/Reflex verification without Node.js, and `snapshot`/`kept` to preserve forms/links/HTMX/data hooks during redesigns).
  - **Modern Web & Baseline Standards**: Use `.agents/skills/modern-web-guidance/` (commands `audit`, `modernize`, `baseline`, `recipes`) and `.agents/skills/modern-web-guidance/scripts/modern_web_lint.py` to enforce native Baseline primitives (`<dialog>`, Popover API, CSS Anchor, `@container`, `@starting-style`, View Transitions, `fetchpriority`) and eliminate legacy JS bloat without Node.js runtime.
- **Ponytail (Lazy Senior Dev Mode)**:
  - Best code is the code never written. Solve problems with minimal diffs and no over-engineering.
  - Before writing, grep callers to establish full scope (callers, templates, tests, fixtures, configs).
  - Solution priority: Reuse codebase > Go stdlib / Web platform > installed dependencies > shortest working diff.
  - Shortcuts: Must be marked `// shortcut: <limit>, <upgrade condition>`.
  - Quality & Checks: New non-trivial logic requires a compact test. Never cut validation at trust boundaries, error handling that prevents data loss, security (XSS bluemonday, CSRF, honeypot), accessibility (ГОСТ Р 52872-2019, prefers-reduced-motion), or explicit user requirements.
  - Cookbooks: Check `.agents/cookbooks/` for canonical Templ CVA, HTMX endpoint, and secure form snippets.
  - Response format: End code-change replies with 1-2 lines detailing what was skipped/untested and any known risks.

## Verification

- Canonical check command: `mise run check` (runs `generate` for `sqlc` + `templ` + `tailwindcss` v4, `sqlc vet` / `sqlc diff`, `go-arch-lint check`, `ast-grep scan`, `betterleaks detect --no-git`, `typos`, `golangci-lint run ./...`, `go vet ./...`, `govulncheck ./...`, `sh:lint`, `biome check`, `actionlint`, `rumdl check .`, `lychee`, `mermaid-check`, `agnix validate .`, `modern_web_lint.py`, `heavy -- go test -race ./...`, and `./scripts/lint-tokens.sh`)
- Dev environment prerequisites: prepend `$HOME/.local/share/mise/shims` to `PATH`; `sqlite3` and `jq` are available for local inspection/presets; system Chromium/Chrome (`CHROME_BIN`/`CHROME_PATH` fallback in [scripts/check-lighthouse.sh](scripts/check-lighthouse.sh) and [e2e/harness_test.go](e2e/harness_test.go)) powers browser E2E/Lighthouse.
- Quality Gates & Tooling (managed via `mise` in [mise.toml](mise.toml)):
  - **SQL & Schema Guard**: `mise run sqlc:check` (`sqlc vet` + `sqlc diff`) keeps `sql/queries/*.sql` and generated `internal/db/*.sql.go` in sync; `mise run check:clean` verifies clean generated CSS/Templ/sqlc artifacts against `HEAD`.
  - **Architecture Guard**: [`.go-arch-lint.yml`](.go-arch-lint.yml) enforces strict layer isolation (`server`, `data`, `db`, `models`, `typography`, `theme`, `ui`, with `e2e/**` excluded).
  - **Structural & Anti-Slop Guard**: [`.ast-grep-rules/`](.ast-grep-rules/) and [`sgconfig.yml`](sgconfig.yml) (`ast-grep`) enforce custom AST patterns (`no-raw-sql-fmt`, `no-http-default-client`, `no-ctx-background-in-http`, `audit-templ-raw`).
  - **Secret Leak Guard**: `betterleaks` (with drop-in `.gitleaks.toml` compatibility and BPE tokenization) stops credential leaks.
  - **UI Tokens & Web Standards Guards**: `mise run lint:tokens` ([scripts/lint-tokens.sh](scripts/lint-tokens.sh)) scans all `ui/**/*.templ` recursively (waiving [ui/pages/invoice.templ](ui/pages/invoice.templ) print layout), `mise run lint:modern-web` scans native Baseline primitives, and optional `mise run lint:ui-craft` ([scripts/lint-ui-craft.sh](scripts/lint-ui-craft.sh)) runs local `ui-lint.py`.
  - **Shell, Frontend & Preset Linting**: `mise run sh:lint` (`bash -n`, `shellcheck -x`, `shfmt -d -i 2 -ci`) validates repository scripts; `mise run biome:lint` ([biome.json](biome.json)) checks `ui/assets/js/*.js`, `ui/assets/css/*.css`, and `presets/*.json`.
  - **Container Linting & CVE Scanning**: `mise run container:lint` (`hadolint`) and `mise run container:scan` (`trivy config` + `trivy fs` on HIGH/CRITICAL severity).
  - **Typo & Spell Checker**: [`.typos.toml`](.typos.toml) prevents misspellings in code, templates, and dictionaries.
  - **Code Quality**: [`.golangci.yml`](.golangci.yml) enforces 15 static analysis linters (`govet`, `errcheck`, `staticcheck`, `ineffassign`, `unused`, `gosec`, `bodyclose`, `sqlclosecheck`, `rowserrcheck`, `noctx`, `errorlint`, `nilerr`, `durationcheck`, `gocritic`, `thelper`).
  - **Vulnerability Scanner**: `govulncheck` checks reachable CVEs in dependencies.
  - **Documentation & Links Linter**: [`.rumdl.toml`](.rumdl.toml) (`rumdl`) ensures Markdown hygiene, while [`lychee.toml`](lychee.toml) (`lychee`) verifies documentation and SSG links.
  - **Diagram & CI Validators**: `mermaid-check` validates embedded Mermaid diagrams without Node.js; `actionlint` validates GitHub Actions workflows.
  - **Fuzzing, Coverage & Performance**: `mise run fuzz` runs 5 Go fuzz targets at trust boundaries; `mise run test:cover` ([scripts/check-coverage.sh](scripts/check-coverage.sh)) enforces package coverage floors; `mise run bench:http` (`oha`) checks zero `SQLITE_BUSY` under load; `--pprof` / `DEV_PPROF=1` exposes `net/http/pprof` strictly on `127.0.0.1:6060` when explicitly enabled.
  - **Browser E2E, ГОСТ A11y & Lighthouse**: `mise run test:e2e:browser` (`//go:build e2e` `chromedp` + vendored `axe-core`), `mise run test:lighthouse` ([.lighthouserc.json](.lighthouserc.json), `>= 95` across Performance/Accessibility/Best Practices/SEO), and `mise run test:e2e` (both suites combined; Zero-Node in repo/binary).
  - **CI Pipeline**: [`.github/workflows/ci.yml`](.github/workflows/ci.yml) runs 4 parallel jobs (`quality-gates`, `build-and-security` with `<= 28 MiB` `bin/server` cap, `postgres-integration` against `postgres:17-alpine`, and `browser-e2e-and-lighthouse`).
  - **Git Hook Orchestration**: [`lefthook.yml`](lefthook.yml) runs sub-200ms parallel pre-commit checks (`secrets`, `arch`, `ast`, `tokens`, `typos`, `sh:lint`, `biome:lint`, `sqlc-vet`) and pre-push quality gates.
  - **Parallelism Semaphore**: `heavy` throttles builds and tests to prevent workstation/VPS freeze during multi-agent workflows.
  - **Agent Specs Linter**: [`.agnix.toml`](.agnix.toml) (`agnix`) validates `AGENTS.md`, `CLAUDE.md`, and `.agents/skills/`.
  - **Multi-Agent Worktrees**: `mise run worktree:add <name>`, `mise run worktree:list`, `mise run worktree:rm <name>` manage isolated workspaces.
  - **Future Horizon**: Design-First API via `TypeSpec` + `vacuum` reserved in [MIGRATION_ROADMAP.md](MIGRATION_ROADMAP.md) for future public partner REST APIs.
- Full production build: `mise run build`
- Dev server with live reload: `mise run dev` — `scripts/dev-port-guard.sh` stops a stale `tmp/main` from a previous air session before air binds `$PORT`; air sends SIGINT with a 2s grace period so the app shuts down cleanly. A foreign process holding the port is never killed — stop it manually.

## Child DOX Index

- [internal/AGENTS.md](internal/AGENTS.md) — Backend core: Chi routing, SQLite/PostgreSQL data layer via sqlc & goose, HTTP handlers, middleware, SCS sessions, Pure-Go media pipeline, caching, i18n, events, business modules, and tests.
- [ui/AGENTS.md](ui/AGENTS.md) — Frontend presentation: Templ components, layouts, pages, Tailwind v4 design tokens, Go Variants (CVA), and static assets.
- [presets/AGENTS.md](presets/AGENTS.md) — Vertical business configs: SMB niche JSON presets, theme colors, section structures, and seed data.
- [deploy/AGENTS.md](deploy/AGENTS.md) — Deployment & operations: single-binary systemd units, Nginx/Caddy reverse proxies, modular fleet orchestration (`fleet.sh`, `scripts/fleet/`), safe deployment, and Zero-RAM watchdog monitoring.

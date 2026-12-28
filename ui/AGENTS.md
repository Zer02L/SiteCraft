# ui

Frontend presentation layer, Templ templates, Tailwind CSS v4 styling, component registries, and static web assets.

## Purpose

Owns the user interface architecture of SiteCraft: compiling type-safe HTML templates, managing Tailwind v4 design tokens, registering pluggable page blocks, and embedding static assets into the binary.

## Ownership

- `ui/assets/` — Tailwind CSS entry points: public storefront (`input.css` -> `styles.css`) and admin dashboard (`admin_input.css` -> `admin.css`, including `@layer components` `.admin-list-grid` and `.admin-list-row`), runtime tokens (`tokens.css`), client scripts (`admin-oklch-guard.js`, `admin-palette-extractor.js`, `admin-blocks-editor.js`, `admin-article-editor.js`, `admin-ux.js`), icons, and `images/`.
- `ui/assets/fonts/` & `ui/assets/css/fonts.css` — Zero-CDN self-hosted, subsetted WOFF2 web fonts (Inter, Bebas Neue, Merriweather).
- `ui/components/` — Reusable Templ components (base primitives, headers, footers, drawers, modals, widgets, responsive `<img srcset>` helper `responsive_image.templ`, and semantic public HTMX partials in `htmx_partials.templ`: `FormFeedback`, `LeadSuccessPartial`, `CouponValidationPartial`, `CheckoutSuccessPartial`, `TrackStatusPartial`).
- `ui/components/base/` — Zero-allocation Go Variants (CVA) button, badge, card, input, and modal primitives.
- `ui/components/cinematic/` — 31 Zero-GSAP cinematic animation and scrollytelling modules.
- `ui/components/icons/` — Self-contained type-safe Lucide SVG icon components compiled via Templ.
- `ui/components/cinematic_2/` — Screen 1 & Screen 2 components adapted from jhill.com (cinematic video hero and tilted ArtStation marquee collage).
- `ui/layouts/` — Master templates (`base.templ` with deferred local HTMX/Alpine scripts, `settings.EnableTMA`-gated deferred Telegram WebApp SDK, `ui.AssetURL` content-hash cache-busting, and `sitecraft_server_theme`-checked theme priority bypassing `preview=true`) and SEO/meta tag helpers.
- `ui/pages/` — Top-level page views (home + `CustomPage`, blog, tracker, shop, invoice, vip, fleet, legal, `payment_success.templ`, client admin including `client_admin_shell.templ` with `adminSidebarRail`/`adminCommandPalette`, `client_admin_list_parts.templ` with `AdminStatusBadge`/`AdminEmptyState`/`AdminDeleteIconBtn`, `client_admin_orders.templ`, `client_admin_coupons.templ`, `client_admin_directory.templ`, extended `client_admin_media.templ`, A/B + UTM analytics in `client_admin_leads.templ`, `commerce_config` and notification logs panel in `client_admin_settings.templ`, checklist, importer) and modular admin subpackages (`admin_blocks/` with `block_editor.templ`, multi-page toolbar, `token_tuner*.templ` subcomponents, and image palette extractor, `admin_articles/`, `admin_leads/`).
- `ui/registry/` — Dynamic section registry (`BlockRegistry`), generic payload parser (`ParsePayload[T]`), and block factory pattern (`RenderBlock`).
- `ui/sections/` — Pre-built section blocks and variants (hero, features, services, booking, quiz, steps, reviews, team, map, faq, etc.).
- `ui/embed.go` — Embedded asset file system (`//go:embed all:assets`) and startup SHA-256 asset hashing (`AssetHash`, `AssetURL`).

## Local Contracts

- Type-safe templates: all HTML markup authored in `*.templ` files; never write raw unchecked HTML strings. `blog_post.templ` runs `typography.SanitizeArticleHTML(article.Content)` as defense-in-depth on article HTML, and `RenderJSONLD` escapes `</` and `<!--` to prevent script-tag breakout. `adminBlocksEditor.destroy()` disconnects `ResizeObserver` and removes `window`/`$el` listeners on HTMX tab teardown. STRICT: Never edit generated `*_templ.go` files directly.
- Admin CSRF & Session Safety: `layouts.Base` reads `auth.CSRFTokenFromContext(ctx)` and propagates it via `<meta name="csrf-token">`, `hx-headers`, and global `htmx:config:request` / `htmx:configRequest` listeners; admin `fetch()` calls (e.g. `admin-blocks-editor.js`) send `X-CSRF-Token`; login/setup forms include `csrf_token`; admin and fleet logout actions submit via `POST /admin/logout`. `RenderCustomTokens` sanitizes custom CSS colors (`sanitizeCSSColor`) before emitting inline `<style>`, `map.templ` validates embeds via `models.SafeMapIframeURL`, `chat_widget.templ` relies on the server-issued `HttpOnly` `sitecraft_chat_sid` cookie, and preview `postMessage` bridges (`base.templ`, `admin-blocks-editor.js`, `admin-palette-extractor.js`) enforce same-origin (`window.location.origin`).
- DOM Source Mapping: `RenderBlock` in `ui/registry/` must wrap dynamic blocks in `BlockWrapper` (`<div class="contents">` with `data-block` and `data-source`), and base components (`ui/components/base/`) must preserve `data-component` and `data-source` attributes for seamless T3 Code preview inspection.
- Zero-Node.js in production: compile CSS and templates ahead of time (`templ generate`, `tailwindcss`).
- STRICT Styles Exclusion: `ui/assets/styles.css` and `ui/assets/admin.css` are automatically compiled build artifacts and are strictly excluded from AI agent visibility (`.cursorignore`, `.aiignore`, `.geminiignore`). Agents must NEVER inspect, read, view, or edit `ui/assets/styles.css` or `ui/assets/admin.css`. All styling and token edits belong strictly in `ui/assets/input.css`, `ui/assets/admin_input.css`, or `ui/assets/css/tokens.css`.
- Design tokens & Semantic markup: configure themes via `@theme` in `ui/assets/input.css` and runtime CSS variables in `ui/assets/css/tokens.css`. Always use semantic utility classes (`bg-surface`, `text-content`, `text-accent`, `rounded-card`, `rounded-btn`) rather than hardcoded colors or pixel radii.
- Admin chrome: `--admin-accent` is fixed and must never derive from `--color-accent` — changing the edited site's theme must not recolor the admin panel. Admin UI (including `ui/pages/admin_blocks/`, `ui/pages/admin_leads/`, `ui/pages/admin_articles/`) uses semantic `admin-*` tokens (`--admin-on-accent` for solid accent buttons, `--admin-surface-elevated` for dialogs/popovers, `--admin-{success,warning,danger}-border` for badges); raw palette utilities are allowed only for literal preset color swatches or external SERP/device frame mockups.
- Admin Workbench & native overlays: `ClientDashboard` renders a full-bleed collapsible sidebar (`w-[240px]`/`w-[60px]`, conditional classes without `width` transitions), 52px topbar with Top-Bar Readiness Pill + `⌘K` Command Palette (`modules` loop only — never hardcode disabled module names), `#admin-htmx-indicator`, `#admin-confirm-dialog`, and global `@admin-toast.window` toast stack (`admin-toast` HX trigger). Admin modals, drawers, mobile nav, and dropdown menus use native `<dialog>` (`.admin-dialog`, `.admin-drawer-{left,right}`) and `popover="auto"` + CSS Anchor Positioning (`.admin-popover`), never `fixed inset-0` overlay divs or `@click.outside`. Admin article and service tabs/forms (`client_admin_articles.templ`, `client_admin_article_form.templ`, `client_admin_services.templ`, `client_admin_service_form.templ`) issue HTMX requests to unified `/admin/*` endpoints, and `ClientArticleForm` submits `seo_title` and `seo_description` inputs alongside `cover_image`, `remove_cover`, and `tags`.
- Admin HTMX 4 & UX module (`admin-ux.js`): htmx 4 dispatches colon-delimited event names (`htmx:before:request`, `htmx:after:request`, `htmx:response:error`, `htmx:error`, `htmx:finally:request`, `htmx:confirm`) — never use htmx 2 hyphen/camelCase names in admin templates or scripts. Destructive actions use `hx-confirm` rendered via `#admin-confirm-dialog`; long edit forms carry `data-dirty-guard` (warned on tab switch and `beforeunload`); admin mutations emit `HX-Trigger-After-Settle` JSON `admin-toast` decoded (UTF-8 from Latin-1 header bytes) by `admin-ux.js`. Admin typography defines `--text-xs` (13px) and `--text-2xs` (12px) in `admin_input.css` — avoid `text-[10px]`/`text-[11px]` in admin templates.
- Unified admin lists: `reviews`, `services`, `leads`, `articles`, `orders`, and `coupons` use `@layer components` `.admin-list-grid` (driven by container-inherited `--admin-cols-sm` / `--admin-cols-lg` CSS custom properties with `@container (width >= 56rem)`, keeping `@layer utilities` `.hidden` effective) and `.admin-list-row` (`content-visibility: auto; contain-intrinsic-size: auto 76px`) with shared primitives in `client_admin_list_parts.templ` (`client_admin_*` prefix required by `@source "../pages/client_admin*.templ"` in `admin_input.css`). Dynamic `style={ ... }` expressions for CSS custom properties must use `templ.SafeCSS`. Do not place `position: absolute` dropdowns inside `.admin-list-row` (use top-layer `<dialog>` or `popover="auto"`). `directory` (`careers`, `resources`, `branches`) reuses `AdminStatusBadge`, `AdminEmptyState`, `AdminDeleteIconBtn`, and `.admin-list-row`.
- Payload parsing: use generic `registry.ParsePayload[T any]` to parse block payloads without handwriting repetitive unmarshalers.
- Section variants: maintain variants as named functions in the owning package (e.g. `hero.CyberHero`, `sections.ReviewsSlider`) to avoid excessive micro-packages.
- Go Variants (CVA) in `ui/components/base/`: use typed Go structs for variant resolution; use `tailwind-merge-go` only when resolving conflicting override classes.
- Alpine + HTMX compatibility: use `hx-alpine-compat` patterns so dynamic DOM replacements safely reinitialize Alpine state without memory leaks. For in-tab HTMX updates, keep the owning `x-data` element mounted and target an inner container; swapping the root makes child `x-show` expressions evaluate before the parent scope exists.
- CSS Data-Variants: prefer native Tailwind v4 data variants (`data-open:`, `data-active:`) triggered by Alpine data attributes over manual JavaScript class manipulation.
- Accessibility standard: adhere to ГОСТ Р 52872-2019 accessibility mode (`body.a11y-mode`) and honor `@media (prefers-reduced-motion: reduce)`.
- Anti-Slop Guard in UI: All components must use semantic tokens from `presets/*.json` (never default purple/indigo gradients or floating blur orbs). Elements with `[data-reveal]` must remain accessible and visible without JavaScript via `<noscript>` progressive enhancement. Animations must be restricted to `transform` and `opacity` (150–200ms) with zero layout thrashing.
- Theme switching: the admin Dark/Light toggle (`AdminThemeToggle`) must reveal the new theme with the native View Transitions `::view-transition-new(root)` clip-path circle from the pointer (450ms), never an instant flash. Before `startViewTransition`, add `html.theme-freeze` (`transition: none !important`) so the new snapshot captures final colors, and release it in `transition.finished`; guard repeated clicks with `switching`. Fallback without View Transitions is a single 320ms cross-fade of `@property`-registered `--admin-*` tokens on `:root` with `html.theme-crossfade *` suppressing descendant transitions (no global color `!important`); pause CSS animations during `theme-freeze`; `prefers-reduced-motion` switches instantly. This is the sanctioned exception to the transform/opacity-only reveal rule.

## Work Guidance

- **Recipe: How to add a new landing section block**:
  1. Create component in `ui/sections/<name>.templ` using semantic Tailwind v4 design tokens (`bg-surface`, `text-content`, etc.).
  2. Run `templ generate` to compile template to Go.
  3. Register the block in `ui/registry/registry.go` (payload struct + factory mapping in `RenderBlock`).
  4. Add default block data to JSON presets in `presets/` and run `make check`.
- Re-generate Go template code after editing any `.templ` file: `templ generate`.
- Rebuild minified CSS on utility changes: `tailwindcss -i ./ui/assets/input.css -o ./ui/assets/styles.css --minify`.
- Register new section blocks in `ui/registry/registry.go` with fallback handling.
- Audit responsive layouts across mobile (390px), tablet (768px), and desktop (1440px) using the `layout-review` skill.
- Design and audit landing, editorial, and app layouts using the shared `ui-craft` skill (`ui-deal.py` for macrostructure/composition rotation, `ui-lint.py --profile commercial|editorial|app` for deterministic anti-slop & redesign wiring checks).
- Generate or align sections against `brief.md` using the `stitch-workflow` skill.

## Verification

- Generate Templ & CSS artifacts: `mise run generate` (or `templ generate` + `tailwindcss`)
- Run UI & preset registry tests: `go test -v ./ui/...` (includes `ui/registry/presets_test.go`)
- Frontend token, JS/CSS, modern-web, and anti-slop checks: `mise run lint:tokens` (recursive across `ui/**/*.templ`; waives `ui/pages/invoice.templ` print styles), `mise run biome:lint`, `mise run lint:modern-web`, and optional `mise run lint:ui-craft`
- Real-browser UI, ГОСТ Р 52872-2019 a11y (`axe-core`), and Lighthouse (`>= 95`): `mise run test:e2e` (`mise exec -- golangci-lint run --build-tags=e2e ./e2e/...` for `e2e/` Go code)
- Rebuild production CSS:

  ```bash
  tailwindcss -i ./ui/assets/input.css -o ./ui/assets/styles.css --minify
  tailwindcss -i ./ui/assets/admin_input.css -o ./ui/assets/admin.css --minify
  ```

## Child DOX Index

- [components/cinematic/AGENTS.md](components/cinematic/AGENTS.md) — 31 Zero-GSAP cinematic animation modules, scrollytelling mechanics, and 60 FPS performance contracts.
- [components/cinematic_2/AGENTS.md](components/cinematic_2/AGENTS.md) — Screen 1 & Screen 2 components from jhill.com (100svh video hero + tilted ArtStation marquee collage).

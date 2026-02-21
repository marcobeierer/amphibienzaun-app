# AGENTS.md

Reusable engineering guide for this project type (Go + Templates + HTMX + SQLite + PWA), based on implementation decisions in this repository.

## 1) Product and UX baseline

- App type: server-rendered web app for structured field data collection.
- Primary users: mobile users in the field + admins in back office.
- Language: German (Swiss usage), no i18n in MVP.
- Form UX principles:
  - strict required fields where needed
  - non-negative integer validation for count inputs
  - clear success/error feedback after submit
  - prevent accidental double submit (replace form with success state after save)

## 2) Core stack and architecture

- Backend: Go (net/http), monolith style.
- Views: Go templates.
- Dynamic interactions: HTMX.
- Database: SQLite.
- Migrations: `github.com/golang-migrate/migrate/v4`.
- Frontend build:
  - JS bundling: esbuild
  - CSS: Tailwind CSS
  - HTMX bundled locally (no CDN)

Recommended layout:

- `cmd/server/main.go`
- `cmd/server/routes.go`
- `cmd/server/auth.go`
- `cmd/server/report_handlers.go`
- `cmd/server/admin_reports.go`
- `cmd/server/admin_species.go`
- `cmd/server/export.go`
- `cmd/server/pwa.go`
- `cmd/server/persistence.go`
- `cmd/server/functions.go`
- `cmd/server/session.go`, `species.go`, `report.go`, `report_species_count.go`, `view_data.go`
- `cmd/server/templates/*`
- `cmd/server/static/*`
- `cmd/server/migrations/*`
- `assets/js/*` and `assets/css/*` as build sources

## 2.1) Refactoring and naming conventions (Go)

- Keep handlers and methods grouped by domain in separate files (auth/report/admin/export/pwa/persistence).
- Keep struct declarations in dedicated files where useful (one file per struct in `cmd/server/*`).
- Receiver naming convention for methods:
  - always use `qq` for `*App` receivers
- HTTP parameter naming convention:
  - `rw` for `http.ResponseWriter`
  - `req` for `*http.Request`
- Keep package-level helper functions in one place:
  - plain (non-method) functions live in `cmd/server/functions.go`
  - examples: parsing helpers, redirect helpers, slug/token helpers, migration bootstrap, seed bootstrap
- `main.go` should stay focused on startup/bootstrap only.

## 3) Runtime embedding (single-binary deployment)

Embed runtime files into the binary using Go `embed`:

- templates
- static assets (css/js/sw/icons)
- SQL migrations

Pattern used:

```go
//go:embed templates/*.html static/* migrations/*.sql
var runtimeFiles embed.FS
```

Key rules:

- Parse templates from `template.ParseFS(...)`.
- Serve static files from embedded FS (`http.FileServer(http.FS(...))`).
- Load migration SQL from embedded FS via migrate `iofs` source.

## 4) Auth, roles, sessions

- Two separate passwords via env:
  - `FORM_PASSWORD`
  - `ADMIN_PASSWORD`
- Password checks are case-insensitive.
- Session cookie identifies role (`user` or `admin`).
- Access policy:
- form routes: `user` or `admin`
  - admin routes: `admin` only
- Cookie hardening:
  - `HttpOnly`
  - `SameSite=Lax`
  - `Secure` configurable (`COOKIE_SECURE=true` in HTTPS)

## 5) Security baseline

- Enforce server-side validation even if client validates.
- Add basic CSRF/origin checks for mutating requests.
- Add basic security headers (`X-Content-Type-Options`, `X-Frame-Options`, etc.).
- Keep secrets in env only.

## 6) HTMX conventions

- Prefer HTMX for all AJAX interactions and boosted navigation.
- Prefer HTMX/AJAX partial updates over full page reloads whenever feasible.
- Use `hx-boost="true"` on admin pages for link/form AJAX.
- For non-HTML downloads (CSV), disable boost on the link (`hx-boost="false"`).
- For redirects from HTMX requests, respond with `HX-Redirect`.
- For form submit UX:
  - target a container that can be swapped to success state
  - on validation error, retarget error area (`HX-Retarget`)

## 7) Data model and delete strategy

- Tables used:
  - `reports`
  - `species`
  - `report_species_counts`
  - `sessions`
- Use soft delete for admin delete actions:
  - add nullable `deleted_at` columns
  - archive instead of hard delete
  - provide restore actions/areas in admin UI
- Query rules:
  - default listing excludes archived rows
  - dedicated archived lists for restore
  - exports include only non-deleted records

## 8) CSV export

- Export format: one row per report.
- Timezone fixed to `Europe/Zurich`.
- Header includes dynamic species columns based on active species field config.
- Ensure response has attachment header:
  - `Content-Disposition: attachment; filename=...`

## 9) PWA and offline

- Provide:
  - `manifest.webmanifest`
  - service worker
  - app icon(s)
- Keep all runtime assets local (no CDN).
- In service worker fetch handler:
  - process only `http/https` schemes
  - avoid caching unsupported schemes (e.g. `chrome-extension://`)
  - swallow cache put failures to prevent console noise

## 10) Frontend design system notes

- Tailwind-based utility styling + small custom component classes in app.css.
- Keep visual identity intentional but restrained (here: subtle frog-inspired green palette).
- Accessibility rules:
  - maintain strong contrast for text, borders, and controls
  - visible focus states
  - stable page width (`overflow-y: scroll; scrollbar-gutter: stable`)
  - consistent control heights (`input`, `select`, `textarea`)

## 11) Build and run

Install and build frontend:

```bash
npm install
npm run build
```

Run backend:

```bash
FORM_PASSWORD=... ADMIN_PASSWORD=... go run ./cmd/server
```

Useful env vars:

- `FORM_PASSWORD`
- `ADMIN_PASSWORD`
- `SQLITE_PATH` (default `data/app.db`)
- `HTTP_ADDR` (default `:8080`)
- `COOKIE_SECURE` (`true`/`false`)

## 12) Migration workflow for similar projects

- Always add forward + backward SQL files.
- Keep schema changes incremental (`000001_...`, `000002_...`, etc.).
- Run migrations automatically on startup for simple deployments.
- Keep migration files embedded with binary for predictable runtime.

## 13) Practical checklist for new projects

1. Set up dual-role auth and session middleware.
2. Add embedded templates/static/migrations.
3. Wire golang-migrate with iofs source.
4. Implement form save UX with HTMX success swap.
5. Implement admin CRUD + soft delete + restore views.
6. Add CSV export with proper attachment behavior.
7. Add PWA manifest/service-worker and local icon assets.
8. Run accessibility pass (contrast, focus, control sizing, layout stability).

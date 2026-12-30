<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="./branding-pack/lockup/svg/docyard-lockup-color-dark.svg">
    <source media="(prefers-color-scheme: light)" srcset="./branding-pack/lockup/svg/docyard-lockup-color.svg">
    <img src="./branding-pack/lockup/svg/docyard-lockup-color.svg" alt="docyard" height="56">
  </picture>
</p>

<h3 align="center">Git-native developer documentation compiled in sandboxed Rust.</h3>

---

# Docyard — Developer Documentation Platform

**Docyard** is Pulsar Softwares' Git-native, self-hostable and Cloud-ready developer documentation platform.

## Architecture & Stack

- **Control Plane & Delivery (`Go`):** `chi` HTTP router, `pgx/v5`, PostgreSQL transactional outbox worker, Argon2id sessions, scoped API keys (`dy_live_...`), Git-native bare repo sync, custom domain verification & on-demand TLS check, and static/private docs routing.
- **Sandboxed Compiler (`Rust`):** `crates/builder` (`docyard-builder`, `pulldown-cmark`, `ammonia` HTML sanitizer, OpenAPI 3.0/3.1 `$ref` resolver with cycle detection, zero-dependency syntax highlighter) emitting framework-independent static HTML, `sitemap.xml`, `llms.txt`, `llms-full.txt`, and search chunks.
- **Studio Web App (`React 19 + TypeScript + pnpm`):** Embedded SPA (`//go:embed`) with MDX editor + live Rust compiler preview, `docyard.json` navigation & branding editor, deployment logs, 1-click rollback, offline `.zip` export, custom domains, and analytics.
- **Database (`PostgreSQL 16+`):** Strict multi-tenant isolation (`organization_id` + `ENABLE/FORCE ROW LEVEL SECURITY`), `tsvector` + `pg_trgm` full-text search, and partitioned analytics events.

## Screenshots

Captured from a local build serving the seeded `leyra-docs` project:

### Studio MDX Editor & Live Rust Preview
![Docyard Studio MDX Editor showing the Git repository tree, MDX source editor, and live Rust AST preview](site/assets/screenshots/studio-editor.png)

### Published Documentation Portal
![Published static documentation portal for Leyra Developer Docs with Callout, CardGroup, and sidebar navigation](site/assets/screenshots/published-docs.png)

### Auto-Generated OpenAPI 3.0/3.1 Reference
![Auto-generated OpenAPI endpoint reference page for GET /v1/workspaces](site/assets/screenshots/openapi-reference.png)

## Quick Start (Local Development)

```bash
cp .env.example .env
make build
make migrate
make seed
./bin/docyard serve
```

Then visit `http://localhost:8090`:
- **Studio Login:** `admin@leyra.pulsarsoftwares.com` / `docyard-demo`
- **Live Published Docs:** `http://localhost:8090/docs/leyra-docs/`
- **AI Agent Manifest:** `http://localhost:8090/docs/leyra-docs/llms.txt`

## Quick Start (Docker Compose)

```bash
docker compose up --build
```

## Pulsar Hub

The Studio UI lives in pulsar-hub/products/docyard: `make build-web-hub` (also run by `make build`)
builds it from `../pulsar-hub` (or `HUB_REPO=...`) into `internal/webembed/dist`, and the Dockerfile
takes pulsar-hub as the `hub` build context. Published docs pages (`/docs/...`) are rendered by the builder and are not part of it.

With `DOCYARD_HUB_SSO_SECRET` set (the Hub's `HUB_SSO_SECRET`), `POST /v1/auth/hub` signs in the
person the Hub's gateway vouches for (`X-Pulsar-Hub-Assertion`, see `internal/hubsso`) and starts a
normal Studio session (`docyard_session` cookie, CSRF token in the body, like `/v1/auth/me`). A new
person gets an account without a usable password and joins an organization: `DOCYARD_HUB_ORG_SLUG`,
else the one they already belong to, else the only one. On a fresh install the organization is
created and its first member is the owner; later newcomers are admins when the Hub says so, editors
otherwise, and existing members keep their role. Without the secret the route answers 404.

Inside the Hub the Studio is served under `/p/docyard`: API calls, the offline ZIP and the
"Live Docs" links go through the Hub's gateway.

## Repository Layout

- `cmd/docyard/` — Go CLI entrypoint (`serve`, `worker`, `migrate`, `seed`).
- `internal/` — Control plane HTTP API (`chi`), PostgreSQL RLS tenancy, Git bare repo manager, outbox worker, auth/sessions/API keys, custom domains, search, analytics, and Hub SSO.
- `crates/builder/` — Sandboxed Rust compiler (`docyard-builder`) built on `pulldown-cmark`, `ammonia`, and OpenAPI 3.0/3.1 `$ref` resolution.
- `branding-pack/` — Production logo SVGs/PNGs, outlined wordmarks, favicon pack, app icons, social previews, contact sheet, and brand guidelines.
- `site/` — Zero-dependency static landing page and documentation site ready for Coolify static-site hosting.

## Brand Assets

Production brand assets live in [`branding-pack/`](branding-pack/README.md) (Concept A **Drydock D**, Harbor Teal & Signal Amber, outlined **Plus Jakarta Sans Bold** paths):

- **Symbols:** `branding-pack/symbol/svg/` and `png/` (`256`, `512`, `1024` px)
- **Horizontal lockups:** `branding-pack/lockup/svg/` and `png/` (`600`, `1200`, `2400` px wide)
- **Favicons & web manifest:** `branding-pack/favicon-pack/` (`favicon.svg`, `favicon.ico`, `apple-touch-icon.png`, `maskable-512.png`, `site.webmanifest`)
- **App icons & avatars:** `branding-pack/app-icon/`
- **GitHub Social Previews:** `branding-pack/social/docyard-social-{dark,light}.png` (`1280×640`)
- **Preview board:** `branding-pack/preview/brand-sheet.png` and `branding-pack/preview/presentation.html`

# Shared Pool

Self-hosted personal visual reference vault with Spaces, dual **Library ↔ Infinite Canvas** views, batched **Gemini AI** tagging & organization, a native **MCP Server (`/mcp`)** for AI coding agents, a **Telegram Bot**, and a **Chrome / Firefox MV3 Extension**.

## Stack

- **Backend (`apps/server`):** Go 1.26+, Huma v2 (OpenAPI 3.1), `pgx/v5` + `sqlc`, `goose` migrations, PostgreSQL 17, official `modelcontextprotocol/go-sdk`, official `google.golang.org/genai`, local WebP media storage (zero R2/S3 required).
- **Frontend (`apps/web`):** Vue 3, TypeScript, Vite, Tailwind CSS v4, Bun, VueUse, Reka UI, vaul-vue, vue-sonner, Pinia, TanStack Query, Solar Icons, Onest + JetBrains Mono.
- **Extension (`apps/extension`):** Manifest V3 (Chrome, Edge, Brave, Arc, Firefox).
- **Production Edge (`deploy/`):** Decoupled **Caddy (`web`)** serving the Vue SPA and reverse-proxying `/api/*`, `/media/*`, `/mcp` to the isolated **Go (`server`)** + **PostgreSQL (`postgres`)** services behind global **Traefik (`traefik-net`)**.

---

## Local Development

```bash
# 1. Install JS workspace dependencies
bun install

# 2. Start Go backend (auto-runs Postgres migrations)
cd apps/server && go run ./cmd/server

# 3. Start Vue dev server (http://localhost:5173)
bun run dev:web
```

Regenerate TypeScript API client after changing Go endpoints:
```bash
cd apps/server && go run ./cmd/server -export-openapi openapi.json
bun run gen:api
```

---

## VPS Deployment (Decoupled Caddy + Go + Postgres behind Global Traefik)

```bash
cp .env.example .env
# Edit .env: set SITE_HOST, TRAEFIK_ENTRYPOINT, TRAEFIK_CERT_RESOLVER,
# POSTGRES_PASSWORD, SESSION_SECRET, and optionally GEMINI_API_KEY & TELEGRAM_BOT_TOKEN.

docker compose --env-file .env -f deploy/docker-compose.yml up -d --build
```

Architecture:
- **`web` (Caddy, `deploy/Dockerfile.web`)** joins `traefik-net` + `internal`, serves the static Vue SPA with `zstd`/`gzip` and immutable `/assets/*` caching, and reverse-proxies `/api/*`, `/media/*`, `/mcp`, `/docs*` to `server:8080` (`flush_interval -1` for MCP streaming).
- **`server` (Go, `deploy/Dockerfile.server`)** runs as non-root `app` strictly on `internal` (not exposed directly to `traefik-net`). All WebP images live in the `media_data` volume (`/data/media`) and are served only to authenticated owners/members.
- **`postgres` (PG 17)** runs strictly on `internal`.
- **Independent hosting:** Frontend and backend can also be deployed separately by setting `VITE_API_BASE_URL=https://api.yourdomain.com` when building `apps/web` and `PUBLIC_BASE_URL=https://app.yourdomain.com` on `apps/server`.

---

## Connecting AI Agents via MCP

1. Open **Settings → API Tokens** in Shared Pool and create a token (e.g. `Antigravity`).
2. Click **Copy prompt** in the **MCP Endpoint** card and paste it into any AI agent (Antigravity, Claude Code, Cursor, OpenCode, Codex).
3. Copy any card tag (`pool:k7m2p9`) or Canvas section tag (`pool:sec_x4n9q2`) and reference it directly in chat — the agent fetches metadata, notes, **and the actual saved image**.

---

## Telegram Bot (Android / Quick Forward)

1. Create a bot via `@BotFather` and put its token in `TELEGRAM_BOT_TOKEN` in `.env`.
2. Restart the server and send `/link sp_live_...` (using an API token from Settings) in a **private DM** to your bot (`/unlink` disconnects).
3. Forward links or photos anytime. Use `#tags` and `@space` (e.g. `@mobile #nav cool header`) to route directly.

---

## Browser Extension (Chrome / Firefox MV3)

- **Chrome / Edge / Brave:** Open `chrome://extensions`, enable **Developer mode**, click **Load unpacked**, and select `apps/extension`.
- **Firefox:** Open `about:debugging#/runtime/this-firefox`, click **Load Temporary Add-on…**, and select `apps/extension/manifest.json`.
- Click the extension icon → enter your Server URL & API Token → save tabs in 1 click or right-click any link/image/page!

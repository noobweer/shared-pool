# Shared Pool

Self-hosted personal visual reference vault with Spaces, dual **Library ↔ Infinite Canvas** views, multimodal **`pgvector` semantic search & similarity** (`gemini-embedding-2`), batched **Gemini AI** tagging & organization, a native **MCP Server (`/mcp`)** for AI coding agents, a **Telegram Bot**, and a **Chrome / Firefox MV3 Extension**.

<p align="center">
  <img src="docs/screenshots/library-dark.png" alt="Shared Pool — Dark Library Masonry View" width="100%" />
</p>

## Screenshots

| Infinite Canvas with Auto-Organized Sections | Inspector & Visual Similarity (`pgvector`) |
| --- | --- |
| ![Infinite Canvas](docs/screenshots/canvas-dark.png) | ![Item Inspector and Similar References](docs/screenshots/inspector-similar-dark.png) |

| Command Palette (`K` / `/`) & Hybrid Search (`Auto` / `Text` / `Semantic`) | Multi-Tag Search & Filtering |
| --- | --- |
| ![Command Palette](docs/screenshots/command-palette-dark.png) | ![Multi-Tag Filter](docs/screenshots/tags-filter-dark.png) |

## Features

- **Library ↔ Infinite Canvas:** Browse saved links and images in a filterable Masonry grid or arrange them freely into color-coded sections on a dot-grid infinite canvas.
- **Multimodal Semantic Search & Similarity (`pgvector` + `gemini-embedding-2`):**
  - **Hybrid RRF Search:** Combines PostgreSQL full-text search with 768-dim HNSW vector retrieval (`Auto`, `Text`, and `Semantic` modes) right inside the `K` / `/` Command Palette, REST API, and MCP.
  - **Similar References:** Inspect visually and conceptually related items directly inside the card inspector or via MCP (`find_similar_items`).
  - **Duplicate Awareness:** Instant exact SHA-256 pre-save detection on upload plus soft near-duplicate indicators in the inspector.
  - **Smart Inbox Triage & Auto-Organize:** Space embedding centroids improve Inbox routing accuracy, and deterministic cosine clustering groups canvas items into clean sections automatically.
- **MCP Server (`/mcp`):** Reference any item (`pool:k7m2p9`) or Canvas section (`pool:sec_x4n9q2`) directly inside AI coding agents to pull metadata, notes, and the actual saved images.
- **Zero-External-Storage Self-Hosting:** All media is converted and stored locally as WebP with SHA-256 tracking and built-in maintenance CLIs (`-cleanup-orphans`, `-backfill-embeddings`).

## Stack

- **Backend (`apps/server`):** Go 1.26+, Huma v2 (OpenAPI 3.1), `pgx/v5` + `sqlc`, `goose` migrations, PostgreSQL 17 + `pgvector` (`vector(768)` HNSW), official `modelcontextprotocol/go-sdk`, official `google.golang.org/genai`, local WebP media storage (zero R2/S3 required).
- **Frontend (`apps/web`):** Vue 3, TypeScript, Vite, Tailwind CSS v4, Bun, VueUse, Reka UI, vaul-vue, vue-sonner, Pinia, TanStack Query, Solar Icons, Onest + JetBrains Mono.
- **Extension (`apps/extension`):** Manifest V3 (Chrome, Edge, Brave, Arc, Firefox).
- **Production Edge (`deploy/`):** Decoupled **Caddy (`web`)** serving the Vue SPA and reverse-proxying `/api/*`, `/media/*`, and `/mcp` to the isolated **Go (`server`)** + **PostgreSQL (`postgres`)** services behind global **Traefik (`traefik-net`)**.

---

## Local Development

```bash
# 1. Install JS workspace dependencies
bun install

# 2. Start Go backend (auto-runs Postgres + pgvector migrations)
cd apps/server && go run ./cmd/server

# 3. Start Vue dev server (http://localhost:5173)
bun run dev:web
```

Regenerate TypeScript API client after changing Go endpoints:
```bash
cd apps/server && go run ./cmd/server -export-openapi openapi.json
bun run gen:api
```

Maintenance commands (run against your configured `DATABASE_URL` / `MEDIA_DIR`):
```bash
# Re-queue missing or older-model embeddings after upgrading or enabling GEMINI_API_KEY
cd apps/server && go run ./cmd/server -backfill-embeddings

# Clean up orphaned local media files (dry-run by default; pass -apply to delete)
cd apps/server && go run ./cmd/server -cleanup-orphans
```

---

## VPS Deployment (Decoupled Caddy + Go + Postgres behind Global Traefik)

```bash
cp .env.example .env
# Edit .env: set SITE_HOST, TRAEFIK_ENTRYPOINT, TRAEFIK_CERT_RESOLVER,
# POSTGRES_PASSWORD, and optionally GEMINI_API_KEY & TELEGRAM_BOT_TOKEN.

docker compose --env-file .env -f deploy/docker-compose.yml up -d --build
```

Architecture:
- **`web` (Caddy, `deploy/Dockerfile.web`)** joins `traefik-net` + `internal`, serves the static Vue SPA with `zstd`/`gzip` and immutable `/assets/*` caching, handles `/healthz`, and reverse-proxies `/api/*`, `/media/*`, and `/mcp` to `server:8080` (`flush_interval -1` for SSE & Streamable HTTP MCP; OpenAPI `/docs` stays private).
- **`server` (Go, `deploy/Dockerfile.server`)** runs as non-root `app` strictly on `internal` (not exposed directly to `traefik-net`). All WebP images live in the `media_data` volume (`/data/media`) and are served only to authenticated owners/members.
- **`postgres` (`pgvector/pgvector:pg17`)** runs strictly on `internal`.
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

---

## License

Shared Pool is licensed under the **GNU Affero General Public License v3.0 (AGPL-3.0)** — see [`LICENSE`](LICENSE) for full terms.

If you run a modified version of Shared Pool as a network service / SaaS, AGPL-3.0 requires making the corresponding source code of your modifications available under AGPL-3.0. For commercial licensing inquiries (e.g. proprietary SaaS or white-label use without AGPL-3.0 source disclosure), please contact the repository owner.

### Third-Party Assets
- Icons: [Solar Icons](https://github.com/480-Design/Solar-Icon-Set) (`CC-BY-4.0`)
- Typography: [Onest](https://onest.md/) & [JetBrains Mono](https://www.jetbrains.com/lp/mono/) (`OFL-1.1`)

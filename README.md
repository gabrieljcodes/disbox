<div align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/brand/relais-banner-dark.png">
    <source media="(prefers-color-scheme: light)" srcset="assets/brand/relais-banner-light.png">
    <img alt="relais — Self-Hosted TorBox Relay, Media Hub &amp; Persistent Proxy" src="assets/brand/relais-banner-dark.png" width="100%">
  </picture>

  <br><br>

  [![CI](https://img.shields.io/github/actions/workflow/status/gabrieljcodes/disbox/ci.yml?branch=master&style=flat-square&label=CI&labelColor=09090b&color=10b981)](https://github.com/gabrieljcodes/disbox/actions/workflows/ci.yml)
  [![Release](https://img.shields.io/github/v/release/gabrieljcodes/disbox?style=flat-square&label=Release&labelColor=09090b&color=10b981)](https://github.com/gabrieljcodes/disbox/releases)
  ![Go](https://img.shields.io/badge/Go-1.26-18181b?style=flat-square&labelColor=09090b)
  [![License: AGPL-3.0](https://img.shields.io/badge/License-AGPL--3.0-18181b?style=flat-square&labelColor=09090b)](LICENSE)

  <p><strong>A self-hosted TorBox relay, download orchestrator, media hub, and persistent proxy written in Go — with a web dashboard, cloud-to-cloud exports, REST API, native MCP server, and Discord bot.</strong></p>

  <p>
    <a href="#overview">Overview</a> ·
    <a href="#web-dashboard">Dashboard</a> ·
    <a href="#quick-start">Quick Start</a> ·
    <a href="#architecture">Architecture</a> ·
    <a href="#configuration">Configuration</a> ·
    <a href="#clients--integrations">Clients &amp; API</a> ·
    <a href="#license">License</a>
  </p>
</div>

---

## Overview

- **TorBox Relay & Multi-Key Pool:** Orchestrates torrents (magnet URIs, infohashes, `.torrent` files) and supported web hosters with automatic slot-limit failover across multiple encrypted TorBox API keys, a prioritized worker queue, and an optional global `cache_only` mode.
- **Persistent Proxy & Built-in Media Viewer:** Issues stable proxy URLs (`/dl/{token}`) that survive restarts, paired with an interactive archive/directory browser (`/browse/{token}`), embedded video/image player (`/view/{token}`), and text/comic reader (`/read/{token}` for `.txt`, `.nfo`, `.log`, and archives).
- **Zero-Bandwidth Cloud-to-Cloud Exports:** Dispatches completed transfers directly from TorBox to Google Drive, Dropbox, OneDrive, Gofile, 1Fichier, PixelDrain, or a user-configured FTP server without routing bulk traffic through the host machine.
- **Media & Game Discovery:** Unified catalog search across TMDB (movies and series), AniList (anime), IGDB + Hydra repack JSON sources (games, with optional FlareSolverr proxy), and AIOStreams cached torrent streams with resolution, codec, and language metadata.
- **Web Dashboard & Access Control:** Full-featured single-binary web console (embedded via `go:embed`) featuring Discord OAuth2 authentication, live throughput telemetry, Whitelist/Blacklist enforcement, Discord Guild Role Auto-Sync, per-user monthly GB quotas, and an Admin Panel.
- **Public REST API, Native MCP & Discord Bot:** Bearer-authenticated `/api/v1/*` REST API with interactive Scalar OpenAPI docs (`/api/v1/docs`), native Model Context Protocol server (`/api/v1/mcp`, SSE, and `--mcp` stdio) for AI assistants and automation, and an integrated Discord bot client with progress monitoring and structured embeds.

---

## Web Dashboard

The embedded console is served at `/dashboard` using a 3-zone obsidian/emerald layout (top telemetry bar with dry rectangular tabs, left throughput & metrics sidebar, and a central contact-sheet transfer grid):

| Module | Route / Tab | Capabilities |
| :--- | :--- | :--- |
| **Downloads** | `DOWNLOADS` | Contact-sheet transfer list with live progress polling, search (`/`), status/type filters, sorting, pagination, bulk download/delete, rename, link regeneration, and one-click cloud/FTP push. |
| **Queue** | `QUEUE` | Live TorBox slot capacity, active worker count, queued job ordering, position adjustments, and cancellation. |
| **Add Transfer** | `ADD TRANSFER` | Auto-detecting magnet/hash/URL submission (multi-line batch support) and `.torrent` file drag-and-drop upload. |
| **Media Search** | `MEDIA SEARCH` | Integrated TMDB, AniList, IGDB/Hydra, and AIOStreams torrent discovery with cached-stream indicators and language filtering. |
| **API Tokens** | `API TOKENS` | Generate and revoke personal `rls_*` Bearer keys with ready-to-copy REST examples and MCP client JSON configs (Streamable HTTP, SSE, stdio). |
| **Admin Panel** | `ADMIN PANEL` | Manage TorBox API key pool, Whitelist/Blacklist, Discord Guild Role Auto-Sync, `cache_only` mode, monthly GB limits, stale download cleanup, game source sync, global history, and announcements. |
| **Hosters & Speedtest** | `/hosters` · `Speedtest` | Live TorBox hoster registry (online status, daily quotas, max file size) and built-in server throughput/latency benchmark. |
| **Browser & Viewers** | `/browse/` · `/view/` · `/read/` | File tree explorer with search/sorting, direct ZIP export, in-browser video/image viewer, and text/NFO/log reader. |

---

## Quick Start

### Pre-built Binary (GitHub Releases)

Download the archive for your platform from [GitHub Releases](https://github.com/gabrieljcodes/disbox/releases) (`linux/amd64`, `linux/arm64`, `darwin/amd64`, `darwin/arm64`, `windows/amd64`) and verify checksums against `SHA256SUMS`:

```bash
tar -xzf relais_<version>_linux_amd64.tar.gz
cd relais_<version>_linux_amd64
cp .env.example .env
# Edit .env with your credentials
./relais
```

### Docker Compose

```bash
cp .env.example .env
# Edit .env (set RELAIS_BOT_TOKEN, RELAIS_ENCRYPTION_KEY, and OAuth2 values)
docker compose up -d --build
```

By default, `docker-compose.yml` mounts `./data:/app/data` and initializes a pure-Go SQLite database at `/app/data/relais.db` with WAL journaling enabled (zero external database service required). An optional `flaresolverr` container is included for Cloudflare-protected game source indexes.

Container images for tagged releases are also published to GHCR:

```bash
docker pull ghcr.io/gabrieljcodes/disbox:latest
```

### Building from Source

**Requirements:** Go `1.26+`, Node.js `20+`

```bash
# 1. Build the embedded frontend assets into proxy/dist
npm ci
npm run build

# 2. Compile a static binary with pure-Go SQLite (no CGO)
CGO_ENABLED=0 go build -ldflags="-s -w -X relais/version.Version=dev" -o relais .

# 3. Verify version and start
./relais --version
./relais
```

---

## Architecture

```mermaid
flowchart LR
    Clients["Clients<br/>Web Dashboard · REST API · MCP · Discord Bot"] <--> Core["relais<br/>Go Single Binary · Persistent Proxy · SQLite WAL"]
    Core <--> TorBox["TorBox API<br/>Multi-Key Fallback Pool &amp; Queue"]
    TorBox <--> Cloud["Cloud Exports<br/>GDrive · Dropbox · OneDrive · Gofile · 1Fichier · PixelDrain · FTP"]
    Core <--> Discovery["Discovery<br/>TMDB · AniList · IGDB · AIOStreams"]
```

---

## Configuration

Copy `.env.example` to `.env` or pass variables directly via Docker / systemd.

| Variable | Default | Required | Description |
| :--- | :--- | :---: | :--- |
| `RELAIS_BOT_TOKEN` | — | Yes | Discord Bot token used by the integrated Discord client. |
| `RELAIS_PORT` | `8080` | No | HTTP listen port for the dashboard, proxy, REST API, and MCP server. |
| `RELAIS_BASE_URL` | `http://localhost:8080` | No | Public origin used to build permanent `/dl/` links and OAuth2 callbacks. |
| `RELAIS_DATABASE_URL` | `data/relais.db` | No | SQLite file path (pure-Go WAL default) or `postgres://...` DSN. |
| `RELAIS_ENCRYPTION_KEY` | — | Recommended | 32-character secret key (`openssl rand -hex 16`) for AES-GCM encryption of TorBox keys, cloud tokens, and FTP passwords. |
| `RELAIS_DISCORD_CLIENT_ID` | — | Optional | Discord OAuth2 Client ID; enables the Web Dashboard when paired with Client Secret. |
| `RELAIS_DISCORD_CLIENT_SECRET` | — | Optional | Discord OAuth2 Client Secret. |
| `RELAIS_ADMIN_USERS` | — | Optional | Comma-separated Discord User IDs granted Admin Panel and administrative API access. |
| `RELAIS_ADMIN_API_ENABLED` | `true` | No | Enable or disable `/api/v1/admin/*` endpoints. |
| `RELAIS_PROXY_MODE` | `true` | No | Proxy file downloads through `relais` rather than redirecting directly to upstream URLs. |
| `RELAIS_USER_ID` / `RELAIS_API_KEY` | — | Optional | Default user identity or Bearer token when running local stdio MCP mode (`./relais --mcp`). |

> Legacy variable names (`DISCORD_BOT_TOKEN`, `DISCORD_CLIENT_ID`, `DISCORD_CLIENT_SECRET`, `ADMIN_USERS`, `DATABASE_URL`, `ENCRYPTION_KEY`, `PROXY_PORT`, `PROXY_BASE_URL`, `ADMIN_API_ENABLED`, `PROXY_MODE`) remain accepted as automatic fallbacks with a startup deprecation notice.

### Multi-Key Fallback

TorBox API keys are managed dynamically through **Admin Panel -> TorBox Keys** and persisted encrypted in the database. When one key hits its active concurrent download slot limit, `relais` automatically rotates to the next available key in the pool or queues the transfer until a slot clears.

### Cache-Only Mode

Toggle **Cache Only Mode** under **Admin Panel -> Global Settings** to restrict transfers exclusively to torrents already cached in TorBox. Uncached torrents and web downloads are rejected immediately to preserve active slots.

### Reverse Proxy / Cloudflare Tunnel

When running behind Nginx, Caddy, Traefik, or Cloudflare Tunnel, set `RELAIS_BASE_URL` to your external HTTPS origin (for example `https://relais.example.com`) so permanent download links, OpenGraph previews, and OAuth2 redirects resolve externally.

### Discord OAuth2

In the Discord Developer Portal, add `{RELAIS_BASE_URL}/auth/callback` (for example `http://localhost:8080/auth/callback` locally or `https://relais.example.com/auth/callback` in production) under **OAuth2 -> Redirects**, then configure `RELAIS_DISCORD_CLIENT_ID` and `RELAIS_DISCORD_CLIENT_SECRET`.

---

## Clients & Integrations

### Public REST API

`relais` exposes a Bearer-authenticated REST API under `/api/v1/*` (`/api/v1/transfers`, `/api/v1/relay/status`, `/api/v1/relay/queue`, `/api/v1/relay/integration/{provider}`, `/api/v1/search`, `/api/v1/auth/me`, `/api/v1/tokens`, `/api/v1/admin/*`) suited for `*arr` integrations, browser scripts, and custom clients.

- Interactive Scalar reference: `GET /api/v1/docs` (OpenAPI 3.0.3 spec at `/openapi.yaml`)
- Full endpoint reference and payload schemas: [API.md](API.md)

### Native MCP Server

Connect MCP-compatible AI clients (Claude Desktop, Cursor, Windsurf, VS Code, Antigravity) using a personal API token generated in **API Tokens**:

- **Streamable HTTP:** `POST /api/v1/mcp` (`Authorization: Bearer rls_<token>`)
- **Legacy SSE:** `GET /api/v1/mcp/sse` + `POST /api/v1/mcp/message`
- **Local stdio:** `RELAIS_API_KEY="rls_<token>" ./relais --mcp`

Exposes 14 native tools (`relais_search_media`, `relais_search_tmdb`, `relais_search_anime`, `relais_search_games`, `relais_get_game_downloads`, `relais_add_torrent`, `relais_add_webdl`, `relais_get_history`, `relais_get_queue`, `relais_get_download_files`, `relais_remove_download`, `relais_get_hosters`, `relais_send_ftp`, `relais_send_cloud`).

### Discord Bot (Optional Client)

<details>
<summary>Slash Commands Reference (10 commands)</summary>

| Command | Arguments | Description |
| :--- | :--- | :--- |
| `/add-torrent` | `link` or `file` | Queue a magnet link or `.torrent` attachment and return permanent proxy links. |
| `/add-web-download` | `link` | Queue a supported file-hoster URL for debrid relay. |
| `/list-downloads` | — | List active torrent and web transfers with tabular progress readouts. |
| `/torrent-status` | `id` | Inspect progress, speed, swarm metrics, and proxy links for a specific torrent. |
| `/webdl-status` | `id` | Inspect progress and proxy links for a specific web download. |
| `/hosters` | — | Paginated list of supported file hosters, daily limits, and online status. |
| `/search-hoster` | `name` | Inspect domains, quotas, and max file size for a specific hoster. |
| `/search-media` | `query` | Search movies, TV series, and anime metadata. |
| `/search-torrents` | `query` | Search torrents with cache status and interactive queue buttons. |
| `/dashboard` | — | Send an ephemeral link to the `relais` Web Dashboard. |

</details>

---

## License

Released under the [GNU Affero General Public License v3.0](LICENSE).

**Disclaimer:** `relais` is an independent open-source third-party project and is not affiliated with, endorsed by, or officially connected to TorBox or Discord.

# relais Public REST API

`relais` exposes a Bearer-authenticated REST API (`/api/v1/*`) and a native Model Context Protocol (MCP) server for programmatic transfer orchestration, media discovery, and cloud-to-cloud export.

Interactive OpenAPI documentation (Scalar UI) is served at `/api/v1/docs` (spec at `/openapi.yaml`).

---

## Authentication

Generate a personal API token from the **API TOKENS** tab in the `relais` Web Console and pass it in the `Authorization` header:

```bash
Authorization: Bearer rls_your_token_here
```

All JSON responses follow a consistent envelope:

```json
{
  "success": true,
  "data": {}
}
```

Errors return an appropriate HTTP status code with:

```json
{
  "success": false,
  "error": "Error message"
}
```

---

## Auth & User

| Method | Endpoint | Description |
| :--- | :--- | :--- |
| `GET` | `/api/v1/auth/me` | Retrieve authenticated user profile, avatar, and admin flag. |
| `GET` | `/api/v1/user/profile` | Retrieve total/monthly volume stats, quota, and integration status. |
| `GET` / `POST` | `/api/v1/user/ftp` | Read or update encrypted FTP target credentials. |
| `GET` / `POST` | `/api/v1/user/cloud` | Read or update encrypted cloud provider tokens. |
| `GET` / `POST` | `/api/v1/tokens` | List or generate personal `rls_*` Bearer tokens. |
| `POST` | `/api/v1/tokens/revoke` | Revoke an existing API token (`{"token": "..."}`). |

---

## Transfers

| Method | Endpoint | Body / Query | Description |
| :--- | :--- | :--- | :--- |
| `GET` | `/api/v1/transfers` | — | List transfer history with permanent `/dl/` and `/browse/` links. |
| `GET` | `/api/v1/transfers/progress` | `?tokens=t1,t2` | Poll live download progress, throughput, ETA, and state. |
| `POST` | `/api/v1/transfers/torrent` | `{"link": "magnet:..."}` | Queue a magnet URI or torrent link. |
| `POST` | `/api/v1/transfers/torrent-file` | `multipart/form-data` (`file`) | Upload a `.torrent` file. |
| `POST` | `/api/v1/transfers/webdl` | `{"link": "https://..."}` | Queue a direct hoster download. |
| `POST` | `/api/v1/transfers/rename` | `{"token": "...", "name": "..."}` | Set a custom filename for a transfer. |
| `POST` | `/api/v1/transfers/regenerate` | `{"token": "..."}` | Rotate the proxy token for an existing transfer. |
| `POST` | `/api/v1/transfers/remove` | `{"token": "..."}` | Remove a single transfer. |
| `POST` | `/api/v1/transfers/remove-batch` | `{"tokens": ["..."]}` | Remove multiple transfers in a single batch. |
| `GET` | `/api/v1/transfers/export-data` | `?token=...&type=magnet\|file` | Export magnet URI or `.torrent` file. |

---

## Relay, Queue & Cloud Exports

| Method | Endpoint | Body / Query | Description |
| :--- | :--- | :--- | :--- |
| `GET` | `/api/v1/relay/status` | — | Relay health, active TorBox keys, cache-only mode, and DB engine. |
| `GET` | `/api/v1/relay/speedtest` | `?size=10485760` | Stream raw bytes to benchmark relay throughput. |
| `GET` | `/api/v1/relay/hosters` | — | List supported TorBox file hosters and online status. |
| `GET` | `/api/v1/relay/queue-status` | — | Global TorBox slot capacity, active jobs, and queued count. |
| `GET` | `/api/v1/relay/queue` | — | List queued items. |
| `DELETE` | `/api/v1/relay/queue/{id}` | — | Cancel a queued item. |
| `PATCH` | `/api/v1/relay/queue/{id}/position` | `{"new_position": 0}` | Reposition a queued item. |
| `POST` | `/api/v1/relay/ftp/send` | `{"token": "...", "file_id": 0}` | Stream a completed transfer directly to configured FTP. |
| `POST` | `/api/v1/relay/integration/{provider}` | `{"token": "...", "zip": true}` | Cloud-to-cloud export (`googledrive`, `dropbox`, `onedrive`, `gofile`, `1fichier`, `pixeldrain`). |

---

## Media & Game Discovery

| Method | Endpoint | Query | Description |
| :--- | :--- | :--- | :--- |
| `GET` | `/api/v1/search` | `?type=torrent\|movie\|series&query=...` | Search torrents and cached AIOStreams releases. |
| `GET` | `/api/v1/search/tmdb` | `?type=movie\|tv&query=...` | Search TMDB movie/TV metadata. |
| `GET` | `/api/v1/search/anilist` | `?query=...` | Search AniList anime catalog. |
| `GET` | `/api/v1/search/games` | `?query=...` | Search IGDB games metadata. |
| `GET` | `/api/v1/search/games/downloads` | `?title=...` | Search configured Hydra/repack JSON sources for game downloads. |

---

## Native MCP Server

- **Streamable HTTP:** `POST /api/v1/mcp`
- **Legacy SSE:** `GET /api/v1/mcp/sse` + `POST /api/v1/mcp/message`
- **Local stdio:** `RELAIS_API_KEY="rls_..." ./relais --mcp`

Exposes 14 native tools: `relais_search_media`, `relais_search_tmdb`, `relais_search_anime`, `relais_search_games`, `relais_get_game_downloads`, `relais_add_torrent`, `relais_add_webdl`, `relais_get_history`, `relais_get_queue`, `relais_get_download_files`, `relais_remove_download`, `relais_get_hosters`, `relais_send_ftp`, and `relais_send_cloud`.

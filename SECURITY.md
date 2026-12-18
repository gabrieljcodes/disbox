# Security Policy

## Supported Versions

Security fixes are applied to the `master` branch and the latest release.

| Version / Branch | Supported |
| ---------------- | --------- |
| `master`         | Yes       |
| Older releases   | No        |

## Reporting a Vulnerability

If you discover a security vulnerability in `relais`, **please do not open a public GitHub issue**.

Instead, report it privately via:
- **GitHub Security Advisories:** Use the "Report a vulnerability" button under the **Security** tab of the repository.
- **Direct Contact:** Reach out to the repository maintainers privately with reproduction steps, impact assessment, and (if possible) a suggested fix.

Please allow reasonable time for investigation and remediation before public disclosure.

## Built-in Security Controls

`relais` includes the following application-level protections:
- **OAuth2 CSRF Protection:** Discord OAuth login generates a 32-byte random `state` token stored in a short-lived `HttpOnly`, `SameSite=Lax` cookie (`relais_oauth_state`) and verified with constant-time comparison on callback.
- **Session & Access Control:** `relais_session` cookies are `HttpOnly`, `SameSite=Lax`, marked `Secure` when `RELAIS_BASE_URL` uses `https://`, and expire server-side after 30 days. Access control (`whitelist`/`blacklist`) is re-evaluated on every authenticated HTTP and MCP request as well as Discord commands and component buttons.
- **HTTP Security Headers:** Responses include `X-Content-Type-Options: nosniff`, `X-Frame-Options: SAMEORIGIN`, `Referrer-Policy: strict-origin-when-cross-origin`, `Permissions-Policy`, `Content-Security-Policy` (`frame-ancestors 'self'; base-uri 'self'; form-action 'self'`), and `Strict-Transport-Security` when serving over HTTPS.
- **Authenticated & Rate-Limited Speedtest:** `/api/v1/relay/speedtest` (and legacy `/v1/speedtest`) require authentication and enforce a 5-second per-user cooldown.
- **Credential Encryption at Rest:** Stored FTP and cloud integration credentials are encrypted with AES-256-GCM using `RELAIS_ENCRYPTION_KEY`. Startup fails loudly if a key of invalid length is provided.

## Deployment Hardening Checklist

When self-hosting `relais` behind Cloudflare, Caddy, or Nginx:

1. **Always Use HTTPS:**
   - Set `RELAIS_BASE_URL` to your `https://` origin (e.g., `https://relais.example.com`).
   - Redirect plain HTTP traffic to HTTPS at the reverse proxy/CDN.
2. **Secrets & Access Control:**
   - Never commit `.env` files or expose `RELAIS_BOT_TOKEN`, `RELAIS_DISCORD_CLIENT_SECRET`, `RELAIS_ENCRYPTION_KEY`, or TorBox API keys.
   - Generate `RELAIS_ENCRYPTION_KEY` as a 32-byte secret (e.g., `openssl rand -hex 16`).
   - Configure `RELAIS_ADMIN_USERS` explicitly and enable whitelist/blacklist as needed.
3. **Proxy Mode Trade-off:**
   - Keep `RELAIS_PROXY_MODE=true` (default) whenever possible so download redirects do not expose TorBox API keys in client `Location` headers or logs.
   - Only set `RELAIS_PROXY_MODE=false` if you explicitly accept that trade-off to offload download bandwidth.
4. **Network Isolation:**
   - Do not expose FlareSolverr (`8191`) or database ports publicly; keep them on an internal Docker network.

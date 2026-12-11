# Security Policy

## Supported Versions

Security fixes are applied to the `master` branch and the latest release.

| Version / Branch | Supported |
| ---------------- | --------- |
| `master`         | Yes       |
| Older commits    | No        |

## Reporting a Vulnerability

If you discover a security vulnerability in Disbox, **please do not open a public GitHub issue**.

Instead, report it privately using one of the following channels:
- **GitHub Security Advisories:** Use the "Report a vulnerability" button under the **Security** tab of the repository.
- **Direct Contact:** Reach out to the repository maintainers privately with steps to reproduce, impact assessment, and (if possible) a suggested fix.

Please allow reasonable time for investigation and remediation before public disclosure.

## Built-in Security Controls

Disbox includes the following application-level protections:
- **OAuth2 CSRF Protection:** Discord OAuth login generates a cryptographically random `state` parameter stored in an `HttpOnly`, `SameSite=Lax` cookie and verified in constant time on callback.
- **Session Cookie Hardening:** `disbox_session` cookies are `HttpOnly`, `SameSite=Lax`, and marked `Secure` whenever `PROXY_BASE_URL` uses `https://` or the request arrives over HTTPS (`TLS` or `X-Forwarded-Proto: https`).
- **HTTP Security Headers:** Responses include `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: strict-origin-when-cross-origin`, `Permissions-Policy`, `Content-Security-Policy` (including `frame-ancestors 'none'`), and `Strict-Transport-Security` on HTTPS requests.
- **Authenticated & Rate-Limited Speedtest:** `/v1/speedtest` requires authentication (`disbox_session` or `Bearer` token) and enforces a per-user cooldown to prevent unauthenticated bandwidth amplification.
- **Secret Storage:** TorBox API keys and integration credentials stored in the database are encrypted at rest using `ENCRYPTION_KEY`.

## Deployment Hardening Checklist

When self-hosting Disbox behind Cloudflare, Caddy, or Nginx:

1. **Always Use HTTPS:**
   - Set `PROXY_BASE_URL` to your `https://` origin (e.g., `https://disbox.example.com`).
   - Enable **Always Use HTTPS** at your CDN/reverse proxy so plain HTTP (port 80) redirects to HTTPS.
   - Ensure your reverse proxy forwards `X-Forwarded-Proto: https`.
2. **TLS Configuration:**
   - Set **Minimum TLS Version** to **TLS 1.2** (disable TLS 1.0 and TLS 1.1) and prefer AEAD cipher suites (AES-GCM / ChaCha20-Poly1305) over CBC suites.
3. **Secrets & Access Control:**
   - Never commit `.env` files or expose `DISCORD_CLIENT_SECRET`, `DISCORD_BOT_TOKEN`, `TORBOX_API_KEY`, or `ENCRYPTION_KEY`.
   - Configure `ADMIN_USERS` explicitly and keep the access whitelist enabled for private instances.
4. **API Documentation (`/v1/docs` & `/openapi.yaml`):**
   - API documentation is public by default for developer convenience; if you operate a strictly private instance, you can block `/v1/docs` and `/openapi.yaml` at your reverse proxy or WAF.

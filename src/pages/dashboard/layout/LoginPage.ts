import { icon } from '../../../components/icons';
import { escapeHtml } from '../../../utils/format';

export function renderLoginPage(errorMessage?: string): string {
  const discordIcon = `<svg width="18" height="18" viewBox="0 0 24 24" fill="currentColor" aria-hidden="true"><path d="M20.317 4.37a19.791 19.791 0 0 0-4.885-1.515.074.074 0 0 0-.079.037c-.21.375-.444.864-.608 1.25a18.27 18.27 0 0 0-5.487 0 12.64 12.64 0 0 0-.617-1.25.077.077 0 0 0-.079-.037A19.736 19.736 0 0 0 3.677 4.37a.07.07 0 0 0-.032.027C.533 9.046-.32 13.58.099 18.057a.082.082 0 0 0 .031.057 19.9 19.9 0 0 0 5.993 3.03.078.078 0 0 0 .084-.028c.462-.63.874-1.295 1.226-1.994.021-.041.001-.09-.041-.106a13.107 13.107 0 0 1-1.872-.892.077.077 0 0 1-.008-.128 10.2 10.2 0 0 0 .372-.292.074.074 0 0 1 .077-.01c3.929 1.793 8.18 1.793 12.061 0a.074.074 0 0 1 .078.01c.12.098.246.198.373.292a.077.077 0 0 1-.006.127 12.299 12.299 0 0 1-1.873.894.077.077 0 0 0-.041.107c.36.698.772 1.362 1.225 1.993a.076.076 0 0 0 .084.028 19.839 19.839 0 0 0 6.002-3.03.077.077 0 0 0 .032-.054c.5-5.177-.838-9.674-3.549-13.66a.061.061 0 0 0-.031-.028zM8.02 15.33c-1.183 0-2.157-1.085-2.157-2.419 0-1.333.956-2.419 2.157-2.419 1.21 0 2.176 1.096 2.157 2.42 0 1.333-.956 2.418-2.157 2.418zm7.975 0c-1.183 0-2.157-1.085-2.157-2.419 0-1.333.955-2.419 2.157-2.419 1.21 0 2.176 1.096 2.157 2.42 0 1.333-.946 2.418-2.157 2.418z"/></svg>`;

  let errorBanner = '';
  if (errorMessage) {
    errorBanner = `
      <div class="login-error-alert" role="alert">
        <span style="color: var(--accent-amber); display: flex; align-items: center;">${icon('alertTriangle', 15)}</span>
        <span>${escapeHtml(errorMessage)}</span>
      </div>
    `;
  }

  return `
    <div class="login-page-wrapper">
      <div class="login-card">
        <div class="login-brand-header">
          <div class="login-logo-ring">
            <img src="/logo.svg" width="52" height="52" alt="relais emblem" class="login-logo-img">
          </div>
          <div class="login-kicker mono">SELF-HOSTED TORBOX RELAY</div>
          <h1 class="login-title">relais</h1>
          <p class="login-subtitle">High-performance TorBox relay, Discord bot &amp; media hub</p>
        </div>

        ${errorBanner}

        <div class="login-card-body">
          <p class="login-prompt-text">
            Authenticate with Discord OAuth2 to access active transfers, live throughput telemetry, cloud-to-cloud exports, and API tokens.
          </p>

          <a href="/auth/login" class="btn-discord-login" id="btn-discord-oauth-login">
            ${discordIcon}
            <span>Continue with Discord</span>
          </a>
        </div>

        <div class="login-card-footer">
          <div class="login-security-badge">
            ${icon('shield', 13)}
            <span>OAUTH2 · ROLE &amp; WHITELIST ENFORCED</span>
          </div>
          <p class="login-footer-desc">
            relais v1.0.0 · Go + SQLite · AGPL-3.0
          </p>
        </div>
      </div>
    </div>
  `;
}

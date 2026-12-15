import { icon } from '../../../components/icons';

export function renderHeader(): string {
  return `
    <header class="dash-topbar">
      <div class="topbar-left">
        <a href="/dashboard" class="topbar-brand">
          <img src="/logo.svg" width="26" height="26" alt="relais">
          <span class="topbar-brand-title">relais</span>
        </a>
        <span class="topbar-version-tag" id="topbar-version-tag">dev</span>
      </div>

      <div class="topbar-right">
        <div class="relay-status-chip" id="relay-status-chip" title="TorBox Relay Connection Status">
          <span class="relay-status-dot" id="relay-status-dot"></span>
          <span id="relay-status-text">TorBox Relay OK</span>
        </div>

        <button class="btn-topbar-ghost" id="btn-speedtest" title="Run server speedtest">
          ${icon('activity', 14)}
          <span id="speedtest-label">Speedtest</span>
        </button>

        <!-- Authenticated State -->
        <div id="header-user-section" class="topbar-user-section">
          <button type="button" class="user-pill" id="user-pill" title="View User Settings & Profile">
            <img src="/icon.png" id="user-avatar" class="user-avatar" alt="Avatar">
            <span class="user-name" id="user-name">Loading...</span>
          </button>
          <a href="/auth/logout" class="btn-topbar-icon" title="Logout" aria-label="Logout">
            ${icon('logOut', 14)}
          </a>
        </div>

        <!-- Unauthenticated State -->
        <a href="/auth/login" id="header-login-btn" class="btn btn-primary btn-sm" style="display: none;">
          ${icon('user', 14)}
          <span>Sign In</span>
        </a>
      </div>
    </header>
  `;
}

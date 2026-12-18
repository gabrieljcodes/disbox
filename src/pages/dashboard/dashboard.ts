import { fetchMe, fetchUserProfile, fetchRelayStatus, fetchUserCloud, fetchUserFtp } from '../../api/me';
import { fetchQueueStatus } from '../../api/queue';
import { initAnnouncements } from '../../components/announcements';
import { Modal } from '../../components/modal';
import { toastSuccess, toastError, toastInfo } from '../../components/toast';
import { sendToCloud } from '../../api/integrations';
import { renderDashboardApp } from './DashboardApp';

// Submodules
import { initHistoryTab, loadHistory, getActiveCloudToken } from './tabs/history';
import { initQueueTab, loadQueue } from './tabs/queue';
import { initAddTab } from './tabs/add';
import { initSearchTab } from './tabs/search';
import { initApiTokensTab, loadTokens } from './tabs/api-tokens';
import { initAdminTab } from './tabs/admin';
import { initUserProfileModal } from './modals/user-profile-modal';
import { initTorrentStreamsModal, setDefaultStreamLanguage } from './modals/torrent-streams-modal';
import { initSpeedtestModal } from './modals/speedtest-modal';
import { initAdminUserModal } from './modals/admin-user-modal';
import { initRenameModal } from './modals/rename-modal';
import { initGameDownloadsModal } from './modals/game-downloads-modal';

import { renderLoginPage } from './layout/LoginPage';

const TABS_ORDER = ['history', 'queue', 'add', 'search', 'api', 'admin'];

async function refreshCloudExports() {
  const section = document.getElementById('sidebar-cloud-exports-section');
  const list = document.getElementById('cloud-exports-list');
  if (!section || !list) return;

  const [cloudRes, ftpRes] = await Promise.all([fetchUserCloud(), fetchUserFtp()]);
  const connected: Array<{ label: string; state: string }> = [];

  if (cloudRes.success && cloudRes.data) {
    const c = cloudRes.data;
    if (c.google) connected.push({ label: 'GOOGLE DRIVE', state: 'Connected' });
    if (c.dropbox) connected.push({ label: 'DROPBOX', state: 'Connected' });
    if (c.onedrive) connected.push({ label: 'ONEDRIVE', state: 'Connected' });
    if (c.gofile) connected.push({ label: 'GOFILE', state: 'Connected' });
    if (c.onefichier) connected.push({ label: '1FICHIER', state: 'Connected' });
    if (c.pixeldrain) connected.push({ label: 'PIXELDRAIN', state: 'Connected' });
  }

  if (ftpRes.success && ftpRes.data && ftpRes.data.host && ftpRes.data.username) {
    connected.push({ label: 'FTP', state: 'Active' });
  }

  if (connected.length === 0) {
    section.style.display = 'none';
    list.innerHTML = '';
    return;
  }

  list.innerHTML = connected
    .map(
      (item) => `
      <div class="cloud-export-chip">
        <span class="cloud-dot connected"></span>
        <span class="cloud-name">${item.label}</span>
        <span class="cloud-sep">·</span>
        <span class="cloud-state">${item.state}</span>
      </div>
    `
    )
    .join('');
  section.style.display = 'flex';
}

async function hydrateSidebarTelemetry() {
  // Relay health status
  fetchRelayStatus().then((res) => {
    const chip = document.getElementById('relay-status-chip');
    const dot = document.getElementById('relay-status-dot');
    const text = document.getElementById('relay-status-text');
    const versionTag = document.getElementById('topbar-version-tag');

    if (res.success && res.data) {
      const { ok, version } = res.data;
      if (chip) chip.classList.toggle('degraded', !ok);
      if (dot) dot.classList.toggle('degraded', !ok);
      if (text) text.textContent = ok ? 'TorBox Relay OK' : 'TorBox Keys Missing';
      if (versionTag && version) versionTag.textContent = version;
    }
  });

  // Render only configured cloud / FTP export providers
  refreshCloudExports();

  // Queue metric count
  fetchQueueStatus().then((res) => {
    if (res.success && res.data) {
      const queuedEl = document.getElementById('metric-queued-downloads');
      if (queuedEl) {
        queuedEl.textContent = String(res.data.queued_jobs ?? 0);
      }
    }
  });
}

async function initApp() {
  const app = document.getElementById('app');
  if (!app) return;

  // Check URL error parameter
  const urlParams = new URLSearchParams(window.location.search);
  const errorCode = urlParams.get('error');
  let errorMessage = '';
  if (errorCode === 'access_denied') {
    errorMessage = 'Access Denied: Your Discord account is not on the access whitelist.';
  } else if (errorCode === 'oauth_cancelled') {
    errorMessage = 'Discord authorization was cancelled. Please try signing in again.';
  } else if (errorCode === 'invalid_state' || errorCode === 'oauth_state_mismatch') {
    errorMessage = 'Login verification failed (invalid or expired OAuth state). Please try again.';
  } else if (errorCode === 'oauth_failed') {
    errorMessage = 'Discord OAuth failed to return a valid authorization code. Please try again.';
  } else if (errorCode === 'internal_error') {
    errorMessage = 'Authentication Error: Failed to complete Discord OAuth login.';
  } else if (errorCode === 'session_expired') {
    errorMessage = 'Your session has expired. Please sign in again.';
  } else if (errorCode) {
    errorMessage = 'Authentication failed. Please try signing in again.';
  }

  // Check current session
  const meRes = await fetchMe();
  if (!meRes.success || !meRes.data) {
    app.innerHTML = renderLoginPage(errorMessage);
    return;
  }

  const user = meRes.data;

  // Render Full Dashboard App Shell
  app.innerHTML = renderDashboardApp();

  initAnnouncements('announcements-container');
  hydrateSidebarTelemetry();
  window.addEventListener('relais:exports-updated', () => {
    refreshCloudExports();
  });

  // Load user profile & default stream language
  fetchUserProfile().then((res) => {
    if (res.success && res.data?.search_default_language) {
      setDefaultStreamLanguage(res.data.search_default_language);
    }
  });

  // Modals
  const cloudModal = new Modal('cloud-modal');
  initUserProfileModal();
  initAdminUserModal();
  initTorrentStreamsModal(() => switchTab('history'));
  initGameDownloadsModal(() => switchTab('history'));
  initSpeedtestModal();
  initRenameModal();

  // Tab switching logic
  const tabButtons = document.querySelectorAll<HTMLButtonElement>('.tab-btn[data-tab]');
  tabButtons.forEach((btn) => {
    btn.addEventListener('click', () => {
      const tabName = btn.getAttribute('data-tab');
      if (tabName) switchTab(tabName);
    });
  });

  // Initialize tabs
  initHistoryTab(cloudModal);
  initQueueTab();
  initAddTab(() => switchTab('history'));
  initSearchTab(() => switchTab('history'));
  initApiTokensTab();

  // Setup user in Topbar
  const nameEl = document.getElementById('user-name');
  const avatarEl = document.getElementById('user-avatar') as HTMLImageElement | null;
  const adminBtn = document.getElementById('admin-tab-btn');

  if (nameEl) nameEl.textContent = user.username;
  if (avatarEl && user.avatar_url) avatarEl.src = user.avatar_url;

  if (user.is_admin && adminBtn) {
    adminBtn.style.display = 'inline-flex';
    initAdminTab();
  }

  // Global Keyboard Shortcuts
  window.addEventListener('keydown', (e) => {
    const activeEl = document.activeElement;
    const isEditing =
      activeEl &&
      (activeEl.tagName === 'INPUT' ||
        activeEl.tagName === 'TEXTAREA' ||
        activeEl.tagName === 'SELECT' ||
        (activeEl as HTMLElement).isContentEditable);

    if (isEditing) return;

    if (e.key === '/') {
      const searchInput = document.getElementById('history-search') as HTMLInputElement | null;
      if (searchInput) {
        e.preventDefault();
        switchTab('history');
        searchInput.focus();
      }
      return;
    }

    if (e.key >= '1' && e.key <= '6') {
      const idx = parseInt(e.key, 10) - 1;
      const tabName = TABS_ORDER[idx];
      if (tabName) {
        const btn = document.querySelector<HTMLButtonElement>(`[data-tab="${tabName}"]`);
        if (btn && btn.style.display !== 'none') {
          e.preventDefault();
          switchTab(tabName);
        }
      }
    } else if (e.key === 'r' || e.key === 'R') {
      const activeTabBtn = document.querySelector<HTMLButtonElement>('.tab-btn.active');
      const currentTab = activeTabBtn?.getAttribute('data-tab') || 'history';
      if (currentTab === 'history') {
        e.preventDefault();
        loadHistory(true);
        toastInfo('Refreshing transfers...');
      } else if (currentTab === 'queue') {
        e.preventDefault();
        loadQueue();
        toastInfo('Refreshing queue...');
      } else if (currentTab === 'api') {
        e.preventDefault();
        loadTokens();
        toastInfo('Refreshing tokens...');
      }
    }
  });

  // Cloud Modal Providers in Dashboard
  const zipCheckbox = document.getElementById('cloud-modal-zip') as HTMLInputElement | null;
  const zipWarning = document.getElementById('cloud-zip-warning');
  zipCheckbox?.addEventListener('change', () => {
    if (zipWarning && zipCheckbox) {
      zipWarning.style.display = zipCheckbox.checked ? 'none' : 'flex';
    }
  });

  document.querySelectorAll('#cloud-modal [data-provider]').forEach((btn) => {
    btn.addEventListener('click', async () => {
      const provider = btn.getAttribute('data-provider') || '';
      const token = getActiveCloudToken();
      if (!provider || !token) return;

      const isZip = zipCheckbox ? zipCheckbox.checked : true;

      toastInfo(`Starting cloud export to ${provider}...`);
      cloudModal.close();

      const res = await sendToCloud(provider, token, undefined, isZip);
      if (res.success) {
        toastSuccess(`Export to ${provider} started`);
      } else {
        toastError(res.detail || res.error || `Failed to export to ${provider}`);
      }
    });
  });
}

if (document.readyState === 'loading') {
  document.addEventListener('DOMContentLoaded', initApp);
} else {
  initApp();
}

export function switchTab(tabName: string) {
  const tabButtons = document.querySelectorAll<HTMLButtonElement>('.tab-btn[data-tab]');
  const tabPanels = document.querySelectorAll<HTMLElement>('.tab-panel');

  tabButtons.forEach((btn) => {
    const isActive = btn.getAttribute('data-tab') === tabName;
    btn.classList.toggle('active', isActive);
    btn.setAttribute('aria-selected', isActive ? 'true' : 'false');
  });

  tabPanels.forEach((panel) => {
    const isTarget = panel.id === `panel-${tabName}`;
    panel.classList.toggle('active', isTarget);
  });

  if (tabName === 'history') loadHistory(false);
  else if (tabName === 'queue') loadQueue();
  else if (tabName === 'api') loadTokens();
}

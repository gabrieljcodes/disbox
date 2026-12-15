import {
  fetchHistory,
  fetchProgress,
  removeDownload,
  removeDownloads,
  regenerateDownload,
  exportTorrentMagnet,
} from '../../../api/downloads';
import { sendToFtp } from '../../../api/integrations';
import type { HistoryItem, ProgressMap, CachedProgress } from '../../../types/downloads';
import {
  formatBytes,
  formatRelativeTime,
  formatSpeed,
  formatEta,
  escapeHtml,
  formatZipDownloadFilename,
  isArchiveFilename,
} from '../../../utils/format';
import { copyToClipboard } from '../../../utils/clipboard';
import { toastSuccess, toastError, toastInfo, toastUndo } from '../../../components/toast';
import { icon } from '../../../components/icons';
import { Modal } from '../../../components/modal';
import { SpeedGraph } from '../components/SpeedGraph';
import { openRenameModal, initRenameModal } from '../modals/rename-modal';
import { setCloudZipOptionState } from '../../../utils/cloud-modal';

let historyItems: HistoryItem[] = [];
let selectedTokens = new Set<string>();
let pollTimer: any = null;
let massDeleteModal: Modal | null = null;
let activeCloudToken = '';
let speedGraph: SpeedGraph | null = null;
let currentPage = 1;
const PAGE_SIZE = 12;
const latestProgress = new Map<string, CachedProgress>();
const previouslyActiveTokens = new Set<string>();

export function getActiveCloudToken(): string {
  return activeCloudToken;
}

export function initHistoryTab(cloudModal?: Modal) {
  massDeleteModal = new Modal('mass-delete-modal');

  const searchInput = document.getElementById('history-search') as HTMLInputElement | null;
  const filterStatus = document.getElementById('history-filter-status') as HTMLSelectElement | null;
  const filterType = document.getElementById('history-filter-type') as HTMLSelectElement | null;
  const sortSelect = document.getElementById('history-sort') as HTMLSelectElement | null;
  const btnRefresh = document.getElementById('btn-refresh-history');
  const btnMassDownload = document.getElementById('btn-mass-download');
  const btnMassDelete = document.getElementById('btn-mass-delete');
  const btnConfirmMassDelete = document.getElementById('btn-confirm-mass-delete');

  // Initialize Canvas Speed Graph
  speedGraph = new SpeedGraph('download-speed-canvas');

  initRenameModal((token, newName) => {
    const item = historyItems.find((h) => h.token === token || h.link_token === token);
    if (item) {
      item.name = newName;
      item.custom_name = newName;
    }
    filterAndRender();
  });

  searchInput?.addEventListener('input', () => {
    currentPage = 1;
    filterAndRender();
  });
  filterStatus?.addEventListener('change', () => {
    currentPage = 1;
    filterAndRender();
  });
  filterType?.addEventListener('change', () => {
    currentPage = 1;
    filterAndRender();
  });
  sortSelect?.addEventListener('change', () => {
    currentPage = 1;
    filterAndRender();
  });
  btnRefresh?.addEventListener('click', () => loadHistory(true));

  document.getElementById('history-pagination-bar')?.addEventListener('click', (e) => {
    const btn = (e.target as HTMLElement).closest<HTMLButtonElement>('[data-page]');
    if (!btn || btn.disabled) return;
    const nextPage = parseInt(btn.getAttribute('data-page') || '1', 10);
    if (!isNaN(nextPage) && nextPage >= 1) {
      currentPage = nextPage;
      filterAndRender();
      window.scrollTo({ top: 0, behavior: 'smooth' });
    }
  });

  btnMassDownload?.addEventListener('click', () => {
    if (selectedTokens.size === 0) return;
    const itemsToDownload = historyItems.filter(
      (h) => selectedTokens.has(h.token) || (h.link_token && selectedTokens.has(h.link_token))
    );
    if (itemsToDownload.length === 0) {
      toastError('No downloadable items selected');
      return;
    }

    toastInfo(`Starting batch download of ${itemsToDownload.length} items...`);
    itemsToDownload.forEach((item, index) => {
      setTimeout(() => {
        const a = document.createElement('a');
        a.href = item.download_url;
        a.download = item.custom_name || item.name || 'download';
        a.style.display = 'none';
        document.body.appendChild(a);
        a.click();
        document.body.removeChild(a);
      }, index * 300);
    });
  });

  btnMassDelete?.addEventListener('click', () => {
    if (selectedTokens.size === 0) return;
    const modalCount = document.getElementById('modal-delete-count');
    if (modalCount) modalCount.textContent = selectedTokens.size.toString();
    massDeleteModal?.open();
  });

  btnConfirmMassDelete?.addEventListener('click', async () => {
    const tokensArray = Array.from(selectedTokens);
    massDeleteModal?.close();
    toastInfo(`Deleting ${tokensArray.length} items...`);

    const res = await removeDownloads(tokensArray);
    if (res.success) {
      toastSuccess(`Deleted ${tokensArray.length} downloads`);
      selectedTokens.clear();
      updateBulkActionButtons();
      loadHistory(false);
    } else {
      toastError(res.error || 'Failed to delete downloads');
    }
  });

  // Global click to close dropdown menus
  document.addEventListener('click', (e) => {
    const target = e.target as HTMLElement;
    const isInside = target.closest('.dropdown-container');
    document.querySelectorAll('.dropdown-container.active').forEach((el) => {
      if (el !== isInside) {
        el.classList.remove('active');
      }
    });
  });

  // Global delegation for history item actions
  document.getElementById('history-items-container')?.addEventListener('click', async (e) => {
    const target = (e.target as HTMLElement).closest('[data-hist-action]') as HTMLElement | null;
    if (!target) return;

    const action = target.getAttribute('data-hist-action');
    const token = target.getAttribute('data-token') || '';

    if (action === 'toggle-menu') {
      e.stopPropagation();
      const dropdown = target.closest('.dropdown-container');
      dropdown?.classList.toggle('active');
      return;
    }

    // Close any open dropdown after clicking an action inside it
    const parentDropdown = target.closest('.dropdown-container');
    if (parentDropdown) {
      parentDropdown.classList.remove('active');
    }

    if (action === 'select') {
      const isChecked = (target as HTMLInputElement).checked;
      if (isChecked) {
        selectedTokens.add(token);
      } else {
        selectedTokens.delete(token);
      }
      updateBulkActionButtons();
    } else if (action === 'copy') {
      const url = target.getAttribute('data-url') || '';
      const ok = await copyToClipboard(url);
      if (ok) toastSuccess('Download link copied to clipboard');
      else toastError('Failed to copy link');
    } else if (action === 'copy-zip') {
      const url = target.getAttribute('data-url') || '';
      const ok = await copyToClipboard(url);
      if (ok) toastSuccess('ZIP download link copied to clipboard');
      else toastError('Failed to copy link');
    } else if (action === 'copy-token') {
      const ok = await copyToClipboard(token);
      if (ok) toastSuccess('Download token copied to clipboard');
      else toastError('Failed to copy token');
    } else if (action === 'copy-original') {
      const item = historyItems.find((h) => h.token === token);
      if (!item) return;

      if (item.source_url) {
        const ok = await copyToClipboard(item.source_url);
        if (ok) {
          toastSuccess('Original link copied to clipboard');
          return;
        }
      }
      toastError('No original source link recorded for this download');
    } else if (action === 'export-magnet') {
      const item = historyItems.find((h) => h.token === token);
      if (!item) return;

      // If item already has a cached magnet URL in source_url, copy directly
      if (item.source_url && item.source_url.startsWith('magnet:')) {
        const ok = await copyToClipboard(item.source_url);
        if (ok) toastSuccess('Magnet URL copied to clipboard');
        else toastError('Failed to copy magnet URL');
        return;
      }

      toastInfo('Fetching magnet URL...');
      const res = await exportTorrentMagnet(token);
      if (res.success && res.data) {
        const magnet = typeof res.data === 'string' ? res.data : (res.data as any).data || (res.data as any).magnet;
        if (magnet && typeof magnet === 'string') {
          item.source_url = magnet;
          const ok = await copyToClipboard(magnet);
          if (ok) {
            toastSuccess('Magnet URL copied to clipboard');
            return;
          }
        }
      }
      toastError(res.error || 'No magnet link available for this torrent');
    } else if (action === 'regenerate') {
      toastInfo('Regenerating download link...');
      const res = await regenerateDownload(token);
      if (res.success) {
        toastSuccess('Link regenerated successfully');
        loadHistory(false);
      } else {
        toastError(res.error || 'Failed to regenerate link');
      }
    } else if (action === 'rename') {
      const item = historyItems.find((h) => h.token === token || h.link_token === token);
      if (item) {
        openRenameModal(item.token, item.name, item.original_name);
      }
    } else if (action === 'ftp') {
      toastInfo('Sending to FTP...');
      const res = await sendToFtp(token);
      if (res.success) toastSuccess('Queued for FTP transfer');
      else toastError(res.error || 'Failed to send to FTP');
    } else if (action === 'cloud') {
      activeCloudToken = token;
      const item = historyItems.find((h) => h.token === token || h.link_token === token);
      const targetBanner = document.getElementById('cloud-target-banner');
      const targetName = document.getElementById('cloud-target-name');
      if (targetBanner && targetName && item) {
        targetName.textContent = item.custom_name || item.name;
        targetBanner.style.display = 'flex';
      }
      const isSingleArchive = !!item?.is_single_archive || isArchiveFilename(item?.custom_name || item?.name || '');
      setCloudZipOptionState(isSingleArchive);
      cloudModal?.open();
    } else if (action === 'delete') {
      // Optimistic delete with Undo Toast pattern
      const itemEl = document.getElementById(`hist-${token}`);
      const itemIndex = historyItems.findIndex((h) => h.token === token);
      const deletedItem = itemIndex !== -1 ? historyItems[itemIndex] : null;

      if (!deletedItem) return;

      // Temporarily remove from UI
      historyItems.splice(itemIndex, 1);
      selectedTokens.delete(token);
      updateBulkActionButtons();
      updateMetrics();
      if (itemEl) itemEl.style.display = 'none';

      let isUndone = false;
      toastUndo(
        `Deleted "${deletedItem.name}"`,
        () => {
          isUndone = true;
          historyItems.splice(itemIndex, 0, deletedItem);
          updateMetrics();
          filterAndRender();
        },
        5000
      );

      // Perform actual API deletion after delay if not undone
      setTimeout(async () => {
        if (!isUndone) {
          const res = await removeDownload(token);
          if (!res.success) {
            toastError(res.error || 'Failed to delete download');
            // Revert if failed
            historyItems.splice(itemIndex, 0, deletedItem);
            updateMetrics();
            filterAndRender();
          }
        }
      }, 5200);
    }
  });

  // Start polling once
  startProgressPolling();

  // Load initial history
  loadHistory(true);
}

export async function loadHistory(showSpinner = false) {
  const container = document.getElementById('history-items-container');
  if (!container) return;

  if (showSpinner) {
    container.innerHTML = `
      <div class="empty-state">
        <div class="spinner"></div>
        <p>Loading download history...</p>
      </div>
    `;
  }

  const res = await fetchHistory();
  if (!res.success) {
    if (res.error?.toLowerCase().includes('unauthorized') || (res as any).status === 401) {
      container.innerHTML = `
        <div class="empty-state" style="padding: 48px 16px;">
          <div class="empty-state-icon" style="color: var(--brand-green-light);">${icon('user', 40)}</div>
          <div class="empty-state-title">Sign In Required</div>
          <div class="empty-state-desc" style="max-width: 400px; margin-bottom: 18px;">You are currently logged out. Please sign in with your Discord account to access your downloads and settings.</div>
          <div class="empty-state-actions">
            <a href="/auth/login" class="btn btn-primary btn-md" style="text-decoration: none;">
              <span>Login with Discord</span>
            </a>
          </div>
        </div>
      `;
      return;
    }

    container.innerHTML = `
      <div class="empty-state">
        <div class="empty-state-icon" style="color: var(--status-danger);">${icon('alertTriangle', 36)}</div>
        <div class="empty-state-title">Failed to Load History</div>
        <div class="empty-state-desc">${escapeHtml(res.error || 'Unknown error occurred while fetching history.')}</div>
        <div class="empty-state-actions">
          <button class="btn btn-secondary btn-sm" id="btn-retry-history">
            ${icon('refresh', 13)}
            <span>Retry</span>
          </button>
        </div>
      </div>
    `;
    document.getElementById('btn-retry-history')?.addEventListener('click', () => loadHistory(true));
    return;
  }

  historyItems = res.data || [];
  updateMetrics();
  filterAndRender();
}

function classifyTransferState(item: HistoryItem, prog?: CachedProgress) {
  const rawProg = prog?.progress != null ? prog.progress : (prog as any)?.Progress;
  let pct = 0;
  if (rawProg != null) {
    pct = rawProg <= 1 && rawProg > 0 ? Math.round(rawProg * 100) : Math.round(rawProg);
  }
  const downloadState = (prog?.download_state || (prog as any)?.DownloadState || '').toLowerCase();
  const isError =
    downloadState.includes('error') ||
    downloadState.includes('fail') ||
    downloadState.includes('stalled') ||
    downloadState.includes('expired') ||
    downloadState.includes('dead');

  const isCompleted =
    !isError &&
    (pct >= 100 ||
      downloadState === 'completed' ||
      downloadState === 'finished' ||
      downloadState === 'cached' ||
      downloadState === 'seeding' ||
      downloadState === 'downloaded' ||
      (prog == null && item.size > 0));

  const isActive = !isError && !isCompleted && (pct > 0 || (downloadState !== '' && downloadState !== 'none'));
  const isCached = downloadState === 'cached' || downloadState === 'completed' || downloadState === 'finished' || downloadState === 'downloaded' || isCompleted;

  return { pct, downloadState, isError, isCompleted, isActive, isCached };
}

function updateMetrics() {
  const total = historyItems.length;
  let active = 0;
  let completed = 0;
  let cachedCount = 0;
  let totalBytes = 0;

  historyItems.forEach((h) => {
    const prog = latestProgress.get(h.token);
    const { isActive, isCompleted, isCached } = classifyTransferState(h, prog);

    if (isActive || (!h.size && !isCompleted)) {
      active++;
    } else {
      completed++;
    }
    if (isCached) cachedCount++;
    totalBytes += h.size || 0;
  });

  const metricActive = document.getElementById('metric-active-downloads');
  const metricCompleted = document.getElementById('metric-completed');
  const metricBandwidth = document.getElementById('metric-bandwidth');
  const metricCacheRate = document.getElementById('metric-cache-rate');

  if (metricActive) metricActive.textContent = active.toString();
  if (metricCompleted) metricCompleted.textContent = completed.toString();
  if (metricBandwidth) metricBandwidth.textContent = formatBytes(totalBytes);
  if (metricCacheRate) {
    metricCacheRate.textContent = total > 0 ? `${Math.round((cachedCount / total) * 100)}%` : '—';
  }
}

function updateBulkActionButtons() {
  const bulkGroup = document.getElementById('bulk-actions-group');
  const countDelete = document.getElementById('mass-delete-count');
  const countDownload = document.getElementById('mass-download-count');

  if (selectedTokens.size > 0) {
    if (bulkGroup) bulkGroup.style.display = 'inline-flex';
    if (countDelete) countDelete.textContent = `Delete Selected (${selectedTokens.size})`;
    if (countDownload) countDownload.textContent = `Download Selected (${selectedTokens.size})`;
  } else {
    if (bulkGroup) bulkGroup.style.display = 'none';
  }
}

function filterAndRender() {
  const container = document.getElementById('history-items-container');
  if (!container) return;

  renderHistoryItems(container, historyItems);
}

function renderPagination(totalItems: number, totalPages: number, startIdx: number, endIdx: number) {
  const bar = document.getElementById('history-pagination-bar');
  if (!bar) return;

  if (totalItems === 0) {
    bar.style.display = 'none';
    return;
  }

  bar.style.display = 'flex';
  const pages: Array<number | '...'> = [];
  if (totalPages <= 7) {
    for (let i = 1; i <= totalPages; i++) pages.push(i);
  } else {
    pages.push(1);
    if (currentPage > 3) pages.push('...');
    const start = Math.max(2, currentPage - 1);
    const end = Math.min(totalPages - 1, currentPage + 1);
    for (let i = start; i <= end; i++) pages.push(i);
    if (currentPage < totalPages - 2) pages.push('...');
    pages.push(totalPages);
  }

  bar.innerHTML = `
    <div class="pagination-summary mono">
      Showing ${startIdx + 1}–${endIdx} of ${totalItems} transfers · Page ${currentPage} of ${totalPages}
    </div>
    <div class="pagination-controls">
      <button type="button" class="page-btn" data-page="${currentPage - 1}" ${currentPage <= 1 ? 'disabled' : ''} aria-label="Previous page">&lsaquo;</button>
      ${pages
        .map((p) =>
          p === '...'
            ? `<span class="page-ellipsis mono">...</span>`
            : `<button type="button" class="page-btn mono ${p === currentPage ? 'active' : ''}" data-page="${p}">${p}</button>`
        )
        .join('')}
      <button type="button" class="page-btn" data-page="${currentPage + 1}" ${currentPage >= totalPages ? 'disabled' : ''} aria-label="Next page">&rsaquo;</button>
    </div>
  `;
}

function renderHistoryItems(container: HTMLElement, items: HistoryItem[]) {
  if (items.length === 0) {
    renderPagination(0, 1, 0, 0);
    container.innerHTML = `
      <div class="empty-state">
        <div class="empty-state-icon">${icon('download', 36)}</div>
        <div class="empty-state-title">No Transfers Yet</div>
        <div class="empty-state-desc">Add a magnet link, .torrent file, or supported hoster URL to begin relaying.</div>
      </div>
    `;
    return;
  }

  const query = (document.getElementById('history-search') as HTMLInputElement)?.value.toLowerCase().trim() || '';
  const filterStatus = (document.getElementById('history-filter-status') as HTMLSelectElement)?.value || 'all';
  const filterType = (document.getElementById('history-filter-type') as HTMLSelectElement)?.value || 'all';
  const sortBy = (document.getElementById('history-sort') as HTMLSelectElement)?.value || 'newest';

  const filtered = items.filter((item) => {
    if (
      query &&
      !item.name.toLowerCase().includes(query) &&
      !item.token.toLowerCase().includes(query) &&
      !(item.source_url || '').toLowerCase().includes(query)
    ) {
      return false;
    }
    if (filterType !== 'all' && item.type !== filterType) return false;

    const prog = latestProgress.get(item.token);
    const { isActive, isCompleted, isError } = classifyTransferState(item, prog);

    if (filterStatus === 'active' && !isActive && (item.size > 0 || isCompleted)) return false;
    if (filterStatus === 'completed' && (!isCompleted || isActive || isError)) return false;
    if (filterStatus === 'error' && !isError) return false;
    return true;
  });

  filtered.sort((a, b) => {
    if (sortBy === 'newest') return new Date(b.created_at).getTime() - new Date(a.created_at).getTime();
    if (sortBy === 'oldest') return new Date(a.created_at).getTime() - new Date(b.created_at).getTime();
    if (sortBy === 'largest') return (b.size || 0) - (a.size || 0);
    if (sortBy === 'smallest') return (a.size || 0) - (b.size || 0);
    return 0;
  });

  if (filtered.length === 0) {
    renderPagination(0, 1, 0, 0);
    container.innerHTML = `
      <div class="empty-state">
        <div class="empty-state-icon">${icon('search', 36)}</div>
        <div class="empty-state-title">No Matching Transfers</div>
        <div class="empty-state-desc">Adjust your search query or status filters.</div>
      </div>
    `;
    return;
  }

  const totalPages = Math.max(1, Math.ceil(filtered.length / PAGE_SIZE));
  if (currentPage > totalPages) currentPage = totalPages;
  const startIdx = (currentPage - 1) * PAGE_SIZE;
  const endIdx = Math.min(filtered.length, startIdx + PAGE_SIZE);
  const pageItems = filtered.slice(startIdx, endIdx);

  renderPagination(filtered.length, totalPages, startIdx, endIdx);

  // Contact Sheet Transfer Cards (Swiss Brutalist, opaque #111114, zero floating badge clutter)
  container.innerHTML = pageItems
    .map((item) => {
      const isSelected = selectedTokens.has(item.token);
      const isTorrent = item.type === 'torrent';
      const typeLabel = isTorrent ? 'TORRENT' : 'WEB DL';
      const typeIcon = isTorrent ? 'file' : 'globe';
      const sizeStr = item.size ? formatBytes(item.size) : '—';

      const prog = latestProgress.get(item.token);
      const { pct, isError, isCompleted, isActive, isCached } = classifyTransferState(item, prog);
      const showActive = isActive || (!item.size && !isCompleted && !isError && prog != null);

      const speedVal = prog?.download_speed || (prog as any)?.DownloadSpeed || 0;
      const speedStr = speedVal > 0 ? formatSpeed(speedVal) : '0 B/s';
      const etaVal = prog?.eta || (prog as any)?.ETA || 0;
      const etaStr = etaVal > 0 ? formatEta(etaVal) : '—';
      const rawStateLabel = (prog?.download_state || (showActive ? 'DOWNLOADING' : 'READY TO EXPORT')).toUpperCase();

      const totalBytes = prog?.total_bytes || item.size || 0;
      const downloadedBytes = totalBytes > 0 ? Math.round((totalBytes * pct) / 100) : 0;

      const isAlreadyArchive = /\.(zip|rar|7z|tar|gz|bz2|xz)$/i.test(item.name || item.original_name || '');
      const isProgArchive = prog?.is_archive === true;
      const shouldShowZip = !isAlreadyArchive && !isProgArchive && item.show_zip === true;

      let metaLine = '';
      if (isError) {
        metaLine = `${typeLabel} · <span class="meta-status-amber">▲ FAILED (${escapeHtml(rawStateLabel)})</span> · ${sizeStr} · Added ${formatRelativeTime(item.created_at)}`;
      } else if (showActive) {
        metaLine = `${typeLabel}${isCached ? ' · CACHED' : ''} · <span class="meta-status-emerald">${escapeHtml(rawStateLabel)}</span> · ${speedStr} · ETA ${etaStr}`;
      } else {
        metaLine = `${typeLabel} · CACHED · <span class="meta-status-emerald">● READY TO EXPORT</span> · ${sizeStr} · Added ${formatRelativeTime(item.created_at)}`;
      }

      const rightProgressReadout = showActive
        ? `${pct}% · ${formatBytes(downloadedBytes)} / ${formatBytes(totalBytes)}`
        : '';

      const barFillClass = isError ? 'error' : 'emerald';
      const barWidth = isError ? Math.max(12, pct || 15) : showActive ? Math.max(2, pct) : 100;

      return `
      <article class="torbox-card ${isError ? 'is-error' : ''}" id="hist-${item.token}" data-token="${item.token}">
        <div class="contact-card-row">
          <div class="contact-card-check">
            <input type="checkbox" class="history-item-checkbox" data-hist-action="select" data-token="${item.token}" ${isSelected ? 'checked' : ''} aria-label="Select ${escapeHtml(item.name)}">
          </div>

          <div class="history-item-icon-box ${isTorrent ? 'icon-torrent' : 'icon-webdl'}">
            ${icon(typeIcon, 16)}
          </div>

          <div class="contact-card-body">
            <div class="contact-card-head">
              <a href="${item.browse_url}" class="torbox-card-title" id="torbox-title-${item.token}" title="${escapeHtml(item.name)}">${escapeHtml(item.name)}</a>
              <span class="contact-card-progress-readout mono" id="prog-readout-${item.token}">${rightProgressReadout}</span>
            </div>

            <div class="contact-card-meta mono" id="torbox-meta-${item.token}">
              ${metaLine}
            </div>

            <div class="relais-progress-track" id="prog-track-${item.token}">
              <div class="relais-progress-fill ${barFillClass}" id="prog-fill-${item.token}" style="width: ${barWidth}%;"></div>
            </div>
          </div>

          <div class="torbox-card-actions">
            ${
              !isError
                ? `<a href="${item.download_url}" class="btn-card-action" title="Direct Download" aria-label="Direct Download" download="${escapeHtml(item.custom_name || item.name)}">${icon('download', 14)}</a>`
                : ''
            }
            <button type="button" class="btn-card-action" data-hist-action="cloud" data-token="${item.token}" title="Export to Cloud" aria-label="Export to Cloud">
              ${icon('cloud', 14)}
            </button>
            <button type="button" class="btn-card-action" data-hist-action="copy" data-url="${item.download_url}" title="Copy Download Link" aria-label="Copy Download Link">
              ${icon('copy', 14)}
            </button>
            <div class="dropdown-container">
              <button type="button" class="btn-card-action" data-hist-action="toggle-menu" title="More Actions" aria-label="More Actions">
                ${icon('moreVertical', 14)}
              </button>
              <div class="dropdown-menu">
                <a href="${item.browse_url}" class="dropdown-item" title="Browse Files">
                  ${icon('folder', 14)}
                  <span>Browse Files</span>
                </a>
                <a href="${item.download_url}" class="dropdown-item" download="${escapeHtml(item.custom_name || item.name)}" title="Download Direct File">
                  ${icon('download', 14)}
                  <span>Download Direct File</span>
                </a>
                ${shouldShowZip ? `
                <a href="${item.zip_url || `${item.download_url}?zip=true`}" class="dropdown-item" download="${escapeHtml(formatZipDownloadFilename(item.custom_name || item.name))}" title="Download as ZIP">
                  ${icon('archive', 14)}
                  <span>Download as ZIP (.zip)</span>
                </a>
                <button type="button" class="dropdown-item" data-hist-action="copy-zip" data-url="${item.zip_url || `${item.download_url}?zip=true`}">
                  ${icon('copy', 14)}
                  <span>Copy ZIP Link</span>
                </button>
                ` : ''}
                <button type="button" class="dropdown-item" data-hist-action="rename" data-token="${item.token}">
                  ${icon('pencil', 14)}
                  <span>Rename Transfer</span>
                </button>
                ${isTorrent ? `
                <button type="button" class="dropdown-item" data-hist-action="export-magnet" data-token="${item.token}">
                  ${icon('magnet', 14)}
                  <span>Copy Magnet URL</span>
                </button>
                <a href="/api/v1/transfers/export-data?token=${encodeURIComponent(item.token)}&type=file" class="dropdown-item" download title="Export .torrent File">
                  ${icon('file', 14)}
                  <span>Export .torrent File</span>
                </a>
                ` : `
                <button type="button" class="dropdown-item" data-hist-action="copy-original" data-token="${item.token}">
                  ${icon('link', 14)}
                  <span>Copy Original Link</span>
                </button>
                `}
                <button type="button" class="dropdown-item" data-hist-action="copy-token" data-token="${item.token}">
                  ${icon('key', 14)}
                  <span>Copy Transfer Token</span>
                </button>
                <button type="button" class="dropdown-item" data-hist-action="regenerate" data-token="${item.token}">
                  ${icon('refresh', 14)}
                  <span>Regenerate Link</span>
                </button>
                <button type="button" class="dropdown-item" data-hist-action="ftp" data-token="${item.token}">
                  ${icon('server', 14)}
                  <span>Send to FTP</span>
                </button>
                <button type="button" class="dropdown-item" data-hist-action="cloud" data-token="${item.token}">
                  ${icon('cloud', 14)}
                  <span>Export to Cloud</span>
                </button>
                ${
                  isError
                    ? `<button type="button" class="dropdown-item" data-hist-action="delete" data-token="${item.token}" style="color: var(--status-danger);">${icon('trash', 14)}<span>Delete Transfer</span></button>`
                    : ''
                }
              </div>
            </div>
            ${
              isError
                ? `<button type="button" class="btn-card-action is-amber" data-hist-action="regenerate" data-token="${item.token}" title="Retry Transfer" aria-label="Retry Transfer">${icon('refresh', 14)}</button>`
                : `<button type="button" class="btn-card-action is-danger" data-hist-action="delete" data-token="${item.token}" title="Delete Transfer" aria-label="Delete Transfer">${icon('trash', 14)}</button>`
            }
          </div>
        </div>
      </article>
    `;
    })
    .join('');
}

function startProgressPolling() {
  if (pollTimer) return;

  pollTimer = setInterval(async () => {
    if (historyItems.length === 0) return;

    const tokens = historyItems.slice(0, 30).map((h) => h.token);
    const res = await fetchProgress(tokens);
    if (!res.success || !res.data) return;

    const data: ProgressMap = res.data;
    let activeCount = 0;
    let totalSpeed = 0;
    let newlyCompleted = false;

    Object.entries(data).forEach(([token, prog]: [string, CachedProgress]) => {
      latestProgress.set(token, prog);

      const item = historyItems.find((h) => h.token === token);
      if (!item) return;

      const fill = document.getElementById(`prog-fill-${token}`);
      const readoutEl = document.getElementById(`prog-readout-${token}`);
      const metaEl = document.getElementById(`torbox-meta-${token}`);
      const titleEl = document.getElementById(`torbox-title-${token}`);

      const { pct, isError, isActive, isCached } = classifyTransferState(item, prog);
      const downloadSpeed = prog.download_speed != null ? prog.download_speed : (prog as any).DownloadSpeed || 0;
      const eta = prog.eta != null ? prog.eta : (prog as any).ETA || 0;
      const typeLabel = item.type === 'torrent' ? 'TORRENT' : 'WEB DL';
      const totalBytes = prog.total_bytes || item.size || 0;
      const sizeStr = totalBytes ? formatBytes(totalBytes) : '—';

      if (isActive) {
        activeCount++;
        totalSpeed += downloadSpeed;
        previouslyActiveTokens.add(token);

        const stateText = (prog.download_state || 'DOWNLOADING').toUpperCase();
        const speedStr = formatSpeed(downloadSpeed);
        const etaStr = eta > 0 ? formatEta(eta) : '—';
        const downloadedBytes = totalBytes > 0 ? Math.round((totalBytes * pct) / 100) : 0;

        if (fill) {
          fill.className = 'relais-progress-fill emerald';
          fill.style.width = `${Math.max(2, pct)}%`;
        }
        if (readoutEl) {
          readoutEl.textContent = `${pct}% · ${formatBytes(downloadedBytes)} / ${formatBytes(totalBytes)}`;
        }
        if (metaEl) {
          metaEl.innerHTML = `${typeLabel}${isCached ? ' · CACHED' : ''} · <span class="meta-status-emerald">${escapeHtml(stateText)}</span> · ${speedStr} · ETA ${etaStr}`;
        }
      } else if (isError) {
        const stateText = (prog.download_state || 'ERROR').toUpperCase();
        if (fill) {
          fill.className = 'relais-progress-fill error';
          fill.style.width = `${Math.max(12, pct || 15)}%`;
        }
        if (readoutEl) readoutEl.textContent = '';
        if (metaEl) {
          metaEl.innerHTML = `${typeLabel} · <span class="meta-status-amber">▲ FAILED (${escapeHtml(stateText)})</span> · ${sizeStr} · Added ${formatRelativeTime(item.created_at)}`;
        }
      } else {
        if (fill) {
          fill.className = 'relais-progress-fill emerald';
          fill.style.width = '100%';
        }
        if (readoutEl) readoutEl.textContent = '';
        if (metaEl) {
          metaEl.innerHTML = `${typeLabel} · CACHED · <span class="meta-status-emerald">● READY TO EXPORT</span> · ${sizeStr} · Added ${formatRelativeTime(item.created_at)}`;
        }

        if (previouslyActiveTokens.has(token)) {
          previouslyActiveTokens.delete(token);
          newlyCompleted = true;
        }
      }

      if (prog.name && titleEl && (titleEl.textContent === 'Web Download' || titleEl.textContent === 'Torrent')) {
        titleEl.textContent = prog.name;
        titleEl.setAttribute('title', prog.name);
      }
    });

    if (speedGraph) {
      speedGraph.addSpeed(totalSpeed);
      const peakEl = document.getElementById('graph-peak-speed');
      if (peakEl) peakEl.textContent = formatSpeed(speedGraph.getPeakSpeed());
    }
    const graphLiveSpeed = document.getElementById('graph-live-speed');
    if (graphLiveSpeed) {
      graphLiveSpeed.textContent = formatSpeed(totalSpeed);
    }

    const activeMetricEl = document.getElementById('metric-active-downloads');
    if (activeMetricEl) activeMetricEl.textContent = activeCount.toString();

    if (newlyCompleted) {
      fetchHistory().then((res) => {
        if (res.success && res.data) {
          historyItems = res.data;
          updateMetrics();
        }
      });
    }
  }, 2500);
}

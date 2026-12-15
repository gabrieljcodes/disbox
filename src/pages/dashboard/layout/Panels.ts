import { icon } from '../../../components/icons';
import { buildLanguageSelectOptions } from '../../../utils/languages';

export function renderPanels(): string {
  return `
    <!-- ═══ TAB 1: DOWNLOADS (3-Zone Gravure & Relay Console) ═══ -->
    <div class="tab-panel active" id="panel-history">
      <div class="dashboard-layout-2col">
        <!-- ── Zone 2: Left Telemetry Column (~248px) ── -->
        <aside class="dashboard-sidebar-panel" aria-label="Relay telemetry">
          <div class="sidebar-section">
            <div class="sidebar-section-label">THROUGHPUT</div>
            <div class="speed-graph-canvas-wrap">
              <canvas id="download-speed-canvas" width="212" height="88"></canvas>
            </div>
            <div class="throughput-readout mono" id="graph-live-speed">0 B/s</div>
            <div class="throughput-sub mono">
              <span>PEAK: <span id="graph-peak-speed">0 B/s</span></span>
              <span class="meta-sep">·</span>
              <span>CACHE SPEED</span>
            </div>
          </div>

          <div class="sidebar-section">
            <div class="sidebar-section-label">METRICS</div>
            <div class="sidebar-metrics-grid">
              <div class="sidebar-metric-box">
                <span class="sidebar-metric-label"><span class="metric-dot-emerald"></span>ACTIVE</span>
                <span class="sidebar-metric-val" id="metric-active-downloads">0</span>
              </div>
              <div class="sidebar-metric-box">
                <span class="sidebar-metric-label">QUEUED</span>
                <span class="sidebar-metric-val" id="metric-queued-downloads">0</span>
              </div>
              <div class="sidebar-metric-box">
                <span class="sidebar-metric-label">COMPLETED</span>
                <span class="sidebar-metric-val" id="metric-completed">0</span>
              </div>
              <div class="sidebar-metric-box">
                <span class="sidebar-metric-label">TOTAL TRAFFIC</span>
                <span class="sidebar-metric-val" id="metric-bandwidth">0 B</span>
              </div>
              <div class="sidebar-metric-box sidebar-metric-wide">
                <span class="sidebar-metric-label">CACHE HIT RATE</span>
                <span class="sidebar-metric-val" id="metric-cache-rate">—</span>
              </div>
            </div>
          </div>

          <div class="sidebar-section" id="sidebar-cloud-exports-section" style="display: none;">
            <div class="sidebar-section-label">CLOUD EXPORTS</div>
            <div class="cloud-exports-list" id="cloud-exports-list"></div>
          </div>
        </aside>

        <!-- ── Zone 3: Central Transfers Contact Sheet ── -->
        <section class="dashboard-main-panel" aria-label="Transfers list">
          <!-- Toolbar -->
          <div class="toolbar relais-toolbar">
            <div class="toolbar-search">
              <span class="search-icon">
                ${icon('search', 14)}
              </span>
              <input type="text" id="history-search" class="input" placeholder="Search transfers by name, magnet, or hash..." aria-label="Search transfers">
              <kbd class="search-kbd" title="Press / to focus search">/</kbd>
            </div>

            <div class="toolbar-controls">
              <select class="select" id="history-filter-status" aria-label="Filter by status">
                <option value="all">Status: All</option>
                <option value="active">Status: Active</option>
                <option value="completed">Status: Ready</option>
                <option value="error">Status: Failed</option>
              </select>

              <select class="select" id="history-filter-type" aria-label="Filter by type">
                <option value="all">Type: All</option>
                <option value="torrent">Type: Torrent</option>
                <option value="webdl">Type: Web DL</option>
              </select>

              <select class="select" id="history-sort" aria-label="Sort transfers">
                <option value="newest">Sort: Newest First</option>
                <option value="oldest">Sort: Oldest First</option>
                <option value="largest">Sort: Largest First</option>
                <option value="smallest">Sort: Smallest First</option>
              </select>

              <button class="btn btn-secondary btn-icon btn-sm" id="btn-refresh-history" title="Refresh transfers (R)" aria-label="Refresh transfers">
                ${icon('refresh', 14)}
              </button>
            </div>

            <div class="bulk-actions-group" id="bulk-actions-group" style="display: none;">
              <button class="btn btn-primary btn-sm" id="btn-mass-download" aria-label="Download selected">
                ${icon('download', 14)}
                <span id="mass-download-count">Download Selected</span>
              </button>

              <button class="btn btn-danger btn-sm" id="btn-mass-delete" aria-label="Delete selected downloads">
                ${icon('trash', 14)}
                <span id="mass-delete-count">Delete Selected</span>
              </button>
            </div>
          </div>

          <!-- Contact Sheet Transfers Container -->
          <div class="torbox-downloads-list" id="history-items-container">
            <div class="empty-state">
              <div class="spinner"></div>
              <p>Loading transfers...</p>
            </div>
          </div>

          <!-- Pagination Footer -->
          <div class="relais-pagination-bar" id="history-pagination-bar" style="display: none;"></div>
        </section>
      </div>
    </div>

    <!-- ═══ TAB 2: QUEUE ═══ -->
    <div class="tab-panel relais-subpanel" id="panel-queue">
      <div class="card mb-lg">
        <div class="section-header between" style="margin-bottom: 0;">
          <div class="section-title-group">
            <h2 class="card-title">Download Workers Queue</h2>
            <p class="card-subtitle">Manage prioritized downloads scheduled for execution.</p>
          </div>
          <div style="display: flex; gap: 12px; font-family: var(--font-mono); font-size: 13px;">
            <span class="badge badge-blue" id="queue-workers-count">Active Workers: 0</span>
            <span class="badge badge-amber" id="queue-pending-count">Queued: 0</span>
          </div>
        </div>
      </div>

      <div class="history-items-list" id="queue-items-container">
        <div class="empty-state">
          <div class="spinner"></div>
          <p>Loading queue status...</p>
        </div>
      </div>
    </div>

    <!-- ═══ TAB 3: ADD DOWNLOAD ═══ -->
    <div class="tab-panel relais-subpanel" id="panel-add">
      <div class="form-max-w">
        <!-- Unified Add Download Card -->
        <div class="card">
          <div class="section-header" style="display: flex; justify-content: space-between; align-items: flex-start; margin-bottom: 14px;">
            <div style="display: flex; align-items: center; gap: 12px;">
              <span class="section-icon-green" id="add-card-icon">${icon('plus', 20)}</span>
              <div class="section-title-group">
                <h2 class="section-title">Add Download</h2>
                <p class="section-desc">Paste a magnet link, infohash, or direct web/hoster download URL</p>
              </div>
            </div>
            <div id="add-type-indicator" class="type-indicator-badge unknown">
              <span>Paste link to detect</span>
            </div>
          </div>

          <div class="input-group mb-md">
            <textarea
              id="input-link"
              class="input"
              rows="4"
              placeholder="Paste magnet:?xt=urn:btih:..., 40-character torrent hash, or direct https:// link&#10;Multiple links supported (one per line)"
              style="resize: vertical; font-family: var(--font-mono); font-size: 13px; line-height: 1.5;"
              aria-label="Download Link, Magnet URI, Hash, or Hoster URL"
            ></textarea>
          </div>

          <button class="btn btn-primary btn-lg w-full" id="btn-submit-link">
            ${icon('plus', 16)}
            <span id="btn-submit-link-text">Add Download</span>
          </button>
        </div>

        <!-- Card: Upload .torrent File -->
        <div class="card">
          <div class="section-header">
            <span class="section-icon-blue">${icon('upload', 20)}</span>
            <div class="section-title-group">
              <h2 class="section-title">Upload .torrent File</h2>
              <p class="section-desc">Drag and drop or browse a local .torrent file</p>
            </div>
          </div>
          <div id="torrent-dropzone" class="dropzone-container" tabindex="0" role="button" aria-label="Click or drag .torrent file here">
            <input type="file" id="torrent-file-input" accept=".torrent" style="display: none;" aria-label="Choose .torrent file">
            <div class="dropzone-icon">${icon('upload', 36)}</div>
            <div class="dropzone-title" id="dropzone-label">Click or drag .torrent file here</div>
            <p class="dropzone-subtitle">Max file size 25MB</p>
          </div>
          <button class="btn btn-primary btn-lg w-full mt-md" id="btn-submit-torrent-file" disabled>
            <span>Upload & Start Download</span>
          </button>
        </div>
      </div>
    </div>

    <!-- ═══ TAB 4: SEARCH ═══ -->
    <div class="tab-panel relais-subpanel" id="panel-search">
      <div class="toolbar mb-lg">
        <select class="select" id="search-category" style="width: 180px;" aria-label="Search category">
          <option value="torrent">Torrents</option>
          <option value="movie">Movies (TMDB)</option>
          <option value="tv">TV Shows (TMDB)</option>
          <option value="anime">Anime (AniList)</option>
          <option value="games">Games (IGDB)</option>
        </select>
        <div class="toolbar-search">
          <span class="search-icon">
            ${icon('search', 16)}
          </span>
          <input type="text" id="search-query-input" class="input" placeholder="Search by title, anime or release name..." aria-label="Search query">
        </div>
        <button class="btn btn-primary" id="btn-trigger-search">
          <span>Search</span>
        </button>
      </div>

      <!-- Search Results Area -->
      <div id="search-results-container">
        <div class="empty-state">
          <div class="empty-state-icon">${icon('search', 36)}</div>
          <div class="empty-state-title">Search Torrents, Movies & Anime</div>
          <div class="empty-state-desc">Enter a query to discover media and streamable torrents.</div>
        </div>
      </div>
    </div>

    <!-- ═══ TAB 5: API TOKENS ═══ -->
    <div class="tab-panel relais-subpanel" id="panel-api">
      <div class="api-header-card mb-lg">
        <div class="section-header between" style="margin-bottom: 0;">
          <div class="api-header-left">
            <div class="token-header-badge">
              ${icon('key', 20)}
            </div>
            <div>
              <div style="display: flex; align-items: center;">
                <h2 class="card-title" style="margin: 0;">Personal API Tokens</h2>
                <span class="token-count-pill" id="token-count-badge">0 tokens</span>
              </div>
              <p class="card-subtitle" style="margin-top: 4px;">Generate API keys to authenticate with relais programmatically.</p>
            </div>
          </div>
          <div class="api-header-actions">
            <a href="/api/v1/docs" target="_blank" rel="noopener" class="btn btn-secondary btn-sm" title="Explore Interactive API Docs">
              ${icon('code', 14)}
              <span>API Reference</span>
            </a>
            <button class="btn btn-primary btn-sm" id="btn-open-create-token">
              ${icon('plus', 14)}
              <span>Create Token</span>
            </button>
          </div>
        </div>
      </div>

      <!-- Token Creation Drawer -->
      <div id="create-token-card" class="api-create-card mb-lg" style="display: none;">
        <div class="section-header between" style="margin-bottom: 12px;">
          <div style="display: flex; align-items: center; gap: 8px;">
            ${icon('key', 16, 'var(--brand-green)')}
            <h3 class="section-title" style="margin: 0; font-size: 14px;">Generate New API Token</h3>
          </div>
          <button class="btn btn-secondary btn-icon btn-sm" id="btn-close-create-token" aria-label="Close form">
            ${icon('x', 14)}
          </button>
        </div>
        <p style="font-size: 12px; color: var(--text-secondary); margin-bottom: 14px;">
          Give your token a descriptive label (e.g. <code>CLI Desktop</code>, <code>Home Assistant</code>, <code>Extension</code>) to easily manage access.
        </p>
        <div class="form-row">
          <input type="text" id="new-token-name" class="input" style="flex: 1; min-width: 220px;" placeholder="Token label (e.g. My Laptop CLI)" aria-label="New token name">
          <button class="btn btn-solid btn-sm" id="btn-confirm-create-token">
            ${icon('check', 14)}
            <span>Generate Key</span>
          </button>
          <button class="btn btn-secondary btn-sm" id="btn-cancel-create-token">Cancel</button>
        </div>
      </div>

      <!-- Generated Token Display Banner -->
      <div id="new-token-display-banner" class="api-new-token-banner mb-lg" style="display: none;">
        <div class="section-header between" style="margin-bottom: 4px;">
          <div style="display: flex; align-items: center; gap: 8px;">
            <div style="width: 24px; height: 24px; border-radius: 50%; background: rgba(16, 185, 129, 0.2); display: flex; align-items: center; justify-content: center; color: var(--brand-green);">
              ${icon('check', 14)}
            </div>
            <span style="font-size: 12px; font-weight: 700; color: var(--brand-green-light); letter-spacing: 0.5px;">API TOKEN GENERATED SUCCESSFULLY</span>
          </div>
          <button class="btn btn-secondary btn-icon btn-sm" id="btn-dismiss-new-token" aria-label="Dismiss banner" title="Dismiss">
            ${icon('x', 14)}
          </button>
        </div>
        <p style="font-size: 12px; color: var(--text-secondary); margin: 6px 0 10px;">
          Make sure to copy your API key now. For security, the full token secret will not be displayed again.
        </p>
        <div class="token-snippet-box">
          <span class="token-snippet-text" id="new-token-plaintext"></span>
          <button class="btn btn-solid btn-sm" id="btn-copy-new-token" style="flex-shrink: 0;">
            ${icon('copy', 13)}
            <span id="btn-copy-new-token-text">Copy Key</span>
          </button>
        </div>
      </div>

      <!-- Tokens List -->
      <div class="api-tokens-container" id="tokens-list-container">
        <div class="empty-state">
          <div class="spinner"></div>
          <p>Loading API tokens...</p>
        </div>
      </div>

      <!-- API Quickstart Guide -->
      <div class="api-guide-card">
        <div class="section-header between" style="margin-bottom: 8px;">
          <div style="display: flex; align-items: center; gap: 8px;">
            ${icon('terminal', 16, 'var(--brand-green)')}
            <h4 style="margin: 0; font-size: 13px; font-weight: 600; color: var(--text-primary);">Quick API Integration</h4>
          </div>
          <span class="badge badge-neutral" style="font-size: 11px;">HTTP Bearer Auth</span>
        </div>
        <p style="font-size: 12px; color: var(--text-secondary); margin-bottom: 8px;">
          Include your personal API token in the <code>Authorization</code> header when sending HTTP requests:
        </p>
        <div class="api-guide-code">
          <span class="comment"># Example: Fetch user profile & download statistics</span><br>
          curl -s -H <span class="token-highlight">"Authorization: Bearer &lt;YOUR_API_KEY&gt;"</span> <span id="api-guide-origin">http://localhost:8080</span>/api/v1/transfers
        </div>
      </div>

      <!-- Native MCP (Model Context Protocol) Integration -->
      <div class="mcp-guide-card">
        <div class="section-header between" style="margin-bottom: 10px; gap: 10px; flex-wrap: wrap;">
          <div style="display: flex; align-items: center; gap: 10px;">
            <div class="mcp-icon-badge">${icon('zap', 16, '#10B981')}</div>
            <div>
              <h4 style="margin: 0; font-size: 14px; font-weight: 600; color: var(--text-primary);">Model Context Protocol (MCP) for AI Assistants</h4>
              <p style="margin: 2px 0 0 0; font-size: 12px; color: var(--text-secondary);">
                Connect Claude Desktop, Cursor, Antigravity, Windsurf, VS Code, or Open WebUI directly to your relais account.
              </p>
            </div>
          </div>
          <span class="badge badge-accent" id="mcp-token-status" style="font-size: 11px;">Uses Personal API Key</span>
        </div>

        <div class="mcp-endpoints-grid">
          <div class="mcp-endpoint-row">
            <div class="mcp-endpoint-meta">
              <span class="mcp-endpoint-label">Streamable HTTP <span class="badge badge-success" style="font-size: 10px;">Recommended</span></span>
              <code class="mcp-endpoint-url" id="mcp-url-http">http://localhost:8080/api/v1/mcp</code>
            </div>
            <button type="button" class="btn btn-secondary btn-sm" id="btn-copy-mcp-http" title="Copy Streamable HTTP endpoint">
              ${icon('copy', 13)} Copy URL
            </button>
          </div>
          <div class="mcp-endpoint-row">
            <div class="mcp-endpoint-meta">
              <span class="mcp-endpoint-label">Legacy SSE</span>
              <code class="mcp-endpoint-url" id="mcp-url-sse">http://localhost:8080/api/v1/mcp/sse</code>
            </div>
            <button type="button" class="btn btn-secondary btn-sm" id="btn-copy-mcp-sse" title="Copy Legacy SSE endpoint">
              ${icon('copy', 13)} Copy URL
            </button>
          </div>
        </div>

        <!-- Ready-to-send AI Setup Prompt -->
        <div class="mcp-subblock">
          <div class="section-header between" style="margin-bottom: 8px; gap: 8px; flex-wrap: wrap;">
            <div style="display: flex; align-items: center; gap: 6px;">
              ${icon('code', 14, '#10B981')}
              <span style="font-size: 12px; font-weight: 600; color: var(--text-primary);">Ready-to-Send AI Setup Prompt</span>
            </div>
            <button type="button" class="btn btn-primary btn-sm" id="btn-copy-mcp-prompt">
              ${icon('copy', 13)} Copy Prompt for AI
            </button>
          </div>
          <p style="font-size: 12px; color: var(--text-secondary); margin: 0 0 8px 0;">
            Paste this prompt into Claude, Cursor, Windsurf, or Antigravity so your AI configures relais MCP for you automatically:
          </p>
          <pre class="mcp-prompt-box" id="mcp-ai-prompt"></pre>
        </div>

        <!-- Switchable JSON Configuration Snippets -->
        <div class="mcp-subblock">
          <div class="section-header between" style="margin-bottom: 8px; gap: 8px; flex-wrap: wrap;">
            <div class="mcp-tabs" role="tablist" aria-label="MCP client configuration formats">
              <button type="button" class="mcp-tab active" data-mcp-tab="http">Streamable HTTP</button>
              <button type="button" class="mcp-tab" data-mcp-tab="sse">Legacy SSE</button>
              <button type="button" class="mcp-tab" data-mcp-tab="stdio">Local CLI (--mcp)</button>
            </div>
            <button type="button" class="btn btn-secondary btn-sm" id="btn-copy-mcp-config">
              ${icon('copy', 13)} Copy Config JSON
            </button>
          </div>
          <pre class="api-guide-code mcp-config-pre" id="mcp-config-json"></pre>
        </div>

        <div class="mcp-tools-footer">
          <span style="font-size: 11px; font-weight: 600; color: var(--text-muted); text-transform: uppercase; letter-spacing: 0.04em;">14 Available MCP Tools:</span>
          <div class="mcp-tools-grid">
            <span class="mcp-tool-pill" title="Search movies, series & anime torrents">relais_search_media</span>
            <span class="mcp-tool-pill" title="Resolve TMDB metadata">relais_search_tmdb</span>
            <span class="mcp-tool-pill" title="Search AniList anime catalog">relais_search_anime</span>
            <span class="mcp-tool-pill" title="Search IGDB video games">relais_search_games</span>
            <span class="mcp-tool-pill" title="Search Hydra & scraper game downloads">relais_get_game_downloads</span>
            <span class="mcp-tool-pill" title="Queue magnet/torrent download">relais_add_torrent</span>
            <span class="mcp-tool-pill" title="Queue hoster/debrid link">relais_add_webdl</span>
            <span class="mcp-tool-pill" title="List downloads, links & live progress">relais_get_history</span>
            <span class="mcp-tool-pill" title="Check queue, slots & active jobs">relais_get_queue</span>
            <span class="mcp-tool-pill" title="Inspect files & file_id inside downloads">relais_get_download_files</span>
            <span class="mcp-tool-pill" title="Remove a download">relais_remove_download</span>
            <span class="mcp-tool-pill" title="Check supported debrid hosters">relais_get_hosters</span>
            <span class="mcp-tool-pill" title="Upload download to FTP server">relais_send_ftp</span>
            <span class="mcp-tool-pill" title="Upload to Drive/Dropbox/Gofile/etc.">relais_send_cloud</span>
          </div>
        </div>
      </div>
    </div>

    <!-- ═══ TAB 6: ADMIN PANEL ═══ -->
    <div class="tab-panel relais-subpanel" id="panel-admin">
      <!-- Admin Subtabs Navigation -->
      <div class="admin-subtabs">
        <button class="admin-subtab active" data-admin-subtab="users">Users & Access</button>
        <button class="admin-subtab" data-admin-subtab="settings">Global Settings</button>
        <button class="admin-subtab" data-admin-subtab="keys">TorBox Keys</button>
        <button class="admin-subtab" data-admin-subtab="history">Global History</button>
        <button class="admin-subtab" data-admin-subtab="announcements">Announcements</button>
      </div>

      <!-- Admin Subpanel: Users -->
      <div class="admin-panel-section active" id="admin-section-users">
        <div class="card mb-lg">
          <h3 class="section-title mb-md">Access Control Mode</h3>
          <div style="display: flex; flex-direction: column; gap: 12px;">
            <label class="toggle-item">
              <div class="toggle-info">
                <span class="toggle-title">Whitelist Mode</span>
                <span class="toggle-desc">Only explicitly whitelisted users or role-synced members can access relais</span>
              </div>
              <span class="switch">
                <input type="checkbox" id="admin-toggle-whitelist" aria-label="Toggle Whitelist Mode">
                <span class="slider"></span>
              </span>
            </label>
            <label class="toggle-item">
              <div class="toggle-info">
                <span class="toggle-title">Blacklist Mode</span>
                <span class="toggle-desc">Blocks explicitly blacklisted users from accessing relais</span>
              </div>
              <span class="switch">
                <input type="checkbox" id="admin-toggle-blacklist" aria-label="Toggle Blacklist Mode">
                <span class="slider"></span>
              </span>
            </label>
          </div>
        </div>

        <!-- Card 2: Discord Server & Role Auto-Sync -->
        <div class="card mb-lg">
          <div class="section-header">
            <span class="section-icon-blue">${icon('shield', 20)}</span>
            <div class="section-title-group">
              <h3 class="section-title">Discord Server & Role Whitelist (Auto-Role Sync)</h3>
              <p class="section-desc">Automatically grant whitelist access to Discord members who belong to specified servers with designated roles.</p>
            </div>
          </div>

          <div class="form-row mb-md">
            <input type="text" id="admin-guild-id-input" class="input" style="flex: 1; min-width: 180px;" placeholder="Discord Server ID (Guild ID)" aria-label="Discord Server ID">
            <input type="text" id="admin-role-id-input" class="input" style="flex: 1; min-width: 180px;" placeholder="Role IDs or ID:Name (e.g. 123456:VIP, 789012:Pro)" aria-label="Role IDs">
            <button class="btn btn-primary" id="btn-admin-add-guild-role">
              <span>Add Server Rule</span>
            </button>
          </div>

          <div id="admin-guild-roles-container" class="history-items-list">
            <div class="empty-state"><div class="spinner"></div></div>
          </div>
        </div>

        <!-- Card 3: Explicit User Access -->
        <div class="card mb-lg">
          <h3 class="section-title mb-md">Add Individual User to List</h3>
          <div class="form-row">
            <input type="text" id="admin-access-user-id" class="input" style="flex: 1; min-width: 200px;" placeholder="Discord User ID (e.g. 123456789012345678)" aria-label="Discord User ID">
            <select class="select" id="admin-access-type" style="width: 140px;" aria-label="Access Type">
              <option value="whitelist">Whitelist</option>
              <option value="blacklist">Blacklist</option>
            </select>
            <button class="btn btn-primary" id="btn-admin-add-access">Add User</button>
          </div>
        </div>

        <div class="card">
          <h3 class="section-title mb-md">Active Access List</h3>
          <div id="admin-access-list-container" class="history-items-list">
            <div class="empty-state"><div class="spinner"></div></div>
          </div>
        </div>
      </div>

      <!-- Admin Subpanel: Settings -->
      <div class="admin-panel-section" id="admin-section-settings">
        <!-- Card 1: System Behavior & Limits -->
        <div class="card mb-lg">
          <h3 class="section-title mb-md">System Behavior & Limits</h3>
          <div style="display: flex; flex-direction: column; gap: 16px;">
            <label class="toggle-item">
              <div class="toggle-info">
                <span class="toggle-title">Cache Only Mode</span>
                <span class="toggle-desc">Only instantly cached torrents are processed. WebDLs and uncached torrents are disabled.</span>
              </div>
              <span class="switch">
                <input type="checkbox" id="admin-setting-cache-only" aria-label="Toggle Cache Only Mode">
                <span class="slider"></span>
              </span>
            </label>

            <label class="toggle-item">
              <div class="toggle-info">
                <span class="toggle-title">Remove from TorBox on Delete</span>
                <span class="toggle-desc">When a user deletes a download from history, also permanently delete it from TorBox cloud.</span>
              </div>
              <span class="switch">
                <input type="checkbox" id="admin-setting-remove-torbox" aria-label="Toggle Remove from TorBox on Delete">
                <span class="slider"></span>
              </span>
            </label>

            <label class="toggle-item">
              <div class="toggle-info">
                <span class="toggle-title">Public API Enabled</span>
                <span class="toggle-desc">Allow external requests authenticated via API Tokens</span>
              </div>
              <span class="switch">
                <input type="checkbox" id="admin-setting-public-api" aria-label="Toggle Public API Enabled">
                <span class="slider"></span>
              </span>
            </label>

            <div class="input-group">
              <label class="input-label" for="admin-setting-rate-limit">Public API Rate Limit Delay (ms)</label>
              <input type="number" id="admin-setting-rate-limit" class="input" min="0" step="50" placeholder="0">
            </div>

            <div class="input-group">
              <label class="input-label" for="admin-setting-gb-limit">Monthly Download Limit Per User (GB, 0 = Unlimited)</label>
              <input type="number" id="admin-setting-gb-limit" class="input" min="0" placeholder="0">
            </div>

            <div class="input-group">
              <label class="input-label" for="admin-setting-max-concurrent">Max Concurrent Downloads Per User (0 = Unlimited)</label>
              <input type="number" id="admin-setting-max-concurrent" class="input" min="0" placeholder="0">
            </div>
            <div class="input-group">
              <label class="input-label" for="admin-setting-stale-timeout">Auto-Cleanup Stale Incomplete Downloads (Hours, 0 = Disabled)</label>
              <input type="number" id="admin-setting-stale-timeout" class="input" min="0" placeholder="24">
              <span class="help-text">Automatically removes broken or dead incomplete downloads (e.g. expired Mega/Gofile links) after this many hours to free TorBox slots and storage.</span>
            </div>
          </div>
        </div>

        <!-- Card 2: Media Search & Discovery (TMDB & AIOStreams) -->
        <div class="card mb-lg">
          <h3 class="section-title mb-md">Media Search & Torrent Discovery</h3>
          <div style="display: flex; flex-direction: column; gap: 16px;">
            <label class="toggle-item">
              <div class="toggle-info">
                <span class="toggle-title">Enable Search Torrents & Media</span>
                <span class="toggle-desc">Enable user search for torrents, movies (TMDB), series and anime (AniList).</span>
              </div>
              <span class="switch">
                <input type="checkbox" id="admin-setting-search-enabled" aria-label="Toggle Search Enabled">
                <span class="slider"></span>
              </span>
            </label>

            <div class="input-group">
              <label class="input-label" for="admin-setting-tmdb-key">TMDB API Key / Read Access Token</label>
              <input type="password" id="admin-setting-tmdb-key" class="input" placeholder="Paste TMDB API Key (v3) or Read Access Token (v4)" autocomplete="off">
              <p class="section-desc">Required to search and fetch movie/series metadata, posters, and season details from TMDB.</p>
            </div>

            <div class="input-group">
              <label class="input-label" for="admin-setting-aiostreams-url">AIOStreams Server URL</label>
              <input type="url" id="admin-setting-aiostreams-url" class="input" placeholder="https://aiostreamsfortheweebs.midnightignite.me">
              <p class="section-desc">Backend proxy used to discover cached TorBox torrent streams with full quality and language metadata.</p>
            </div>

            <div class="input-group">
              <label class="input-label" for="admin-setting-aiostreams-uuid">AIOStreams Key / UUID</label>
              <input type="password" id="admin-setting-aiostreams-uuid" class="input" placeholder="AIOStreams UUID or API Token" autocomplete="off">
            </div>

            <div class="input-group">
              <label class="input-label" for="admin-setting-aiostreams-password">AIOStreams Password (Optional)</label>
              <input type="password" id="admin-setting-aiostreams-password" class="input" placeholder="AIOStreams password if protected" autocomplete="off">
            </div>

            <div class="input-group">
              <label class="input-label" for="admin-setting-search-default-language">Preferred Stream Language</label>
              <select id="admin-setting-search-default-language" class="select">
                ${buildLanguageSelectOptions('all')}
              </select>
              <p class="section-desc">Default language filter pre-selected when users open the stream picker.</p>
            </div>

            <div class="input-group">
              <label class="input-label" for="admin-setting-igdb-client-id">IGDB Client ID (Twitch OAuth)</label>
              <input type="text" id="admin-setting-igdb-client-id" class="input" placeholder="Twitch / IGDB Client ID" autocomplete="off">
              <p class="section-desc">Used to search official game covers, release dates, ratings, and genre metadata from IGDB.</p>
            </div>

            <div class="input-group">
              <label class="input-label" for="admin-setting-igdb-client-secret">IGDB Client Secret (Twitch OAuth)</label>
              <input type="password" id="admin-setting-igdb-client-secret" class="input" placeholder="Twitch / IGDB Client Secret" autocomplete="off">
            </div>

            <div class="input-group">
              <label class="input-label" for="admin-setting-flaresolverr-url">FlareSolverr Proxy URL</label>
              <input type="url" id="admin-setting-flaresolverr-url" class="input" placeholder="http://flaresolverr:8191/v1">
              <p class="section-desc">Proxy container used to solve Cloudflare Turnstile / Bot challenges when downloading source JSONs (e.g. hydralinks.cloud).</p>
            </div>
          </div>
        </div>

        <!-- Card 3: Game Download Sources (Hydra / Repack Sources JSON) -->
        <div class="card mb-lg">
          <div class="section-header between" style="margin-bottom: 12px;">
            <div>
              <h3 class="section-title">Game Download Sources (Hydra Sources)</h3>
              <p class="section-desc">Community JSON indexes (e.g. FitGirl, Online-Fix, DODI, SteamRIP) used to find game releases and repacks.</p>
            </div>
            <button class="btn btn-secondary btn-sm" id="btn-sync-game-sources" title="Re-sync all game source JSONs in background">
              ${icon('activity', 14)}
              <span>Sync Sources Now</span>
            </button>
          </div>

          <div class="form-row mb-md">
            <input type="url" id="admin-new-game-source-url" class="input" style="flex: 1; min-width: 240px;" placeholder="https://hydralinks.cloud/sources/onlinefix.json" aria-label="Game Source JSON URL">
            <button class="btn btn-primary" id="btn-admin-add-game-source">Add Source</button>
          </div>

          <div id="admin-game-sources-list" class="history-items-list">
            <div class="empty-state"><div class="spinner"></div></div>
          </div>
        </div>

        <button class="btn btn-solid btn-lg w-full" id="btn-save-admin-settings">Save Global Settings</button>
      </div>

      <!-- Admin Subpanel: TorBox Keys -->
      <div class="admin-panel-section" id="admin-section-keys">
        <div class="card mb-lg">
          <h3 class="section-title mb-md">Add TorBox API Key</h3>
          <div class="form-row">
            <input type="password" id="admin-new-torbox-key" class="input" style="flex: 1; min-width: 200px;" placeholder="Paste TorBox API Key" aria-label="TorBox API Key">
            <button class="btn btn-primary" id="btn-admin-add-key">Add Key</button>
          </div>
        </div>

        <div class="card">
          <h3 class="section-title mb-md">Active Pool Keys</h3>
          <div id="admin-keys-container" class="history-items-list">
            <div class="empty-state"><div class="spinner"></div></div>
          </div>
        </div>
      </div>

      <!-- Admin Subpanel: Global History -->
      <div class="admin-panel-section" id="admin-section-history">
        <div class="card mb-md">
          <input type="text" id="admin-history-search" class="input" placeholder="Filter global history by User ID, Token or Name..." aria-label="Filter global history">
        </div>
        <div class="history-items-list" id="admin-history-container">
          <div class="empty-state"><div class="spinner"></div></div>
        </div>
      </div>

      <!-- Admin Subpanel: Announcements -->
      <div class="admin-panel-section" id="admin-section-announcements">
        <div class="card mb-lg">
          <h3 class="section-title mb-md">Broadcast Announcement</h3>
          <div class="form-row">
            <input type="text" id="admin-announcement-text" class="input" style="flex: 1; min-width: 200px;" placeholder="Type global announcement message..." aria-label="Announcement message">
            <button class="btn btn-primary" id="btn-admin-broadcast">Broadcast</button>
          </div>
        </div>

        <div class="card">
          <div class="section-header between">
            <h3 class="section-title">Active Announcements</h3>
            <button class="btn btn-danger btn-sm" id="btn-admin-clear-announcements">Clear All</button>
          </div>
          <div id="admin-announcements-container" class="history-items-list">
            <div class="empty-state"><div class="spinner"></div></div>
          </div>
        </div>
      </div>
    </div>
  `;
}

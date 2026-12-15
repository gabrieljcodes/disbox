export function renderNavigation(): string {
  return `
    <nav class="tab-navigation" aria-label="Primary workspace navigation">
      <div class="tab-navigation-inner" role="tablist">
        <button type="button" role="tab" aria-selected="true" class="tab-btn active" data-tab="history">
          <span>DOWNLOADS</span>
        </button>

        <button type="button" role="tab" aria-selected="false" class="tab-btn" data-tab="queue">
          <span>QUEUE</span>
          <span class="tab-count-badge" id="queue-badge" style="display:none;">0</span>
        </button>

        <button type="button" role="tab" aria-selected="false" class="tab-btn" data-tab="add">
          <span>ADD TRANSFER</span>
        </button>

        <button type="button" role="tab" aria-selected="false" class="tab-btn" data-tab="search">
          <span>MEDIA SEARCH</span>
        </button>

        <button type="button" role="tab" aria-selected="false" class="tab-btn" data-tab="api">
          <span>API TOKENS</span>
        </button>

        <button type="button" role="tab" aria-selected="false" class="tab-btn" data-tab="admin" id="admin-tab-btn" style="display: none;">
          <span>ADMIN PANEL</span>
        </button>

        <a href="/hosters" class="tab-btn tab-link" title="View supported hosters">
          <span>HOSTERS</span>
        </a>

        <a href="/api/v1/docs" class="tab-btn tab-link" title="REST API Documentation">
          <span>DOCS</span>
        </a>
      </div>
    </nav>
  `;
}

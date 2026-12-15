import { renderHeader } from './layout/Header';
import { renderNavigation } from './layout/Navigation';
import { renderPanels } from './layout/Panels';
import { renderModals } from './modals/ModalsContainer';

export function renderDashboardApp(): string {
  return `
    <!-- Global Announcements -->
    <div id="announcements-container" class="announcements-wrapper"></div>

    <!-- Zone 1: Top Header & Dry Rectangular Tab Bar -->
    <div class="relais-chrome">
      ${renderHeader()}
      ${renderNavigation()}
    </div>

    <!-- Zone 2 & 3: Main Workspace -->
    <main class="relais-main">
      ${renderPanels()}
    </main>

    <!-- Modals Container -->
    ${renderModals()}
  `;
}

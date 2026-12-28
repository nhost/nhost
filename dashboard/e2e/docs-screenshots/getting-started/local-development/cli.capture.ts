import { expect, test } from '@playwright/test';
import {
  captureScreen,
  openDashboard,
} from '@/e2e/docs-screenshots/dashboard-capture';

test('capture the local project overview', async ({ page }) => {
  await openDashboard(page);
  const info = page.getByRole('heading', { name: 'Project Info' });
  // A mounted heading can still sit behind a blank loading overlay.
  await expect(info).toBeInViewport();
  await info.click({ trial: true });
  await captureScreen(page, 'cli/local-dashboard.png');
});

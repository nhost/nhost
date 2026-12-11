import { expect, test } from '@playwright/test';
import {
  captureScreen,
  openDashboard,
} from '@/e2e/docs-screenshots/dashboard-capture';

test('capture the local project overview', async ({ page }) => {
  await openDashboard(page);
  await expect(
    page.getByRole('heading', { name: 'Project Info' }),
  ).toBeVisible();
  await captureScreen(page, 'cli/local-dashboard.png');
});

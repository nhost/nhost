import { expect, test } from '@playwright/test';
import {
  captureScreen,
  openDashboard,
} from '@/e2e/docs-screenshots/dashboard-capture';

test('capture the storage permissions grid', async ({ page }) => {
  await openDashboard(page);
  await page.getByRole('link', { name: 'Storage', exact: true }).click();
  await page.getByRole('button', { name: 'Permissions', exact: true }).click();
  const dialog = page.getByRole('dialog', {
    name: 'Permissions for storage files',
  });
  await expect(dialog.getByRole('table')).toBeVisible();
  await captureScreen(page, 'storage/permissions_grid.png');
});

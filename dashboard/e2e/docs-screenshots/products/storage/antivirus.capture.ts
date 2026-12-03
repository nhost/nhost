import { test } from '@playwright/test';
import {
  captureScreen,
  openDashboard,
} from '@/e2e/docs-screenshots/dashboard-capture';

test('capture the local Storage antivirus configuration', async ({ page }) => {
  await openDashboard(page);
  await page.getByRole('link', { name: 'Storage', exact: true }).click();
  await page
    .getByRole('navigation', { name: 'Storage section navigation' })
    .getByRole('link', { name: 'Settings', exact: true })
    .click();
  const antivirus = page.getByRole('switch', { name: 'Toggle Antivirus' });
  await antivirus.check();
  await antivirus.evaluate((control) =>
    control.scrollIntoView({ block: 'center' }),
  );
  await captureScreen(page, 'storage/av_03.png');
});

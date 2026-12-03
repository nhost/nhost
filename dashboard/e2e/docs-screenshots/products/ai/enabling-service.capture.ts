import { expect, test } from '@playwright/test';
import {
  captureScreen,
  openDashboard,
  withCaptureHeight,
} from '@/e2e/docs-screenshots/dashboard-capture';

test('capture local Postgres and AI service settings without a provider key', async ({
  page,
}) => {
  await openDashboard(page);
  await page.getByRole('link', { name: 'Database', exact: true }).click();
  await page
    .getByRole('navigation', { name: 'Database section navigation' })
    .getByRole('link', { name: 'Settings', exact: true })
    .click();
  await expect(
    page.getByText('The version of Postgres to use.', { exact: true }),
  ).toBeVisible();
  await captureScreen(page, 'ai/enabling/database.png');

  await page.getByRole('link', { name: 'AI', exact: true }).click();
  await page
    .getByRole('navigation', { name: 'AI section navigation' })
    .getByRole('link', { name: 'Settings', exact: true })
    .click();
  const toggle = page.getByRole('switch', { name: 'Toggle AI service' });
  await toggle.check();
  const apiKey = page.getByPlaceholder('API Key', { exact: true });
  await apiKey.fill('{{ secrets.OPENAI_API_KEY }}');
  await page
    .getByPlaceholder('Webhook Secret', { exact: true })
    .fill('{{ secrets.GRAPHITE_WEBHOOK_SECRET }}');
  await withCaptureHeight(page, 1180, async () => {
    await expect(toggle).toBeInViewport();
    await expect(apiKey).toBeInViewport();
    await captureScreen(page, 'ai/enabling/settings.png');
  });
});

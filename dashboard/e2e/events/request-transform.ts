import { expect, type Page } from '@playwright/test';

// Event and cron triggers share the same request options form.
export async function setWebhookRequestTransform(page: Page) {
  const method = page.getByRole('combobox', {
    name: 'Request method',
    exact: true,
  });
  await method.click();
  await page.getByRole('option', { name: 'PUT', exact: true }).click();
  await expect(method).toHaveText('PUT');

  const path = page.getByPlaceholder('/path (optional)', { exact: true });
  await path.fill('/api/webhook');
  await expect(path).toHaveValue('/api/webhook');
}

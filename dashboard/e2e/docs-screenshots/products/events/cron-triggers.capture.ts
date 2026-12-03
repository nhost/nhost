import { expect, test } from '@playwright/test';
import {
  captureScreen,
  openDashboard,
} from '@/e2e/docs-screenshots/dashboard-capture';
import { captureEventScreen } from '@/e2e/docs-screenshots/event-capture';

const TRIGGER = 'stale_todos_check';

test('capture creating and viewing a cron trigger', async ({ page }) => {
  await openDashboard(page);
  await page.getByRole('link', { name: 'Events', exact: true }).click();
  await page.getByRole('link', { name: 'Cron Triggers', exact: true }).click();
  await page
    .getByRole('button', { name: 'New Cron Trigger', exact: true })
    .click();
  const dialog = page.getByRole('dialog', {
    name: 'Create a New Cron Trigger',
  });
  await dialog.getByPlaceholder('cron_trigger_name').fill(TRIGGER);
  await dialog
    .getByPlaceholder(/describe the cron trigger/i)
    .fill('Checks for stale todos');
  await dialog
    .getByPlaceholder(/httpbin\.org/i)
    .fill('{{NHOST_FUNCTIONS_URL}}/events/stale-todos');
  await dialog.getByPlaceholder('* * * * *').fill('0 0 1 1 *');
  await dialog.getByPlaceholder(/John Doe/i).fill('{}');
  const create = dialog.getByRole('button', { name: 'Create', exact: true });
  await expect(create).toBeEnabled();
  await captureScreen(page, 'events/cron-trigger-create.png');
  await create.click();

  await expect(page.getByRole('heading', { name: TRIGGER })).toBeVisible();
  await expect(
    page
      .getByRole('tabpanel', { name: 'Overview' })
      .getByText('Checks for stale todos'),
  ).toBeVisible();
  await captureScreen(page, 'events/cron-trigger-overview.png');

  await page.getByRole('tab', { name: 'Events', exact: true }).click();
  const events = page.getByRole('tabpanel', { name: 'Events', exact: true });
  await events
    .getByRole('button', { name: 'Filter events by processed status' })
    .click();
  await page.getByRole('menuitemradio', { name: /^Scheduled/ }).click();
  await expect(
    events.getByRole('row').nth(1).getByLabel('Scheduled', { exact: true }),
  ).toBeVisible();
  await captureEventScreen(page, 'events/cron-trigger-events.png', {
    annualSchedule: true,
  });
});

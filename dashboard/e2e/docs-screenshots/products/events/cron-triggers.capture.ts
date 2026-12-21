import { expect, test } from '@playwright/test';
import { z } from 'zod';
import {
  captureScreen,
  openDashboard,
} from '@/e2e/docs-screenshots/dashboard-capture';
import {
  captureEventScreen,
  type EventField,
  eventRowFields,
} from '@/e2e/docs-screenshots/event-capture';
import { utcTime } from '@/e2e/docs-screenshots/event-examples';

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
  const scheduledEvents = events.getByRole('row').filter({
    has: page.getByLabel('Scheduled', { exact: true }),
    visible: true,
  });
  await expect(scheduledEvents).toHaveCount(10);
  const rows = await scheduledEvents.all();
  const ids = new Set<string>();
  const fields: EventField[] = [];
  let latestYear: number | undefined;
  for (const [index, row] of rows.entries()) {
    const id = z.uuid().parse(await row.getByText(/^[\da-f]{8}-/i).innerText());
    expect(ids.has(id), 'Each cron event needs a unique ID').toBe(false);
    ids.add(id);
    const time = utcTime(
      await row.getByText(/^\d{4}-\d{2}-\d{2}T/).innerText(),
    );
    // The trigger runs on January 1 each year, newest event first.
    latestYear ??= new Date(time).getUTCFullYear();
    expect(time).toBe(`${latestYear - index}-01-01T00:00:00.000Z`);
    const example = `${2027 + rows.length - 1 - index}-01-01T00:00:00.000Z`;
    fields.push(...eventRowFields(row, id, time, index + 1, example));
  }
  await captureEventScreen(page, 'events/cron-trigger-events.png', fields);
});

import { expect, test } from '@playwright/test';
import {
  captureScreen,
  createTrackedTable,
  openDashboard,
  runDashboardSQL,
} from '@/e2e/docs-screenshots/dashboard-capture';
import {
  captureEventScreen,
  eventRowFields,
  readInvocation,
} from '@/e2e/docs-screenshots/event-capture';
import { utcTime } from '@/e2e/docs-screenshots/event-examples';

const TRIGGER = 'community_description_updated';

test.afterEach(async ({ page }) => {
  await openDashboard(page);
  await runDashboardSQL(page, 'DROP TABLE IF EXISTS public.communities;', {
    cascade: true,
  });
});

test('capture manual event delivery and its invocation log', async ({
  page,
}) => {
  await openDashboard(page);
  await createTrackedTable(
    page,
    `
    CREATE TABLE public.communities (id int PRIMARY KEY, name text NOT NULL, description text);
    INSERT INTO public.communities (id, name, description) VALUES (1, 'Book club', 'Monthly book discussion');
  `,
  );
  await page.getByRole('link', { name: 'Events', exact: true }).click();
  await page
    .getByRole('button', { name: /(?:new|create) event trigger/i })
    .first()
    .click();
  const form = page.getByRole('dialog', { name: 'Create a New Event Trigger' });
  await form.getByPlaceholder('trigger_name').fill(TRIGGER);
  await form.getByLabel('Data Source').click();
  await page.getByRole('option', { name: 'default', exact: true }).click();
  await form.getByLabel('Schema', { exact: true }).click();
  await page.getByRole('option', { name: 'public', exact: true }).click();
  await form.getByLabel('Table', { exact: true }).click();
  await page.getByRole('option', { name: 'communities', exact: true }).click();
  await form.getByLabel(/^manual$/i).check();
  await form
    .getByPlaceholder(/httpbin\.org/i)
    .fill('http://functions:3000/events/community-updated');
  const create = form.getByRole('button', { name: 'Create', exact: true });
  await expect(create).toBeEnabled();
  await captureScreen(page, 'events/event-trigger-create.png');
  await create.click();
  await expect(page.getByRole('heading', { name: TRIGGER })).toBeVisible();
  await captureScreen(page, 'events/event-trigger-overview.png');

  await page.getByRole('link', { name: 'Database', exact: true }).click();
  await page.getByRole('link', { name: 'communities', exact: true }).click();
  await page
    .getByRole('row', { name: /Book club/ })
    .getByRole('checkbox')
    .check();
  await page.getByText('Invoke Event Trigger', { exact: true }).click();
  const invoke = page.getByRole('menuitem', { name: TRIGGER });
  await expect(invoke).toBeEnabled();
  await captureScreen(page, 'events/event-trigger-invoke.png');
  await invoke.click();
  const log = page.getByRole('dialog', { name: 'Invocation Log Details' });
  const details = await readInvocation(log);
  await captureEventScreen(
    page,
    'events/event-trigger-invocation-details.png',
    details.fields,
  );
  await page.keyboard.press('Escape');

  await page.getByRole('link', { name: 'Events', exact: true }).click();
  await page.getByRole('link', { name: TRIGGER, exact: true }).click();
  await page.getByRole('tab', { name: 'Events', exact: true }).click();
  const row = page.getByRole('row').filter({ hasText: details.eventId });
  await expect(row.getByRole('button', { name: 'Expand row' })).toBeVisible();
  const createdAt = utcTime(
    await row.getByText(/^\d{4}-\d{2}-\d{2}T/).innerText(),
  );
  await captureEventScreen(
    page,
    'events/event-trigger-events.png',
    eventRowFields(row, details.eventId, createdAt),
  );
});

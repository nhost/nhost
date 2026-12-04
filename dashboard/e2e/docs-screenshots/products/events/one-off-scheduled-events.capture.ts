import type { Page } from '@playwright/test';
import { expect, test } from '@playwright/test';
import { openDashboard } from '@/e2e/docs-screenshots/dashboard-capture';
import { captureEventScreen } from '@/e2e/docs-screenshots/event-capture';

const COMMENT = 'Broadcast maintenance notification';

async function openOneOffs(page: Page) {
  await page.getByRole('link', { name: 'Events', exact: true }).click();
  await page
    .getByRole('link', { name: 'One-Off Scheduled Events', exact: true })
    .click();
}

test('capture a scheduled event and its real webhook response', async ({
  page,
}) => {
  await openDashboard(page);
  // The form defaults to one hour from page load. Offset the browser clock
  // after startup so the server receives an event due shortly.
  await page.clock.setFixedTime(new Date(Date.now() - 3_600_000 + 25_000));
  await openOneOffs(page);
  await page.getByRole('button', { name: /new one-off/i }).click();
  const form = page.getByRole('dialog', { name: /create a new one-off/i });
  await form.getByPlaceholder(/describe the scheduled event/i).fill(COMMENT);
  await form
    .getByPlaceholder(/httpbin\.org/i)
    .fill('http://functions:3000/events/broadcast-notification');
  await form.getByPlaceholder(/John Doe/i).fill('{}');
  const create = form.getByRole('button', { name: 'Create', exact: true });
  await expect(create).toBeEnabled();
  await captureEventScreen(page, 'events/scheduled-event-create.png');
  await create.click();
  const row = page.getByRole('row', { name: new RegExp(COMMENT) });
  await expect(row.getByLabel('Scheduled', { exact: true })).toBeVisible();
  await captureEventScreen(page, 'events/scheduled-event-list.png');

  await expect(async () => {
    await page.reload();
    await expect(row.getByLabel('Delivered', { exact: true })).toBeVisible({
      timeout: 1500,
    });
  }).toPass({ timeout: 45_000 });
  await row.getByRole('button').first().click();
  const invocation = page
    .getByRole('row')
    .filter({ has: page.getByText('200', { exact: true }) });
  await invocation.locator('button[aria-haspopup="dialog"]').click();
  const log = page.getByRole('dialog', { name: 'Invocation Log Details' });
  await expect(log.getByText('200', { exact: true }).first()).toBeVisible();
  await expect(log.locator('pre > code')).toContainText(COMMENT);
  await captureEventScreen(
    page,
    'events/scheduled-event-invocation-details.png',
    {
      scheduledInvocation: true,
    },
  );
});

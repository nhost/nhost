import { TZDate } from '@date-fns/tz';
import { expect, type Page, test } from '@playwright/test';
import { format } from 'date-fns';
import { z } from 'zod';
import {
  metadataUrl,
  openDashboard,
} from '@/e2e/docs-screenshots/dashboard-capture';
import {
  captureEventScreen,
  eventRowFields,
  readInvocation,
} from '@/e2e/docs-screenshots/event-capture';
import {
  EVENT_TIME,
  INVOCATION_TIME,
} from '@/e2e/docs-screenshots/event-examples';

const COMMENT = 'Broadcast maintenance notification';

function scheduleLabel(time: string) {
  return format(new TZDate(time, 'UTC'), "dd MMM yyyy, HH:mm:ss '(UTC+00:00)'");
}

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
  const due = Date.now() + 25_000;
  const scheduledTime = new Date(due).toISOString();
  await page.clock.setFixedTime(new Date(due - 3_600_000));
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
  const picker = form.getByTestId('dateTimePickerTrigger');
  await expect(picker).toHaveText(scheduleLabel(scheduledTime));
  await captureEventScreen(page, 'events/scheduled-event-create.png', [
    {
      target: picker,
      original: scheduleLabel(scheduledTime),
      example: scheduleLabel(EVENT_TIME),
    },
  ]);

  const creation = page.waitForResponse(
    (result) =>
      result.url() === metadataUrl() &&
      result.request().postDataJSON()?.type === 'create_scheduled_event',
  );
  await create.click();
  const response = await creation;
  expect(response.ok()).toBe(true);
  const { event_id: id } = z
    .object({ event_id: z.uuid() })
    .parse(await response.json());
  expect(response.request().postDataJSON()).toMatchObject({
    args: { schedule_at: scheduledTime, comment: COMMENT },
  });

  const row = page.getByRole('row', { name: new RegExp(COMMENT) });
  await expect(row.getByLabel('Scheduled', { exact: true })).toBeVisible();
  await captureEventScreen(
    page,
    'events/scheduled-event-list.png',
    eventRowFields(row, id, scheduledTime),
  );

  await expect(async () => {
    await page.reload();
    await expect(row.getByLabel('Delivered', { exact: true })).toBeVisible({
      timeout: 1500,
    });
  }).toPass({ timeout: 45_000 });
  await row
    .getByRole('button', { name: 'Invocation logs', expanded: false })
    .click();
  const invocation = page
    .getByRole('row')
    .filter({ has: page.getByText('200', { exact: true }) });
  await invocation
    .getByRole('button', { name: 'View invocation details' })
    .click();
  const log = page.getByRole('dialog', { name: 'Invocation Log Details' });
  const details = await readInvocation(log, {
    id,
    scheduledTime,
    comment: COMMENT,
  });
  // The dialog hides the background table from the accessibility tree, but
  // both rows still show through the backdrop.
  const background = page.getByRole('row', { includeHidden: true });
  await captureEventScreen(
    page,
    'events/scheduled-event-invocation-details.png',
    [
      ...eventRowFields(background.filter({ hasText: id }), id, scheduledTime),
      ...eventRowFields(
        background.filter({ hasText: details.invocationId }),
        details.invocationId,
        details.invocationTime,
        2,
        INVOCATION_TIME,
      ),
      ...details.fields,
    ],
  );
});

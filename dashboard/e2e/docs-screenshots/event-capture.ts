import { expect, type Locator, type Page } from '@playwright/test';
import { z } from 'zod';
import { captureScreen } from './dashboard-capture';
import {
  applyEventText,
  EVENT_TIME,
  exampleId,
  examplePayload,
  INVOCATION_TIME,
  restoreEventText,
  type ScheduledEvent,
  utcTime,
} from './event-examples';

export interface EventField {
  target: Locator;
  original: string;
  example: string;
}

// Keep a handle to the exact text node, not a locator that could resolve to a
// different row after an update. Never replace elements or their children.
function prepareField({ target, original, example }: EventField) {
  return target.evaluateHandle(
    (element, values) => {
      const matches = Array.from(element.childNodes).filter(
        (child) => child instanceof Text && child.data === values.original,
      );
      const [node] = matches;
      if (matches.length !== 1 || !(node instanceof Text)) {
        throw new Error('Expected a single text node for the event field.');
      }
      return { node, ...values, applied: false };
    },
    { original, example },
  );
}

export async function captureEventScreen(
  page: Page,
  file: string,
  fields: EventField[],
) {
  const changes: Awaited<ReturnType<typeof prepareField>>[] = [];
  try {
    for (const field of fields) {
      changes.push(await prepareField(field));
    }
    try {
      await page.evaluate(applyEventText, changes);
      await captureScreen(page, file);
    } finally {
      await page.evaluate(restoreEventText, changes);
    }
  } finally {
    await Promise.all(changes.map((change) => change.dispose()));
  }
}

export function eventRowFields(
  row: Locator,
  id: string,
  time: string,
  number = 1,
  exampleTime = EVENT_TIME,
): EventField[] {
  return [
    {
      target: row.getByText(id, { exact: true }),
      original: id,
      example: exampleId(number),
    },
    {
      target: row.getByText(time, { exact: true }),
      original: time,
      example: exampleTime,
    },
  ];
}

export async function readInvocation(log: Locator, scheduled?: ScheduledEvent) {
  await expect(log.getByText('200', { exact: true })).toBeVisible({
    timeout: 30_000,
  });
  const event = log.getByTestId('invocation-event-id');
  const invocation = log.getByTestId('invocation-id');
  const created = log.getByTestId('invocation-created-at');
  const payload = log
    .getByRole('tabpanel', { name: 'Request' })
    .getByRole('code');
  const eventId = z.uuid().parse(await event.innerText());
  const invocationId = z.uuid().parse(await invocation.innerText());
  expect(invocationId).not.toBe(eventId);
  const createdAt = await created.innerText();
  const invocationTime = utcTime(createdAt);
  const request = (await payload.textContent()) ?? '';
  const example = examplePayload(request, eventId, scheduled);
  return {
    eventId,
    invocationId,
    invocationTime,
    fields: [
      { target: event, original: eventId, example: exampleId(1) },
      { target: invocation, original: invocationId, example: exampleId(2) },
      { target: created, original: createdAt, example: INVOCATION_TIME },
      { target: payload, original: request, example },
    ],
  };
}

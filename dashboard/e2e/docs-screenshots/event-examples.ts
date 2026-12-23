import { z } from 'zod';

export const EVENT_TIME = '2026-01-01T12:00:00.000Z';
export const INVOCATION_TIME = '2026-01-01T12:00:01.000Z';

export function exampleId(number: number) {
  return `00000000-0000-4000-8000-${String(number).padStart(12, '0')}`;
}

// Hasura can return a UTC timestamp without a zone, or with sub-millisecond
// precision. The dashboard's table cells display Date.toISOString().
export function utcTime(value: unknown) {
  const time = z.iso.datetime({ offset: true, local: true }).parse(value);
  const hasZone = /(?:Z|[+-]\d{2}:\d{2})$/.test(time);
  return new Date(hasZone ? time : `${time}Z`).toISOString();
}

export interface ScheduledEvent {
  id: string;
  scheduledTime: string;
  comment: string;
}

export function examplePayload(
  original: string,
  eventId: string,
  scheduled?: ScheduledEvent,
) {
  // Keep the original key order and all user-supplied values, including any
  // nested IDs and dates. Only the event envelope gets example values.
  const payload = z.record(z.string(), z.unknown()).parse(JSON.parse(original));
  if (payload.id !== eventId || (scheduled && scheduled.id !== eventId)) {
    throw new Error('The invocation payload does not match the event ID.');
  }
  const created = utcTime(payload.created_at);
  if (scheduled) {
    const time = utcTime(payload.scheduled_time);
    if (
      time !== scheduled.scheduledTime ||
      payload.comment !== scheduled.comment
    ) {
      throw new Error(
        'The webhook does not match the submitted schedule and comment.',
      );
    }
    if (created > time) {
      throw new Error('The event was created after its scheduled time.');
    }
    payload.scheduled_time = EVENT_TIME;
  }
  payload.id = exampleId(1);
  payload.created_at = scheduled ? '2026-01-01T11:59:59.000Z' : EVENT_TIME;
  return JSON.stringify(payload, null, 2);
}

interface EventText {
  node: Text;
  original: string;
  example: string;
  applied: boolean;
}

// These two callbacks run in the page. Check the entire batch before writing
// anything: the table may have refreshed while Playwright resolved the fields.
export function applyEventText(changes: EventText[]) {
  const seen = new Set<Text>();
  for (const { node, original } of changes) {
    if (!node.isConnected || node.data !== original || seen.has(node)) {
      throw new Error(
        'Event field changed or was targeted twice before capture.',
      );
    }
    seen.add(node);
  }
  for (const change of changes) {
    change.node.data = change.example;
    change.applied = true;
  }
}

export function restoreEventText(changes: EventText[]) {
  for (const { node, original, example, applied } of changes) {
    if (applied && node.isConnected && node.data === example) {
      node.data = original;
    }
  }
}

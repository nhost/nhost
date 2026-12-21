import type { Page } from '@playwright/test';
import { captureScreen } from './dashboard-capture';

interface EventCaptureOptions {
  annualSchedule?: boolean;
  scheduledInvocation?: boolean;
}

// Runs in the browser so only the displayed values change, not the live event.
function normalizeEventText(body: Element, options: EventCaptureOptions) {
  const walker = document.createTreeWalker(body, NodeFilter.SHOW_TEXT);
  const changes: { node: Node; text: string }[] = [];
  const ids = new Map<string, string>();
  const times = new Map<string, string>();
  const isoTime =
    /\b\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})?/g;
  const sampleTimes = new Set<string>();
  const nodes: { node: Node; text: string }[] = [];
  for (let node = walker.nextNode(); node; node = walker.nextNode()) {
    const text = node.nodeValue;
    if (!text || node.parentElement?.closest('script, style')) {
      continue;
    }
    nodes.push({ node, text });
    for (const [time] of text.matchAll(isoTime)) {
      sampleTimes.add(time);
    }
  }
  const baseTime = Date.UTC(2026, 0, 1, 12);
  for (const [index, time] of [...sampleTimes].sort().entries()) {
    const sample = options.annualSchedule
      ? new Date(Date.UTC(2027 + index, 0, 1))
      : new Date(baseTime + index * 1000);
    times.set(time, sample.toISOString());
  }

  // Display precision and delivery timing can change the order of the
  // live timestamp strings, even for the same scheduled event.
  function scheduledTime(parent: Element, before: string) {
    if (parent.previousElementSibling?.textContent?.trim() === 'Created:') {
      return '2026-01-01T12:00:02.000Z';
    }
    if (!parent.matches('pre > code')) {
      return undefined;
    }
    if (before.endsWith('"created_at": "')) {
      return '2026-01-01T12:00:00.000Z';
    }
    if (before.endsWith('"scheduled_time": "')) {
      return '2026-01-01T12:00:01.000Z';
    }
    return undefined;
  }

  for (const { node, text } of nodes) {
    const parent = node.parentElement;
    const normalized = text
      .replace(/\b[\da-f]{8}(?:-[\da-f]{4}){3}-[\da-f]{12}\b/gi, (id) => {
        if (!ids.has(id)) {
          const suffix = String(ids.size + 1).padStart(12, '0');
          ids.set(id, `00000000-0000-4000-8000-${suffix}`);
        }
        return ids.get(id) ?? id;
      })
      .replace(isoTime, (time, offset: number, content: string) => {
        const sample = times.get(time) ?? time;
        if (options.scheduledInvocation && parent?.closest('[role="dialog"]')) {
          return scheduledTime(parent, content.slice(0, offset)) ?? sample;
        }
        return sample;
      })
      .replace(
        /\b\d{2} [A-Z][a-z]{2} \d{4}, \d{2}:\d{2}:\d{2} \(UTC\+00:00\)/g,
        '01 Jan 2026, 12:00:00 (UTC+00:00)',
      );
    if (text !== normalized) {
      changes.push({ node, text });
      node.nodeValue = normalized;
    }
  }
  return changes;
}

export async function captureEventScreen(
  page: Page,
  file: string,
  options: EventCaptureOptions = {},
) {
  const originals = await page
    .locator('body')
    .evaluateHandle(normalizeEventText, options);

  try {
    await captureScreen(page, file);
  } finally {
    await originals.evaluate((changes) => {
      for (const { node, text } of changes) {
        node.nodeValue = text;
      }
    });
    await originals.dispose();
  }
}

import type { Page } from '@playwright/test';
import { captureScreen } from '@/e2e/docs-screenshots/dashboard-capture';

export async function captureEventScreen(
  page: Page,
  file: string,
  { annualSchedule = false }: { annualSchedule?: boolean } = {},
) {
  // Capture example values without changing what the live workflow sends or receives.
  const originals = await page
    .locator('body')
    .evaluateHandle((body, annual) => {
      const walker = document.createTreeWalker(body, NodeFilter.SHOW_TEXT);
      const changes: { node: Node; text: string }[] = [];
      const ids = new Map<string, string>();
      const times = new Map<string, string>();
      const isoTime =
        /\b\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})?/g;
      const sampleTimes = new Set<string>();
      let node = walker.nextNode();
      while (node) {
        if (!node.parentElement?.closest('script, style')) {
          for (const [time] of (node.nodeValue ?? '').matchAll(isoTime)) {
            sampleTimes.add(time);
          }
        }
        node = walker.nextNode();
      }
      const baseTime = Date.UTC(2026, 0, 1, 12);
      for (const [index, time] of [...sampleTimes].sort().entries()) {
        const sample = annual
          ? new Date(Date.UTC(2027 + index, 0, 1))
          : new Date(baseTime + index * 1000);
        times.set(time, sample.toISOString());
      }

      walker.currentNode = body;
      node = walker.nextNode();
      while (node) {
        const text = node.nodeValue;
        if (text && !node.parentElement?.closest('script, style')) {
          const normalized = text
            .replace(/\b[\da-f]{8}(?:-[\da-f]{4}){3}-[\da-f]{12}\b/gi, (id) => {
              if (!ids.has(id)) {
                const suffix = String(ids.size + 1).padStart(12, '0');
                ids.set(id, `00000000-0000-4000-8000-${suffix}`);
              }
              return ids.get(id) ?? id;
            })
            .replace(isoTime, (time) => times.get(time) ?? time)
            .replace(
              /\b\d{2} [A-Z][a-z]{2} \d{4}, \d{2}:\d{2}:\d{2} \(UTC\+00:00\)/g,
              '01 Jan 2026, 12:00:00 (UTC+00:00)',
            );
          if (text !== normalized) {
            changes.push({ node, text });
            node.nodeValue = normalized;
          }
        }
        node = walker.nextNode();
      }
      return changes;
    }, annualSchedule);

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

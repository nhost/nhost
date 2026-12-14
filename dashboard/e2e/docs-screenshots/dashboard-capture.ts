import { Buffer } from 'node:buffer';
import { mkdir, readFile, writeFile } from 'node:fs/promises';
import path from 'node:path';
import type { Locator, Page } from '@playwright/test';
import { errors, expect } from '@playwright/test';

function capturePort() {
  const port = process.env.DOCS_SCREENSHOT_HTTP_PORT;
  if (!port) {
    throw new Error('Use a capture command listed in docs/README.md.');
  }
  return port;
}

export function graphqlUrl() {
  return `https://local.graphql.local.nhost.run:${capturePort()}/v1`;
}

export function metadataUrl() {
  return `https://local.hasura.local.nhost.run:${capturePort()}/v1/metadata`;
}

export function storageUrl() {
  return `https://local.storage.local.nhost.run:${capturePort()}/v1`;
}

export function playgroundQueryEditor(page: Page) {
  return page
    .getByRole('region', { name: 'Query editor', exact: true })
    .locator('.monaco-editor');
}

export async function setPlaygroundQuery(page: Page, query: string) {
  const editor = playgroundQueryEditor(page);
  await editor.click({ timeout: 30_000 });
  const origin = await page.evaluate(() => window.location.origin);
  await page.context().grantPermissions(['clipboard-read', 'clipboard-write'], {
    origin,
  });
  await page.evaluate((text) => navigator.clipboard.writeText(text), query);
  await page.keyboard.press('ControlOrMeta+a');
  // Use Monaco's paste path so multiline queries retain their line breaks.
  await page.keyboard.press('ControlOrMeta+v');
  await page.keyboard.press('Escape');
}

export async function executePlaygroundQuery(page: Page, field: string) {
  const responsePromise = page.waitForResponse((result) => {
    const request = result.request();
    if (result.url() !== graphqlUrl() || request.method() !== 'POST') {
      return false;
    }
    return Boolean(request.postData()?.includes(field));
  });
  await page.getByRole('button', { name: 'Execute GraphQL query' }).click();
  const response = await responsePromise;
  expect(response.ok()).toBe(true);
  return response.json();
}

export async function runPlaygroundQuery(
  page: Page,
  query: string,
  field: string,
) {
  await setPlaygroundQuery(page, query);
  return executePlaygroundQuery(page, field);
}

export async function capturePlaygroundResult(
  page: Page,
  file: string,
  ...expectedText: string[]
) {
  const result = page.getByLabel('Result Window', { exact: true });
  for (const text of expectedText) {
    await expect(result).toContainText(text);
  }
  await expect(page.getByTestId('graphql-response-status')).toHaveText(
    'Success',
  );
  // After verifying the response, omit request timing and Monaco's asynchronous
  // diagnostic underline. Keep the query, response, and success status visible.
  await captureScreen(page, file, {
    style: `
      [data-testid="graphql-response-status"] + span { display: none; }
      [aria-label="Query editor"] .monaco-editor .squiggly-error { background-image: none !important; }
    `,
  });
}

export async function selectOption(
  form: Locator,
  label: string,
  value: string,
) {
  await form.getByRole('combobox', { name: label, exact: true }).click();
  await form.page().getByRole('option', { name: value, exact: true }).click();
}

function dashboardStylesLoaded(page: Page) {
  return page.evaluate(() => {
    const theme = getComputedStyle(document.documentElement).getPropertyValue(
      '--background',
    );
    if (!theme.trim()) {
      return false;
    }
    const styles = document.querySelectorAll<HTMLLinkElement>(
      'link[rel~="stylesheet"]:not([disabled])',
    );
    // Chromium can attach a sheet even after a failed request. In that case
    // reading cssRules throws, unlike a loaded same-origin dashboard bundle.
    return Array.from(styles).every((link) => {
      if (new URL(link.href).origin !== location.origin) {
        return true;
      }
      try {
        return Boolean(link.sheet?.cssRules.length);
      } catch {
        return false;
      }
    });
  });
}

export async function openDashboard(page: Page) {
  const url = `https://local.dashboard.local.nhost.run:${capturePort()}/`;
  await expect
    .poll(
      async () => {
        let response: Awaited<ReturnType<Page['goto']>>;
        try {
          response = await page.goto(url, { timeout: 10_000 });
        } catch (error) {
          if (
            error instanceof Error &&
            error.message.includes('net::ERR_NETWORK_CHANGED')
          ) {
            return 'network changed';
          }
          throw error;
        }
        if (response?.status() === 502) {
          return 'HTTP 502 Bad Gateway';
        }
        if (!response?.ok()) {
          throw new Error(
            `Could not open the local dashboard: ${response?.status() ?? 'no HTTP response'}`,
          );
        }
        // ERR_NETWORK_CHANGED can also drop individual stylesheets and scripts
        // after a successful HTML response. Retry navigation before any edits.
        if (!(await dashboardStylesLoaded(page))) {
          return 'dashboard stylesheets did not load';
        }
        try {
          await page
            .getByRole('link', { name: 'Database', exact: true })
            .waitFor({
              state: 'visible',
              timeout: 5_000,
            });
        } catch (error) {
          if (error instanceof errors.TimeoutError) {
            return 'dashboard navigation did not load';
          }
          throw error;
        }
        return 'ready';
      },
      { message: 'Wait for the local dashboard to load', timeout: 30_000 },
    )
    .toBe('ready');
  await expect(page.locator('html')).toHaveClass(/\bdark\b/);
}

export async function captureScreen(
  page: Page,
  file: string,
  {
    showToasts = false,
    style = '',
  }: { showToasts?: boolean; style?: string } = {},
) {
  const directory = process.env.DOCS_SCREENSHOT_DIR;
  if (!directory) {
    throw new Error('The capture runner did not set a screenshot directory.');
  }
  // Later route changes and reloads can load more CSS. Never refresh the page
  // here: doing so would discard the form state being documented.
  await expect
    .poll(() => dashboardStylesLoaded(page), {
      message: `Wait for dashboard styles before capturing ${file}`,
    })
    .toBe(true);
  await page.mouse.move(0, 0);
  let previous: Buffer = Buffer.alloc(0);
  await expect
    .poll(
      async () => {
        const current = await page.screenshot({
          animations: 'disabled',
          style: showToasts
            ? style
            : `[data-rht-toaster] { visibility: hidden; } ${style}`,
        });
        const stable = current.equals(previous);
        previous = current;
        return stable;
      },
      { message: `Wait for two identical frames of ${file}`, timeout: 5_000 },
    )
    .toBe(true);

  const destination = path.join(directory, file);
  await mkdir(path.dirname(destination), { recursive: true });
  await writeFile(destination, previous);
}

export async function centerForCapture(target: Locator) {
  await target.evaluate(async (element) => {
    const animations = document
      .getAnimations()
      .filter((animation) =>
        Number.isFinite(animation.effect?.getComputedTiming().endTime),
      );
    await Promise.allSettled(animations.map((animation) => animation.finished));
    element.scrollIntoView({ block: 'center', behavior: 'instant' });
  });
  await expect(target).toBeInViewport();
}

export async function withCaptureHeight(
  page: Page,
  height: number,
  capture: () => Promise<void>,
) {
  const viewport = page.viewportSize();
  if (!viewport) {
    throw new Error('The capture runner did not set a viewport.');
  }
  await page.setViewportSize({ width: viewport.width, height });
  try {
    await capture();
  } finally {
    await page.setViewportSize(viewport);
  }
}

export async function readGuideSnippet(file: string, fence: RegExp) {
  const guide = await readFile(
    path.resolve(__dirname, '../../../docs/src/content/docs', file),
    'utf8',
  );
  const match = guide.match(fence);
  if (!match) {
    throw new Error(`Could not find the code snippet in ${file}.`);
  }
  const [, indent, sql] = match;
  return sql
    .split('\n')
    .map((line) => (line.startsWith(indent) ? line.slice(indent.length) : line))
    .join('\n')
    .trimEnd();
}

export async function runDashboardSQL(
  page: Page,
  sql: string,
  {
    track = false,
    cascade = false,
    screenshot,
  }: {
    track?: boolean;
    cascade?: boolean;
    screenshot?: string;
  } = {},
) {
  await page.getByRole('link', { name: 'Database', exact: true }).click();
  await page.getByRole('link', { name: 'SQL Console' }).click();
  await page.locator('.cm-content[contenteditable]').fill(sql);
  await page.getByRole('switch', { name: 'Track this' }).setChecked(track);
  await page
    .getByRole('switch', { name: 'Cascade metadata' })
    .setChecked(cascade);
  const run = page.getByRole('button', { name: 'Run', exact: true });
  await expect(run).toBeEnabled();
  if (screenshot) {
    await captureScreen(page, screenshot);
  }
  await run.click();
  await expect(page.getByText('Success, no rows returned')).toBeVisible();
}

export async function cleanCaptureDatabase(page: Page, sql: string) {
  await openDashboard(page);
  await runDashboardSQL(page, sql, { cascade: true });
}

export function createTrackedTable(
  page: Page,
  sql: string,
  screenshot?: string,
) {
  return runDashboardSQL(page, sql, { track: true, screenshot });
}

export async function openTablePermissions(
  page: Page,
  table: string,
  schema = 'public',
) {
  await page.getByRole('link', { name: 'Table editor & Browser' }).click();
  if (schema !== 'public') {
    const selector = page
      .getByRole('combobox')
      .filter({ hasText: /^schema\./ });
    if ((await selector.textContent())?.trim() !== `schema.${schema}`) {
      await selector.click();
      await page
        .getByRole('option', { name: `schema.${schema}`, exact: true })
        .click();
    }
  }
  await page.getByRole('link', { name: table, exact: true }).click();
  await page.getByTestId(`table-management-menu-${table}`).click();
  await page.getByRole('menuitem', { name: 'Edit Permissions' }).click();

  const dialog = page.getByRole('dialog', {
    name: `Permissions for ${table} Table`,
  });
  await expect(dialog.getByRole('table')).toBeVisible();
  return dialog;
}

export async function choosePermission(
  dialog: Locator,
  role: string,
  action: string,
) {
  const table = dialog.getByRole('table');
  await expect(
    table.getByRole('columnheader', { name: action, exact: true }),
  ).toBeVisible();
  const headers = await table.getByRole('columnheader').allTextContents();
  const index = headers.findIndex((header) => header.trim() === action);
  expect(index).toBeGreaterThanOrEqual(0);
  const row = table.getByRole('row').filter({
    has: dialog.page().getByRole('cell', { name: role, exact: true }),
  });
  await row.getByRole('cell').nth(index).getByRole('button').click();
}

export async function setCustomCheck(
  dialog: Locator,
  filter: Record<string, unknown>,
) {
  await dialog.getByLabel('With custom check').check();
  await dialog.getByRole('button', { name: 'JSON', exact: true }).click();
  await dialog.locator('textarea').fill(JSON.stringify(filter));
  await dialog.getByRole('button', { name: 'Visual', exact: true }).click();
}

export async function captureAndSavePermission(dialog: Locator, file: string) {
  const save = dialog.getByRole('button', { name: 'Save', exact: true });
  await expect(save).toBeEnabled();
  await captureScreen(dialog.page(), file);
  await save.click();
  await expect(dialog.getByRole('table')).toBeVisible();
}

import { readdir, readFile } from 'node:fs/promises';
import path from 'node:path';
import type { Locator } from '@playwright/test';
import { expect, test } from '@playwright/test';
import {
  captureAndSavePermission,
  captureScreen,
  choosePermission,
  cleanCaptureDatabase,
  openDashboard,
  openTablePermissions,
  setCustomCheck,
} from '@/e2e/docs-screenshots/dashboard-capture';

const AUTHOR_ID = 'X-Hasura-User-Id';

async function fillColumn(
  dialog: Locator,
  index: number,
  name: string,
  type: string,
) {
  await dialog
    .getByPlaceholder('Enter name', { exact: true })
    .nth(index)
    .fill(name);
  await dialog
    .getByRole('combobox', { name: 'Type', exact: true })
    .nth(index)
    .click();
  await dialog.page().keyboard.type(type);
  const page = dialog.page();
  await page
    .getByRole('option')
    .filter({ has: page.getByText(type, { exact: true }) })
    .click();
}

test.afterEach(async ({ page }) => {
  await cleanCaptureDatabase(
    page,
    'DROP TABLE IF EXISTS public.messages CASCADE;',
  );
});

test('capture local migration and metadata changes', async ({ page }) => {
  const projectDir = process.env.DOCS_SCREENSHOT_PROJECT_DIR;
  if (!projectDir) {
    throw new Error(
      'The capture runner did not set a local project directory.',
    );
  }
  // Docker's CLI helper containers change host interfaces during migrations.
  // Forward the real request without letting Chromium cancel it mid-write.
  await page.route(
    'https://local.hasura.local.nhost.run:*/apis/migrate',
    async (route) => {
      await route.fulfill({ response: await route.fetch({ maxRetries: 0 }) });
    },
  );
  await openDashboard(page);

  await test.step('Create the messages table and verify the SQL migration', async () => {
    await page.getByRole('link', { name: 'Database', exact: true }).click();
    await page.getByRole('button', { name: 'New Table', exact: true }).click();
    const dialog = page.getByRole('dialog', { name: 'Create a New Table' });
    await dialog
      .getByRole('textbox', { name: 'Name', exact: true })
      .first()
      .fill('messages');
    await fillColumn(dialog, 1, 'text', 'text');
    await dialog.getByRole('button', { name: /add column/i }).click();
    await fillColumn(dialog, 2, 'author_id', 'uuid');
    await dialog.getByRole('button', { name: /add column/i }).click();
    await fillColumn(dialog, 3, 'created_at', 'timestamp without time zone');
    await dialog
      .getByRole('combobox', { name: 'Default Value' })
      .nth(3)
      .fill('now()');
    await dialog.getByRole('heading', { name: 'Create a New Table' }).click();
    const create = dialog.getByRole('button', { name: 'Create', exact: true });
    await expect(create).toBeEnabled();
    await captureScreen(page, 'cli/create-table-messages.png');
    await create.click();
    await expect(
      page.getByRole('link', { name: 'messages', exact: true }),
    ).toBeVisible();

    const migrations = path.join(projectDir, 'nhost/migrations/default');
    const migration = (await readdir(migrations)).find((name) =>
      name.endsWith('_create_table_public_messages'),
    );
    if (!migration) {
      throw new Error('Creating messages did not write a migration.');
    }
    const sql = await readFile(
      path.join(migrations, migration, 'up.sql'),
      'utf8',
    );
    expect(sql).toContain('CREATE TABLE public.messages');
    expect(sql).toContain('created_at timestamp DEFAULT now() NOT NULL');
  });

  await test.step('Set user insert permissions and verify the exported metadata', async () => {
    const dialog = await openTablePermissions(page, 'messages');
    await captureScreen(page, 'cli/matrix-permissions.png');
    await choosePermission(dialog, 'user', 'Insert');
    await setCustomCheck(dialog, { author_id: { _eq: AUTHOR_ID } });
    await dialog.getByRole('checkbox', { name: 'text', exact: true }).check();
    await dialog
      .getByRole('combobox')
      .filter({ hasText: 'Select column' })
      .click();
    await page.getByRole('option', { name: 'author_id', exact: true }).click();
    await dialog
      .getByRole('combobox')
      .filter({ hasText: 'Select value' })
      .click();
    await page.getByRole('option', { name: AUTHOR_ID, exact: true }).click();
    await dialog
      .getByText('Row insert permissions', { exact: true })
      .evaluate((section) => section.scrollIntoView({ block: 'start' }));
    await expect(dialog.getByLabel('With custom check')).toBeInViewport();
    await expect(
      dialog.getByRole('combobox').filter({ hasText: AUTHOR_ID }).last(),
    ).toBeInViewport();
    await captureAndSavePermission(dialog, 'cli/insert-permissions.png');

    const metadata = await readFile(
      path.join(
        projectDir,
        'nhost/metadata/databases/default/tables/public_messages.yaml',
      ),
      'utf8',
    );
    expect(metadata).toContain('role: user');
    expect(metadata.toLowerCase()).toContain('author_id: x-hasura-user-id');
  });
});

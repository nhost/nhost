import type { Locator, Page } from '@playwright/test';
import { expect } from '@playwright/test';
import {
  createTrackedTable,
  openDashboard,
  readGuideSnippet,
  runDashboardSQL,
} from '@/e2e/docs-screenshots/dashboard-capture';

export const DOWNLOAD_RULE_CAPTURE_HEIGHT = 1530;
export const USER_ID = 'X-Hasura-User-Id';
export const OWN_MEMBERSHIP = { user_id: { _eq: USER_ID } };
export const COMMUNITY_MEMBER = { community: { members: OWN_MEMBERSHIP } };
export const OWN_FILE = { uploaded_by_user_id: { _eq: USER_ID } };
export const COMMUNITY_DOWNLOAD = {
  _or: [
    { _and: [OWN_FILE, { bucket_id: { _in: ['default', 'personal'] } }] },
    { community_files: COMMUNITY_MEMBER },
  ],
};

export async function createCommunityTables(page: Page) {
  const sql = await readGuideSnippet(
    'products/storage/guides/permissions-and-relationships.mdx',
    /^([ \t]*)```sql\r?\n(\1-- Communities\r?\n[\s\S]+?)^\1```$/m,
  );
  await createTrackedTable(page, sql);
  await page.getByRole('link', { name: 'Table editor & Browser' }).click();
}

export async function dropCommunityTables(page: Page) {
  await openDashboard(page);
  await runDashboardSQL(
    page,
    'DROP TABLE IF EXISTS public.community_files, public.community_members, public.communities CASCADE;',
    { cascade: true },
  );
}

export async function selectDatabaseSchema(page: Page, schema: string) {
  await page
    .getByRole('combobox')
    .filter({
      has: page.getByText('schema.', { exact: true }),
    })
    .click();
  await page
    .getByRole('option')
    .filter({
      has: page.getByText(schema, { exact: true }),
    })
    .click();
}

export async function openRelationships(page: Page, table: string) {
  await page.getByRole('link', { name: table, exact: true }).click();
  await page.getByTestId(`table-management-menu-${table}`).click();
  await page.getByRole('menuitem', { name: 'Edit Relationships' }).click();
  const dialog = page.getByRole('dialog', { name: 'Edit Relationships' });
  await expect(
    dialog.getByRole('heading', { name: 'Suggested Relationships' }),
  ).toBeVisible();
  return dialog;
}

export async function closeRelationships(dialog: Locator) {
  await dialog.getByRole('button', { name: 'Back', exact: true }).click();
  await expect(dialog).toBeHidden();
}

export async function addSuggestedRelationship(
  dialog: Locator,
  suggestion: string,
  name = suggestion,
) {
  const page = dialog.page();
  await dialog
    .getByRole('row')
    .filter({ has: page.getByRole('cell', { name: suggestion, exact: true }) })
    .getByRole('button', { name: 'Add', exact: true })
    .click();
  const form = page.getByRole('dialog', { name: 'Add Suggested Relationship' });
  await form.getByLabel('Relationship Name', { exact: true }).fill(name);
  await form
    .getByRole('button', { name: 'Create Relationship', exact: true })
    .click();
  await expect(form).toBeHidden();
  await expect(
    dialog.getByRole('table').first().getByRole('cell', { name, exact: true }),
  ).toBeVisible();
}

export async function openStoragePermissions(page: Page) {
  await page.getByRole('link', { name: 'Storage', exact: true }).click();
  await page.getByRole('button', { name: 'Permissions', exact: true }).click();
  const dialog = page.getByRole('dialog', {
    name: 'Permissions for storage files',
  });
  await expect(dialog.getByRole('table')).toBeVisible();
  return dialog;
}

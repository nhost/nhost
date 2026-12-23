import type { Locator } from '@playwright/test';
import { test } from '@playwright/test';
import {
  captureAndSavePermission,
  choosePermission,
  createTrackedTable,
  openDashboard,
  readGuideSnippet,
  setCustomCheck,
} from '@/e2e/docs-screenshots/dashboard-capture';

const USER_ID = 'X-Hasura-User-Id';
const EDITABLE_TODO_COLUMNS = ['title', 'details', 'completed'];
const OWN_TODO = { user_id: { _eq: USER_ID } };

async function selectTodoColumns(dialog: Locator) {
  for (const name of EDITABLE_TODO_COLUMNS) {
    await dialog.getByRole('checkbox', { name, exact: true }).check();
  }
}

test('capture GraphQL operations setup', async ({ page }) => {
  await test.step('Create and track the todos table', async () => {
    await openDashboard(page);
    const sql = await readGuideSnippet(
      'getting-started/tutorials/react/4-graphql-operations.mdx',
      /^([ \t]*)```sql\r?\n(CREATE TABLE public\.todos \([\s\S]+?)^\1```$/m,
    );
    await createTrackedTable(page, sql, 'tutorials/todos/1.png');
  });

  await test.step('Configure the user role for todos', async () => {
    await page.getByRole('link', { name: 'Table editor & Browser' }).click();
    await page.getByRole('link', { name: 'todos', exact: true }).click();
    await page.getByTestId('table-management-menu-todos').click();
    await page.getByRole('menuitem', { name: 'Edit Permissions' }).click();

    const dialog = page.getByRole('dialog', { name: /permissions for todos/i });
    await choosePermission(dialog, 'user', 'Insert');
    await dialog.getByLabel('Without any checks').check();
    await selectTodoColumns(dialog);
    await dialog
      .getByRole('combobox')
      .filter({ hasText: 'Select column' })
      .click();
    await page.getByRole('option', { name: 'user_id', exact: true }).click();
    await dialog
      .getByRole('combobox')
      .filter({ hasText: 'Select value' })
      .click();
    await page.getByRole('option', { name: USER_ID, exact: true }).click();
    await captureAndSavePermission(dialog, 'tutorials/todos/2.png');

    await choosePermission(dialog, 'user', 'Select');
    await setCustomCheck(dialog, OWN_TODO);
    await dialog
      .getByRole('button', { name: 'Select All', exact: true })
      .click();
    await captureAndSavePermission(dialog, 'tutorials/todos/3.png');

    await choosePermission(dialog, 'user', 'Update');
    await setCustomCheck(dialog, OWN_TODO);
    await selectTodoColumns(dialog);
    await captureAndSavePermission(dialog, 'tutorials/todos/4.png');

    await choosePermission(dialog, 'user', 'Delete');
    await setCustomCheck(dialog, OWN_TODO);
    await captureAndSavePermission(dialog, 'tutorials/todos/5.png');
    await dialog.getByRole('button', { name: 'Close', exact: true }).click();
  });
});

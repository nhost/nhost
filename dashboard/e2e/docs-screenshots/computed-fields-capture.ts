import type { Locator, Page } from '@playwright/test';
import { expect } from '@playwright/test';
import {
  choosePermission,
  openTablePermissions,
} from '@/e2e/docs-screenshots/dashboard-capture';

export async function openComputedFields(page: Page, table: string) {
  await page.getByRole('link', { name: 'Table editor & Browser' }).click();
  await page.getByRole('link', { name: table, exact: true }).click();
  await page.getByTestId(`table-management-menu-${table}`).click();
  await page.getByRole('menuitem', { name: /Edit GraphQL$/ }).click();
  const dialog = page.getByRole('dialog', {
    name: `Edit GraphQL settings for ${table} table`,
  });
  const section = dialog.getByRole('heading', {
    name: 'Computed Fields',
    exact: true,
  });
  await section.scrollIntoViewIfNeeded();
  await expect(dialog.getByTestId('add-computed-field-trigger')).toBeEnabled();
  return dialog;
}

export async function openComputedFieldForm(dialog: Locator) {
  await dialog.getByTestId('add-computed-field-trigger').click();
  const form = dialog.getByTestId('add-computed-field-panel');
  await form
    .getByLabel('Computed Field Name', { exact: true })
    .scrollIntoViewIfNeeded();
  return form;
}

export async function selectComputedFieldSchema(form: Locator) {
  const schema = form.getByRole('combobox', {
    name: 'Function Schema',
    exact: true,
  });
  if ((await schema.innerText()).trim() !== 'public') {
    await schema.click();
    await form
      .page()
      .getByRole('option', { name: 'public', exact: true })
      .click();
  }
}

export async function saveComputedField(
  form: Locator,
  dialog: Locator,
  name: string,
) {
  await form.getByRole('button', { name: 'Add', exact: true }).click();
  await expect(form).toBeHidden();
  await expect(dialog.getByTestId(`edit-computed-field-${name}`)).toBeVisible();
}

export async function grantComputedFieldSelect(
  page: Page,
  table: string,
  role: string,
  fields: string[],
) {
  const dialog = await openTablePermissions(page, table);
  await choosePermission(dialog, role, 'Select');
  await dialog.getByLabel('Without any checks').check();
  for (const field of fields) {
    await expect(
      dialog.getByRole('checkbox', { name: field, exact: true }),
    ).toBeVisible();
  }
  await dialog.getByRole('button', { name: 'Select All', exact: true }).click();
  for (const field of fields) {
    await expect(
      dialog.getByRole('checkbox', { name: field, exact: true }),
    ).toBeChecked();
  }
  await dialog.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(dialog.getByRole('table')).toBeVisible();
  await dialog.getByRole('button', { name: 'Close', exact: true }).click();
  await expect(dialog).toBeHidden();
}

import { expect, test } from '@playwright/test';
import {
  captureScreen,
  graphqlUrl,
  openDashboard,
} from '@/e2e/docs-screenshots/dashboard-capture';

const SCHEMA = 'payments_api';

test('capture adding and customizing a real remote schema', async ({
  page,
  request,
}) => {
  await openDashboard(page);
  await page.getByRole('link', { name: 'GraphQL', exact: true }).click();
  await page.getByRole('link', { name: 'Remote Schemas', exact: true }).click();
  const newSchema = page
    .getByRole('button', { name: /new remote schema/i })
    .first();
  await expect(newSchema).toBeVisible();
  await captureScreen(page, 'graphql/remote-schemas-create.png');
  await newSchema.click();
  const form = page.getByRole('dialog', {
    name: /create a new remote schema/i,
  });
  await form.getByPlaceholder(/remote schema name/i).fill(SCHEMA);
  await form
    .getByPlaceholder(/graphql-service\.example\.com/i)
    .fill('http://functions:3000/payments-schema');
  await form
    .getByRole('button', { name: /add graphql customization/i })
    .click();
  await form
    .locator('[name="definition.customization.root_fields_namespace"]')
    .fill('payments');
  const prefix = form.locator('[name="definition.customization.type_prefix"]');
  await prefix.fill('Payments_');
  await prefix.scrollIntoViewIfNeeded();
  await captureScreen(page, 'graphql/remote-schemas-customizations.png');
  await form.getByRole('button', { name: 'Create', exact: true }).click();
  const schemaLink = page.getByRole('link', { name: SCHEMA, exact: true });
  await expect(schemaLink).toBeVisible({ timeout: 15_000 });

  await page
    .getByRole('navigation', { name: 'GraphQL section navigation' })
    .getByRole('link', { name: 'Settings', exact: true })
    .click();
  await page
    .getByRole('link', { name: 'Access and tooling', exact: true })
    .click();
  const enabled = page.getByRole('switch', {
    name: 'Toggle Remote Schema Permissions',
  });
  await expect(enabled).toBeChecked();
  await enabled.evaluate((control) =>
    control.scrollIntoView({ block: 'center' }),
  );
  await captureScreen(page, 'graphql/remote-schemas-settings-permissions.png');

  await page.getByRole('link', { name: 'Remote Schemas', exact: true }).click();
  await schemaLink.click();
  await page
    .getByRole('button', { name: 'Remote schema options', exact: true })
    .click();
  const permissions = page.getByRole('menuitem', { name: 'Edit Permissions' });
  await expect(permissions).toBeVisible();
  await captureScreen(page, 'graphql/remote-schemas-permissions-edit.png');
  await permissions.click();
  const cell = page
    .getByRole('row')
    .filter({ has: page.getByRole('cell', { name: 'public', exact: true }) })
    .getByRole('button');
  await expect(cell).toBeVisible();
  await captureScreen(page, 'graphql/remote-schemas-permissions-cell.png');
  await cell.click();
  await page.getByRole('checkbox', { name: 'getInvoice', exact: true }).check();
  const preset = page.getByPlaceholder('preset value');
  await preset.fill('demo-invoice');
  await captureScreen(page, 'graphql/remote-schemas-permissions-roles.png');
  await page.getByRole('button', { name: 'Insert preset expression' }).click();
  await expect(page.getByText('Insert literal', { exact: true })).toBeVisible();
  await captureScreen(
    page,
    'graphql/remote-schemas-permissions-preset-dropdown.png',
  );
  await page.keyboard.press('Escape');
  await page
    .getByRole('button', { name: 'Save Permissions', exact: true })
    .click();
  await expect(cell).toBeVisible();

  const response = await request.post(graphqlUrl(), {
    data: { query: '{ payments { getInvoice { id total } } }' },
  });
  expect(response.ok()).toBe(true);
  expect(await response.json()).toEqual({
    data: { payments: { getInvoice: { id: 'demo-invoice', total: 25 } } },
  });
});

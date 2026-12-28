import { expect, test } from '@playwright/test';
import {
  grantComputedFieldSelect,
  openComputedFieldForm,
  openComputedFields,
  saveComputedField,
  selectComputedFieldSchema,
} from '@/e2e/docs-screenshots/computed-fields-capture';
import {
  captureScreen,
  createTrackedTable,
  graphqlUrl,
  openDashboard,
  readGuideSnippet,
  runDashboardSQL,
  withCaptureHeight,
} from '@/e2e/docs-screenshots/dashboard-capture';

const FIELD = 'discounted_price';
const DISCOUNT_FUNCTION = 'product_discounted_price';

test.afterEach(async ({ page }) => {
  await openDashboard(page);
  await runDashboardSQL(page, 'DROP TABLE IF EXISTS public.products CASCADE;', {
    cascade: true,
  });
});

test('capture computed field setup and verify an inline SQL function', async ({
  page,
  request,
}) => {
  await openDashboard(page);
  await createTrackedTable(
    page,
    `CREATE TABLE public.products (id int PRIMARY KEY, name text NOT NULL, price numeric NOT NULL);
     INSERT INTO public.products VALUES (1, 'Desk lamp', 80);`,
  );
  const dialog = await openComputedFields(page, 'products');
  await expect(
    dialog.getByText('No computed fields yet', { exact: true }),
  ).toBeVisible();
  await captureScreen(page, 'graphql/computed-fields-section.png');
  const form = await openComputedFieldForm(dialog);
  await form.scrollIntoViewIfNeeded();
  await expect(
    form.getByRole('button', { name: 'Add', exact: true }),
  ).toBeInViewport();
  await captureScreen(page, 'graphql/computed-fields-new.png');
  await form.getByLabel('Computed Field Name', { exact: true }).fill(FIELD);
  await form
    .getByLabel('Comment', { exact: true })
    .fill('Price after applying a percentage discount');
  await selectComputedFieldSchema(form);
  await form
    .getByRole('combobox', { name: 'Function Name', exact: true })
    .click();
  await page
    .getByPlaceholder('Search or type a new function name...')
    .fill(DISCOUNT_FUNCTION);
  await page.getByTestId('computed-field-new-function-action').click();

  const sql = await readGuideSnippet(
    'products/graphql/computed-fields.mdx',
    /^([ \t]*)```sql\r?\n(\1CREATE OR REPLACE FUNCTION public\.product_discounted_price\([\s\S]+?)^\1```$/m,
  );
  const editor = form.getByRole('textbox', { name: 'SQL editor', exact: true });
  await editor.fill(sql);
  await editor.press('ArrowLeft');
  const run = form.getByRole('button', { name: 'Run', exact: true });
  await withCaptureHeight(page, 1150, async () => {
    await form.evaluate((panel) => panel.scrollIntoView({ block: 'center' }));
    await expect(run).toBeInViewport();
    await expect(
      form.getByLabel('Computed Field Name', { exact: true }),
    ).toBeInViewport();
    await captureScreen(page, 'graphql/computed-fields-function-preview.png');
    await run.click();
    await expect(
      form.getByText('Success, no rows returned', { exact: true }),
    ).toBeVisible();
    await saveComputedField(form, dialog, FIELD);
  });
  await dialog
    .getByTestId(`edit-computed-field-${FIELD}`)
    .scrollIntoViewIfNeeded();
  await expect(
    dialog.getByTestId(`delete-computed-field-${FIELD}`),
  ).toBeInViewport();
  await captureScreen(page, 'graphql/computed-fields-row-actions.png');
  await dialog.getByRole('button', { name: 'Close', exact: true }).click();
  await expect(dialog).toBeHidden();

  await grantComputedFieldSelect(page, 'products', 'public', [FIELD]);
  const response = await request.post(graphqlUrl(), {
    data: {
      query:
        '{ products { name discounted_price(args: { discount_pct: 25 }) } }',
    },
  });
  expect(response.ok()).toBe(true);
  expect(await response.json()).toEqual({
    data: { products: [{ name: 'Desk lamp', discounted_price: 60 }] },
  });
});

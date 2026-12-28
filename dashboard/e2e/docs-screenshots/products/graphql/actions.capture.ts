import { expect } from '@playwright/test';
import { testWithMetadataCleanup } from '@/e2e/docs-screenshots/capture-metadata';
import {
  captureScreen,
  centerForCapture,
  createTrackedTable,
  graphqlUrl,
  openDashboard,
  readGuideSnippet,
  runPlaygroundQuery,
  selectOption,
  withCaptureHeight,
} from '@/e2e/docs-screenshots/dashboard-capture';

const test = testWithMetadataCleanup(
  'DROP TABLE IF EXISTS public.payment_receipts CASCADE;',
);

const IMAGES = 'products/graphql/actions';
const PERMISSIONS_IMAGES = 'products/graphql/permissions/examples';
const ACTION = 'processPayment';
const WEBHOOK = 'http://functions:3000/process-payment';
const GUIDE = 'products/graphql/actions.mdx';

test('capture creating an Action and allowing a role to call it', async ({
  page,
  request,
}) => {
  await openDashboard(page);
  await page.getByRole('link', { name: 'GraphQL', exact: true }).click();
  await page.getByRole('link', { name: 'Actions', exact: true }).click();
  const newAction = page
    .getByRole('button', { name: 'New Action', exact: true })
    .first();
  await expect(newAction).toBeVisible();
  await captureScreen(page, `${IMAGES}/new-action.png`);
  await newAction.click();

  const form = page.getByRole('dialog', { name: 'Create a New Action' });
  const definition = await readGuideSnippet(
    GUIDE,
    /^([ \t]*)```graphql\r?\n(\1type Mutation \{[\s\S]+?)^\1```$/m,
  );
  await form
    .getByRole('textbox', { name: 'Action Definition', exact: true })
    .fill(definition);
  await captureScreen(page, `${IMAGES}/action-definition.png`);
  const types = await readGuideSnippet(
    GUIDE,
    /^([ \t]*)```graphql\r?\n(\1input PaymentInput \{[\s\S]+?)^\1```$/m,
  );
  const typeEditor = form.getByRole('textbox', {
    name: 'Type Configuration',
    exact: true,
  });
  await typeEditor.fill(types);
  await typeEditor.scrollIntoViewIfNeeded();
  await captureScreen(page, `${IMAGES}/type-configuration.png`);
  await form
    .getByLabel('Comment', { exact: true })
    .fill('Process a payment and return the transaction result.');
  await form.getByLabel(/Webhook URL or template/).fill(WEBHOOK);
  await form.getByLabel(/Timeout \(seconds\)/).scrollIntoViewIfNeeded();
  await captureScreen(page, `${IMAGES}/handler-and-options.png`);
  await form
    .getByRole('button', { name: 'Headers Settings', exact: true })
    .click();
  const forwarding = form.getByRole('switch', {
    name: /Forward client headers/,
  });
  await centerForCapture(forwarding);
  await captureScreen(page, `${IMAGES}/header-settings.png`);
  await form
    .getByRole('button', { name: 'Headers Settings', exact: true })
    .click();
  await form
    .getByRole('button', { name: 'Request & Response Options', exact: true })
    .click();
  await form.getByRole('button', { name: 'Add Options Transform' }).click();
  const method = form.getByRole('radio', { name: 'PUT', exact: true });
  await method.check();
  const preview = form.getByText(WEBHOOK, { exact: true });
  await expect(preview).toBeVisible();
  await centerForCapture(method);
  await expect(preview).toBeInViewport({ ratio: 1 });
  await captureScreen(page, `${IMAGES}/request-and-response-options.png`);
  await form.getByRole('button', { name: 'Add Payload Transform' }).click();
  await selectOption(form, 'Transform Type', 'application/json');
  const sample = form.getByRole('textbox', { name: /Sample Input/i });
  await sample.fill(
    JSON.stringify(
      { input: { input: { orderId: 'demo', amount: 25, currency: 'USD' } } },
      null,
      2,
    ),
  );
  const payload = form.getByRole('textbox', {
    name: 'Request Body Transform JSON Template',
  });
  await payload.fill(
    '{ "order": {{ $body.input.input.orderId }}, "total": {{ $body.input.input.amount }} }',
  );
  const payloadPreview = form.getByRole('textbox', {
    name: 'Transformed Request Body',
  });
  await expect(payloadPreview).toHaveValue(/"order": "demo"/);
  // Don't depend on when the select restores focus after its menu closes.
  await form
    .getByRole('combobox', { name: 'Transform Type', exact: true })
    .focus();
  await withCaptureHeight(page, 1300, async () => {
    await payload.evaluate((field) =>
      field.scrollIntoView({ block: 'center' }),
    );
    await expect(sample).toBeInViewport();
    await captureScreen(page, `${IMAGES}/payload-transform.png`);
  });
  await form.getByRole('button', { name: 'Add Response Transform' }).click();
  const responseTemplate = form.getByRole('textbox', {
    name: 'Response Body Transform Template',
  });
  await responseTemplate.fill(
    '{ "transactionId": {{ $body.id }}, "status": {{ $body.state }} }',
  );
  await responseTemplate.evaluate((field) =>
    field.scrollIntoView({ block: 'center' }),
  );
  await captureScreen(page, `${IMAGES}/response-transform.png`);
  await form.getByRole('button', { name: 'Create', exact: true }).click();

  await expect(page.getByRole('heading', { name: ACTION })).toBeVisible();
  await expect(
    page.getByText('Request Transform Configuration', { exact: true }),
  ).toBeVisible();
  await captureScreen(page, `${IMAGES}/viewing-an-action.png`);
  await captureScreen(page, `${PERMISSIONS_IMAGES}/actions-section.png`);
  await page.getByTestId(`action-menu-${ACTION}`).click();
  const permissions = page.getByRole('menuitem', { name: 'Edit Permissions' });
  await expect(permissions).toBeVisible();
  await captureScreen(
    page,
    `${PERMISSIONS_IMAGES}/actions-edit-permissions.png`,
  );
  await permissions.click();
  const dialog = page.getByRole('dialog', {
    name: /permissions for.*processPayment/i,
  });
  const permissionCell = dialog
    .getByRole('group', { name: 'public', exact: true })
    .getByRole('button');
  await expect(permissionCell).toBeVisible();
  await captureScreen(
    page,
    `${PERMISSIONS_IMAGES}/actions-permissions-table.png`,
  );

  // Public access here is confined to the disposable fixture, which does not process payments.
  await permissionCell.click();
  await dialog.getByRole('button', { name: 'Allow', exact: true }).click();
  await expect(permissionCell).toHaveAttribute('aria-expanded', 'false');
  await expect(permissionCell).toHaveAccessibleName('Full permission');
  const response = await request.post(graphqlUrl(), {
    data: {
      query: `mutation {
    processPayment(input: {orderId: "demo", amount: 25, currency: "USD"}) { transactionId status }
  }`,
    },
  });
  expect(response.ok()).toBe(true);
  expect(await response.json()).toEqual({
    data: {
      processPayment: { transactionId: 'demo-transaction', status: 'approved' },
    },
  });

  await dialog.getByRole('button', { name: 'Cancel', exact: true }).click();
  await page
    .getByRole('link', { name: 'Custom Types Editor', exact: true })
    .click();
  const customTypes = page.getByRole('textbox', {
    name: 'Custom types SDL editor',
    exact: true,
  });
  await expect(customTypes).toBeVisible();
  await expect(customTypes).toContainText('input PaymentInput');
  await captureScreen(page, `${IMAGES}/custom-types-editor.png`);

  await createTrackedTable(
    page,
    `
    CREATE TABLE public.payment_receipts (transaction_id text PRIMARY KEY, label text NOT NULL);
    INSERT INTO public.payment_receipts VALUES ('demo-transaction', 'Email receipt');
  `,
  );
  await page.getByRole('link', { name: 'GraphQL', exact: true }).click();
  await page.getByRole('link', { name: 'Actions', exact: true }).click();
  await page.getByRole('link', { name: ACTION, exact: true }).click();
  await page.getByTestId(`action-menu-${ACTION}`).click();
  const relationships = page.getByRole('menuitem', {
    name: 'Edit Relationships',
  });
  await expect(relationships).toBeVisible();
  await captureScreen(page, `${IMAGES}/edit-relationships.png`);
  await relationships.click();
  await page.getByRole('button', { name: 'Relationship', exact: true }).click();
  const relationship = page.getByRole('dialog', {
    name: 'Create Relationship',
    exact: true,
  });
  await relationship
    .getByLabel('Relationship Name', { exact: true })
    .fill('receipt');
  await selectOption(relationship, 'Schema', 'public');
  await selectOption(relationship, 'Table', 'payment_receipts');
  await relationship
    .getByRole('button', { name: 'Add New Mapping', exact: true })
    .click();
  await relationship.getByTestId('fieldMapping.0.sourceField').click();
  await page
    .getByRole('option', { name: 'transactionId', exact: true })
    .click();
  const referenceColumn = relationship.getByTestId(
    'fieldMapping.0.referenceColumn',
  );
  await referenceColumn.click();
  await page
    .getByRole('option', { name: 'transaction_id', exact: true })
    .click();
  await expect(referenceColumn).toHaveAttribute('aria-expanded', 'false');
  await expect(referenceColumn).toHaveText('transaction_id');
  // Wait for the select to restore focus before removing its focus ring.
  await expect(referenceColumn).toBeFocused();
  await referenceColumn.blur();
  await expect(referenceColumn).not.toBeFocused();
  await captureScreen(page, `${IMAGES}/create-relationship.png`);
  await relationship
    .getByRole('button', { name: 'Create Relationship', exact: true })
    .click();
  await expect(relationship).toBeHidden();
  await page.keyboard.press('Escape');
  await page.getByRole('link', { name: 'Playground', exact: true }).click();
  expect(
    await runPlaygroundQuery(
      page,
      `mutation {
    processPayment(input: {orderId: "demo", amount: 25, currency: "USD"}) {
      transactionId
      receipt { label }
    }
  }`,
      ACTION,
    ),
  ).toEqual({
    data: {
      processPayment: {
        transactionId: 'demo-transaction',
        receipt: { label: 'Email receipt' },
      },
    },
  });
});

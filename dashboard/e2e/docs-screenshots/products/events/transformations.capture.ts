import { expect, test } from '@playwright/test';
import {
  captureScreen,
  centerForCapture,
  createTrackedTable,
  openDashboard,
  readGuideSnippet,
  runDashboardSQL,
  selectOption,
  withCaptureHeight,
} from '@/e2e/docs-screenshots/dashboard-capture';

const TRIGGER = 'notify_about_article';
const WEBHOOK = 'http://functions:3000/events/community-updated';

const SAMPLE_EVENT = {
  event: {
    op: 'MANUAL',
    data: { old: null, new: { id: 1, title: 'Release notes' } },
  },
  table: { schema: 'public', name: 'articles' },
  trigger: { name: TRIGGER },
};

test.afterEach(async ({ page }) => {
  await openDashboard(page);
  await runDashboardSQL(page, 'DROP TABLE IF EXISTS public.articles;', {
    cascade: true,
  });
});

test('capture event retry, webhook headers, and request transformations', async ({
  page,
}) => {
  await openDashboard(page);
  await createTrackedTable(
    page,
    `
    CREATE TABLE public.articles (id int PRIMARY KEY, title text NOT NULL);
    INSERT INTO public.articles VALUES (1, 'Release notes');
  `,
  );
  await page.getByRole('link', { name: 'Events', exact: true }).click();
  await page
    .getByRole('button', { name: /(?:new|create) event trigger/i })
    .first()
    .click();
  const form = page.getByRole('dialog', { name: 'Create a New Event Trigger' });
  await form.getByPlaceholder('trigger_name').fill(TRIGGER);
  await selectOption(form, 'Data Source', 'default');
  await selectOption(form, 'Schema', 'public');
  await selectOption(form, 'Table', 'articles');
  await form.getByLabel(/^manual$/i).check();
  await form.getByLabel('Webhook URL or template').fill(WEBHOOK);

  const retry = form.getByRole('button', {
    name: 'Retry and Headers Settings',
  });
  await retry.click();
  const retries = form.getByRole('spinbutton', { name: 'Number of Retries' });
  await retries.fill('3');
  await centerForCapture(retry);
  // Leave room above the retry settings for the source, schema, and table.
  await form.locator('form').evaluate((element) => {
    element.scrollBy({ top: -80, behavior: 'instant' });
  });
  await expect(form.getByRole('combobox', { name: 'Table' })).toBeInViewport({
    ratio: 1,
  });
  await expect(retries).toBeInViewport({ ratio: 1 });
  await captureScreen(page, 'events/retry-configuration.png');

  await form.getByTestId('add-header-button').click();
  await form.getByPlaceholder('Header name').fill('nhost-webhook-secret');
  await form
    .getByRole('combobox')
    .filter({ hasText: /^Value$/ })
    .click();
  await page.getByRole('option', { name: 'Env Var', exact: true }).click();
  const header = form.getByPlaceholder('Env variable');
  await header.fill('NHOST_WEBHOOK_SECRET');
  await centerForCapture(header);
  await captureScreen(page, 'events/additional-headers.png');
  await retry.click();

  await form.getByRole('button', { name: 'Configure Transformation' }).click();
  const addOptions = form.getByRole('button', {
    name: 'Add Options Transform',
  });
  // Let the accordion finish expanding before adding fields that change its height.
  await centerForCapture(addOptions);
  await addOptions.click();
  await form.getByRole('radio', { name: 'PUT', exact: true }).check();
  const params = form.getByRole('heading', { name: 'Key Value Query Params' });
  await form.getByRole('button', { name: 'Add query parameter' }).click();
  await form.getByPlaceholder('Key', { exact: true }).fill('source');
  await form.getByPlaceholder('Value', { exact: true }).fill('articles');
  await centerForCapture(params);
  await captureScreen(page, 'events/transformations-request-options.png');

  await form.getByRole('button', { name: 'Add Payload Transform' }).click();
  const sample = form.getByRole('textbox', { name: /Sample Input/i });
  await sample.fill(JSON.stringify(SAMPLE_EVENT, null, 2));
  await selectOption(form, 'Transform Type', 'application/json');
  const template = form.getByRole('textbox', {
    name: 'Request Body Transform JSON Template',
  });
  const preview = form.getByRole('textbox', {
    name: 'Transformed Request Body',
  });
  await withCaptureHeight(page, 1300, async () => {
    await template.fill('{ "title": {{ $body.event.data.new.title }} }');
    await expect(preview).toHaveValue(/Release notes/);
    await template.evaluate((field) =>
      field.scrollIntoView({ block: 'center' }),
    );
    await expect(preview).toBeInViewport();
    await captureScreen(page, 'events/transformations-payload.png');
    const slack = await readGuideSnippet(
      'products/events/transformations.mdx',
      /^([ \t]*)```json\r?\n(\1\{[\s\S]+?)^\1```$/m,
    );
    await template.fill(slack);
    await expect(preview).toHaveValue(/Row MANUAL in articles/);
    await captureScreen(page, 'events/transformations-slack-example.png');
  });

  await form.getByRole('button', { name: 'Create', exact: true }).click();
  await expect(
    page.getByRole('heading', { name: TRIGGER, exact: true }),
  ).toBeVisible();
  await page.getByRole('link', { name: 'Database', exact: true }).click();
  await page.getByRole('link', { name: 'articles', exact: true }).click();
  await page
    .getByRole('row', { name: /Release notes/ })
    .getByRole('checkbox')
    .check();
  await page.getByText('Invoke Event Trigger', { exact: true }).click();
  await page.getByRole('menuitem', { name: TRIGGER, exact: true }).click();
  const log = page.getByRole('dialog', { name: 'Invocation Log Details' });
  await expect(log.getByText('200', { exact: true }).first()).toBeVisible({
    timeout: 30_000,
  });
  await expect(log.getByText(/Row MANUAL in articles/)).toBeVisible();
});

import { faker } from '@faker-js/faker';
import type { Page } from '@playwright/test';
import { snakeCase } from 'snake-case';
import { TEST_ORGANIZATION_SLUG, TEST_PROJECT_SUBDOMAIN } from '@/e2e/env';
import { expect, test } from '@/e2e/fixtures/auth-hook';
import { cleanupTriggerTestIfNeeded } from '@/e2e/utils';

const cronTriggersRoute = `/orgs/${TEST_ORGANIZATION_SLUG}/projects/${TEST_PROJECT_SUBDOMAIN}/events/cron-jobs`;
const cronTriggerName = `e2e_dashboard_cron_${snakeCase(faker.lorem.words(2)).slice(0, 16)}`;

test.beforeAll(async () => {
  await cleanupTriggerTestIfNeeded('cron');
});

async function fillBasicFields({
  page,
  triggerName,
}: {
  page: Page;
  triggerName: string;
}) {
  await page.getByPlaceholder('cron_trigger_name').fill(triggerName);
  await page
    .getByRole('textbox', { name: 'Description', exact: true })
    .fill('E2E test cron trigger');
  await page
    .getByPlaceholder('Paste a URL or search your functions')
    .fill(
      `https://${TEST_PROJECT_SUBDOMAIN}.hasura.eu-central-1.staging.nhost.run/healthz`,
    );

  const dialog = page.getByRole('dialog');
  const scheduleInput = dialog.getByRole('textbox', {
    name: 'Schedule',
    exact: true,
  });
  await dialog
    .getByRole('button', { name: 'Every 5 minutes', exact: true })
    .click();
  await expect(scheduleInput).toHaveValue('*/5 * * * *');

  // Prevent a leaked trigger from firing every five minutes if cleanup fails.
  await scheduleInput.fill('0 0 1 1 *');
  await expect(scheduleInput).toHaveValue('0 0 1 1 *');

  await page.getByPlaceholder(/John Doe/i).fill('{"key": "value"}');
}

async function deleteCronTrigger({
  page,
  triggerName,
}: {
  page: Page;
  triggerName: string;
}) {
  await expect(
    page.getByRole('heading', { name: triggerName, exact: true }),
  ).toBeVisible();
  await page.getByRole('button', { name: 'Delete job', exact: true }).click();

  await expect(
    page.getByRole('heading', { name: /delete webhook job/i }),
  ).toBeVisible();

  await page.getByRole('button', { name: /^delete$/i }).click();

  await page.waitForSelector(
    'div:has-text("Webhook job deleted successfully.")',
  );

  await page.waitForURL(cronTriggersRoute);
}

test('should create and delete a cron trigger with transforms', async ({
  authenticatedNhostPage: page,
}) => {
  await page.goto(cronTriggersRoute);
  await page.waitForURL(cronTriggersRoute);

  await page.getByRole('button', { name: /new webhook job/i }).click();
  await expect(
    page.getByRole('dialog', { name: 'Create webhook job', exact: true }),
  ).toBeVisible();

  await fillBasicFields({ page, triggerName: cronTriggerName });

  await page.getByRole('tab', { name: 'Delivery', exact: true }).click();

  await page.getByPlaceholder(/number of retries/i).fill('3');
  await page.getByPlaceholder(/retry interval/i).fill('15');
  await page.getByPlaceholder(/timeout.*60/i).fill('30');
  await page.getByPlaceholder(/tolerance/i).fill('3600');

  await page.getByTestId('add-header-button').click();
  await page.getByPlaceholder('Header name').fill('X-Custom-Header');
  await page.getByPlaceholder('Header value').fill('test-value');

  await page.getByRole('tab', { name: 'Request', exact: true }).click();

  await page.getByRole('switch', { name: 'Transform request options' }).click();
  await page.getByRole('combobox', { name: 'Request method' }).click();
  await page.getByRole('option', { name: 'PUT', exact: true }).click();
  await page.getByPlaceholder('/path (optional)').fill('/api/webhook');

  await page.getByRole('tab', { name: 'Payload', exact: true }).click();
  await page.getByRole('switch', { name: 'Transform payload' }).click();

  await page.getByRole('button', { name: /^create$/i }).click();

  await page.waitForURL(`${cronTriggersRoute}/webhook/${cronTriggerName}`);
  await page.waitForSelector(
    'div:has-text("The webhook job has been created successfully.")',
  );

  await deleteCronTrigger({ page, triggerName: cronTriggerName });
});

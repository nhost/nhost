import { expect, test } from '@playwright/test';
import {
  captureAndSavePermission,
  captureScreen,
  choosePermission,
  openDashboard,
  openTablePermissions,
  setCustomCheck,
  withCaptureHeight,
} from '@/e2e/docs-screenshots/dashboard-capture';

const IMAGES = 'products/auth/oauth2';
const OWNER = 'X-Hasura-User-Id';
const WRITABLE_COLUMNS = [
  'client_secret_hash',
  'redirect_uris',
  'scopes',
  'metadata',
];
const READABLE_COLUMNS = [
  'client_id',
  'redirect_uris',
  'scopes',
  'metadata',
  'created_by',
  'created_at',
  'updated_at',
];

const PERMISSIONS = [
  { action: 'Insert', columns: WRITABLE_COLUMNS },
  { action: 'Select', columns: READABLE_COLUMNS },
  { action: 'Update', columns: WRITABLE_COLUMNS },
  { action: 'Delete', columns: [] },
];

test('capture OAuth2 client creation and owner-scoped permissions', async ({
  page,
}) => {
  await openDashboard(page);
  await page.getByRole('link', { name: 'Auth', exact: true }).click();
  await page.getByRole('link', { name: 'OAuth2 Clients', exact: true }).click();
  await page
    .getByRole('button', { name: 'Create Client', exact: true })
    .first()
    .click();
  const client = page.getByRole('dialog', {
    name: 'Create OAuth2 Client',
    exact: true,
  });
  await client
    .getByLabel('Description', { exact: true })
    .fill('Calendar integration');
  await client
    .getByLabel('Redirect URIs (one per line)', { exact: true })
    .fill('https://calendar.example.com/oauth2/callback');
  await captureScreen(page, `${IMAGES}/dashboard-create-oauth2-client.png`, {
    style:
      'input[placeholder="<no secret configured>"] { -webkit-text-security: disc; }',
  });
  await client
    .getByRole('button', { name: 'Create Client', exact: true })
    .click();
  await expect(client).toBeHidden();
  await expect(
    page.getByText('Calendar integration', { exact: true }),
  ).toBeVisible();

  await page.getByRole('link', { name: 'Database', exact: true }).click();
  const matrix = await openTablePermissions(page, 'oauth2_clients', 'auth');
  await withCaptureHeight(page, 1250, async () => {
    for (const { action, columns } of PERMISSIONS) {
      await choosePermission(matrix, 'user', action);
      if (action === 'Insert') {
        await matrix.getByLabel('Without any checks').check();
      } else {
        await setCustomCheck(matrix, { created_by: { _eq: OWNER } });
      }
      for (const column of columns) {
        await matrix
          .getByRole('checkbox', { name: column, exact: true })
          .check();
      }
      if (action === 'Insert') {
        await matrix
          .getByRole('combobox')
          .filter({ hasText: 'Select column' })
          .click();
        await page
          .getByRole('option', { name: 'created_by', exact: true })
          .click();
        await matrix
          .getByRole('combobox')
          .filter({ hasText: 'Select value' })
          .click();
        await page.getByRole('option', { name: OWNER, exact: true }).click();
      }
      await captureAndSavePermission(
        matrix,
        `${IMAGES}/permissions-${action.toLowerCase()}.png`,
      );
    }
  });
});

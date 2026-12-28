import { test } from '@playwright/test';
import {
  captureAndSavePermission,
  choosePermission,
  openDashboard,
  openTablePermissions,
  setCustomCheck,
  withCaptureHeight,
} from '@/e2e/docs-screenshots/dashboard-capture';

test('capture permission to read the current user’s linked providers', async ({
  page,
}) => {
  await openDashboard(page);
  await page.getByRole('link', { name: 'Database', exact: true }).click();
  const matrix = await openTablePermissions(page, 'user_providers', 'auth');
  await choosePermission(matrix, 'user', 'Select');
  await setCustomCheck(matrix, { user_id: { _eq: 'X-Hasura-User-Id' } });
  for (const column of ['id', 'provider_id']) {
    await matrix.getByRole('checkbox', { name: column, exact: true }).check();
  }
  await withCaptureHeight(page, 1150, () =>
    captureAndSavePermission(matrix, 'auth/provider-connect-permissions.png'),
  );
});

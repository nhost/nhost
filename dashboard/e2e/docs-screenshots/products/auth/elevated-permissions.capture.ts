import { test } from '@playwright/test';
import {
  captureAndSavePermission,
  choosePermission,
  cleanCaptureDatabase,
  createTrackedTable,
  openDashboard,
  openTablePermissions,
  setCustomCheck,
  withCaptureHeight,
} from '@/e2e/docs-screenshots/dashboard-capture';

test.afterEach(async ({ page }) => {
  await cleanCaptureDatabase(
    page,
    'DROP TABLE IF EXISTS public.notes CASCADE;',
  );
});

test('capture regular select and elevated update permissions for secret notes', async ({
  page,
}) => {
  await openDashboard(page);
  await createTrackedTable(
    page,
    `CREATE TABLE public.notes (
    id int PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES auth.users(id),
    body text NOT NULL
  );`,
  );
  const matrix = await openTablePermissions(page, 'notes');
  await withCaptureHeight(page, 1150, async () => {
    await choosePermission(matrix, 'user', 'Select');
    await setCustomCheck(matrix, { user_id: { _eq: 'X-Hasura-User-Id' } });
    for (const column of ['id', 'user_id', 'body']) {
      await matrix.getByRole('checkbox', { name: column, exact: true }).check();
    }
    await captureAndSavePermission(
      matrix,
      'auth/elevated-permissions/select.png',
    );
    await choosePermission(matrix, 'user', 'Update');
    await setCustomCheck(matrix, {
      user_id: { _eq: 'X-Hasura-Auth-Elevated' },
    });
    await matrix.getByRole('checkbox', { name: 'body', exact: true }).check();
    await captureAndSavePermission(
      matrix,
      'auth/elevated-permissions/update.png',
    );
  });
});

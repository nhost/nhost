import { expect, test } from '@playwright/test';
import {
  captureAndSavePermission,
  captureScreen,
  choosePermission,
  openDashboard,
  setCustomCheck,
} from '@/e2e/docs-screenshots/dashboard-capture';

const USER_ID = 'X-Hasura-User-Id';
const PERSONAL_BUCKET = { bucket_id: { _eq: 'personal' } };
const OWN_PERSONAL_FILE = {
  _and: [PERSONAL_BUCKET, { uploaded_by_user_id: { _eq: USER_ID } }],
};

test('capture file uploads setup', async ({ page }) => {
  await openDashboard(page);

  await test.step('Create the personal bucket', async () => {
    await page.getByRole('link', { name: 'Storage', exact: true }).click();
    await page.getByRole('button', { name: 'New Bucket' }).click();

    const dialog = page.getByRole('dialog', { name: 'Create a New Bucket' });
    await dialog
      .getByRole('textbox', { name: 'Name', exact: true })
      .fill('personal');
    const create = dialog.getByRole('button', { name: 'Create', exact: true });
    await expect(create).toBeEnabled();
    await captureScreen(page, 'tutorials/uploads/1.png');
    await create.click();
    await expect(
      page.getByRole('link', { name: 'personal', exact: true }),
    ).toBeVisible();
  });

  await test.step('Configure personal upload, download, and delete permissions', async () => {
    await page
      .getByRole('button', { name: 'Permissions', exact: true })
      .click();
    const dialog = page.getByRole('dialog', {
      name: 'Permissions for storage files',
    });

    await choosePermission(dialog, 'user', 'Upload');
    await setCustomCheck(dialog, PERSONAL_BUCKET);
    await dialog
      .getByRole('switch', { name: /prefill uploaded_by_user_id/i })
      .check();
    await captureAndSavePermission(dialog, 'tutorials/uploads/2.png');

    await choosePermission(dialog, 'user', 'Download');
    await setCustomCheck(dialog, OWN_PERSONAL_FILE);
    await captureAndSavePermission(dialog, 'tutorials/uploads/3.png');

    await choosePermission(dialog, 'user', 'Delete');
    await setCustomCheck(dialog, OWN_PERSONAL_FILE);
    await captureAndSavePermission(dialog, 'tutorials/uploads/4.png');
  });
});

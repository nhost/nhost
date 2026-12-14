import { expect, test } from '@playwright/test';
import {
  addSuggestedRelationship,
  COMMUNITY_DOWNLOAD,
  COMMUNITY_MEMBER,
  closeRelationships,
  createCommunityTables,
  DOWNLOAD_RULE_CAPTURE_HEIGHT,
  dropCommunityTables,
  openRelationships,
  openStoragePermissions,
  selectDatabaseSchema,
  USER_ID,
} from '@/e2e/docs-screenshots/community-files-fixture';
import {
  captureScreen,
  choosePermission,
  openDashboard,
  openTablePermissions,
  setCustomCheck,
  withCaptureHeight,
} from '@/e2e/docs-screenshots/dashboard-capture';

test.afterEach(async ({ page }) => {
  await dropCommunityTables(page);
});

test('capture the visual rule editor with conditions, groups, and relationships', async ({
  page,
}) => {
  await openDashboard(page);
  await createCommunityTables(page);

  const membersRelationships = await openRelationships(
    page,
    'community_members',
  );
  await addSuggestedRelationship(membersRelationships, 'community');
  await closeRelationships(membersRelationships);
  const communities = await openRelationships(page, 'communities');
  await addSuggestedRelationship(communities, 'community_members', 'members');
  await closeRelationships(communities);
  const filesRelationships = await openRelationships(page, 'community_files');
  await addSuggestedRelationship(filesRelationships, 'community');
  await closeRelationships(filesRelationships);
  await selectDatabaseSchema(page, 'storage');
  const storageRelationships = await openRelationships(page, 'files');
  await addSuggestedRelationship(storageRelationships, 'community_files');
  await closeRelationships(storageRelationships);
  await selectDatabaseSchema(page, 'public');

  await test.step('Build a single condition and open the Add picker', async () => {
    const members = await openTablePermissions(page, 'community_members');
    await choosePermission(members, 'user', 'Insert');
    await members.getByLabel('With custom check').check();
    await members
      .getByRole('button', { name: 'Add check', exact: true })
      .click();
    await page
      .getByRole('option', { name: 'user_id uuid', exact: true })
      .click();
    await members.getByText('Select variable...', { exact: true }).click();
    await page.getByRole('option', { name: USER_ID, exact: true }).click();
    const variable = members.getByRole('combobox').filter({ hasText: USER_ID });
    await expect(variable).toBeVisible();
    await variable.focus();
    await captureScreen(page, 'graphql/rule-editor-simple.png');

    await members.getByRole('button', { name: 'Add', exact: true }).click();
    const picker = page.getByRole('listbox');
    await expect(
      picker.getByRole('option', { name: 'community', exact: true }),
    ).toBeVisible();
    await expect(
      picker.getByRole('option', { name: 'and', exact: true }),
    ).toBeVisible();
    await captureScreen(page, 'graphql/rule-editor-add.png');
    await page.reload();
  });

  await test.step('Show the OR/AND branches of a file download rule', async () => {
    const storage = await openStoragePermissions(page);
    await choosePermission(storage, 'user', 'Download');
    await setCustomCheck(storage, COMMUNITY_DOWNLOAD);
    await withCaptureHeight(page, DOWNLOAD_RULE_CAPTURE_HEIGHT, async () => {
      await expect(storage.getByText('OR', { exact: true })).toBeInViewport();
      const sessionVariables = storage.getByText(USER_ID, { exact: true });
      await expect(sessionVariables).toHaveCount(2);
      await expect(sessionVariables.last()).toBeInViewport();
      await captureScreen(page, 'graphql/rule-editor-groups.png');
    });
    await page.reload();
    await page.getByRole('link', { name: 'Database', exact: true }).click();
  });

  await test.step('Show the nested membership check for community files', async () => {
    const files = await openTablePermissions(page, 'community_files');
    await choosePermission(files, 'user', 'Select');
    await setCustomCheck(files, COMMUNITY_MEMBER);
    await expect(files.getByText(USER_ID, { exact: true })).toBeVisible();
    await captureScreen(page, 'graphql/rule-editor-relationship.png');
  });
});

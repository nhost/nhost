import type { Locator, Page } from '@playwright/test';
import { expect } from '@playwright/test';
import { testWithMetadataCleanup } from '@/e2e/docs-screenshots/capture-metadata';
import {
  addSuggestedRelationship,
  COMMUNITY_DOWNLOAD,
  COMMUNITY_MEMBER,
  closeRelationships,
  createCommunityTables,
  DOWNLOAD_RULE_CAPTURE_HEIGHT,
  OWN_FILE,
  OWN_MEMBERSHIP,
  openRelationships,
  openStoragePermissions,
  selectDatabaseSchema,
  USER_ID,
} from '@/e2e/docs-screenshots/community-files-fixture';
import {
  captureAndSavePermission,
  captureScreen,
  centerForCapture,
  choosePermission,
  openDashboard,
  openTablePermissions,
  setCustomCheck,
  withCaptureHeight,
} from '@/e2e/docs-screenshots/dashboard-capture';

async function createCommunitiesBucket(page: Page) {
  await page.getByRole('link', { name: 'Storage', exact: true }).click();
  await page.getByRole('button', { name: 'New Bucket' }).click();
  const form = page.getByRole('dialog', { name: 'Create a New Bucket' });
  await form
    .getByRole('textbox', { name: 'Name', exact: true })
    .fill('communities');
  await form.getByRole('button', { name: 'Create', exact: true }).click();
  await expect(
    page.getByRole('link', { name: 'communities', exact: true }),
  ).toBeVisible();
}

async function addUploaderRelationship(dialog: Locator) {
  const page = dialog.page();
  const name = 'uploadedByUser';
  await dialog
    .getByRole('button', { name: 'Relationship', exact: true })
    .click();
  const form = page.getByRole('dialog', { name: 'Create Relationship' });
  await form.getByLabel('Relationship Name', { exact: true }).fill(name);
  await form.getByLabel('Relationship Type', { exact: true }).click();
  await page
    .getByRole('option', { name: 'Object Relationship', exact: true })
    .click();

  const selections = [
    ['toReferenceSourceSelect', 'default'],
    ['toReferenceSchemaSelect', 'auth'],
    ['toReferenceTableCombobox', 'users'],
  ] as const;
  for (const [testId, option] of selections) {
    await form.getByTestId(testId).click();
    await page.getByRole('option', { name: option, exact: true }).click();
  }
  await form
    .getByRole('button', { name: 'Add New Mapping', exact: true })
    .click();
  await form.getByTestId('fieldMapping.0.sourceColumn').click();
  await page
    .getByRole('option', { name: 'uploaded_by_user_id', exact: true })
    .click();
  await form.getByTestId('fieldMapping.0.referenceColumn').click();
  await page.getByRole('option', { name: 'id', exact: true }).click();

  const create = form.getByRole('button', {
    name: 'Create Relationship',
    exact: true,
  });
  await expect(create).toBeEnabled();
  await withCaptureHeight(page, 1000, async () => {
    await expect(create).toBeInViewport({ ratio: 1 });
    await captureScreen(page, 'storage/uploaded-by-user-relationship.png');
  });
  await create.click();
  await expect(form).toBeHidden();
  await expect(dialog.getByRole('cell', { name, exact: true })).toBeVisible();
}

async function configureSelect(
  dialog: Locator,
  filter?: Record<string, unknown>,
) {
  await choosePermission(dialog, 'user', 'Select');
  if (filter) {
    await setCustomCheck(dialog, filter);
  } else {
    await dialog.getByLabel('Without any checks').check();
  }
  const selectAll = dialog.getByRole('button', {
    name: 'Select All',
    exact: true,
  });
  await expect(
    dialog.getByRole('checkbox', { name: 'id', exact: true }),
  ).toBeVisible();
  await selectAll.click();
  await expect(
    dialog.getByRole('checkbox', { name: 'id', exact: true }),
  ).toBeChecked();
}

async function setUserIdPreset(dialog: Locator) {
  const presets = dialog.locator('section').filter({
    has: dialog.page().getByRole('heading', { name: 'Column presets' }),
  });
  await presets.getByText('Select column', { exact: true }).click();
  await dialog
    .page()
    .getByRole('option', { name: 'user_id', exact: true })
    .click();
  await presets.getByText('Select value', { exact: true }).click();
  await dialog
    .page()
    .getByRole('option', { name: USER_ID, exact: true })
    .click();
}

async function captureTablePermissions(page: Page) {
  const communities = await openTablePermissions(page, 'communities');
  await configureSelect(communities);
  await captureAndSavePermission(
    communities,
    'storage/permissions-communities-select.png',
  );
  await page.keyboard.press('Escape');
  await expect(communities).toBeHidden();

  const members = await openTablePermissions(page, 'community_members');
  await configureSelect(members);
  await captureAndSavePermission(
    members,
    'storage/permissions-community_members-select.png',
  );
  await withCaptureHeight(page, 1150, async () => {
    await choosePermission(members, 'user', 'Insert');
    await setCustomCheck(members, OWN_MEMBERSHIP);
    await members
      .getByRole('checkbox', { name: 'user_id', exact: true })
      .check();
    await members
      .getByRole('checkbox', { name: 'community_id', exact: true })
      .check();
    await setUserIdPreset(members);
    const sessionVariables = members.getByText(USER_ID, { exact: true });
    await expect(sessionVariables.first()).toBeInViewport();
    await expect(sessionVariables.last()).toBeInViewport();
    await captureAndSavePermission(
      members,
      'storage/permissions-community_members-insert.png',
    );
  });
  await choosePermission(members, 'user', 'Delete');
  await setCustomCheck(members, OWN_MEMBERSHIP);
  await captureAndSavePermission(
    members,
    'storage/permissions-community_members-delete.png',
  );
  await page.keyboard.press('Escape');
  await expect(members).toBeHidden();

  const files = await openTablePermissions(page, 'community_files');
  await withCaptureHeight(page, 1280, async () => {
    await configureSelect(files, COMMUNITY_MEMBER);
    await expect(files.getByText(USER_ID, { exact: true })).toBeInViewport();
    await captureAndSavePermission(
      files,
      'storage/permissions-community_files-select.png',
    );
    await choosePermission(files, 'user', 'Insert');
    await setCustomCheck(files, COMMUNITY_MEMBER);
    await files.getByRole('checkbox', { name: 'file_id', exact: true }).check();
    await files
      .getByRole('checkbox', { name: 'community_id', exact: true })
      .check();
    await expect(files.getByText(USER_ID, { exact: true })).toBeInViewport();
    await captureAndSavePermission(
      files,
      'storage/permissions-community_files-insert.png',
    );
  });
  await choosePermission(files, 'user', 'Delete');
  await setCustomCheck(files, { file: OWN_FILE });
  await captureAndSavePermission(
    files,
    'storage/permissions-community_files-delete.png',
  );
  await page.keyboard.press('Escape');
  await expect(files).toBeHidden();
}

const test = testWithMetadataCleanup(`
  DROP TABLE IF EXISTS public.community_files, public.community_members, public.communities CASCADE;
  DELETE FROM storage.buckets WHERE id = 'communities';
`);

test('capture community file relationships and permissions', async ({
  page,
}) => {
  await openDashboard(page);
  await createCommunitiesBucket(page);
  await createCommunityTables(page);

  await test.step('Add relationships from the community schema', async () => {
    const communities = await openRelationships(page, 'communities');
    await expect(
      communities.getByRole('button', { name: 'Add', exact: true }),
    ).toHaveCount(2);
    await captureScreen(page, 'storage/suggested-relationships.png');
    await addSuggestedRelationship(communities, 'community_members', 'members');
    await addSuggestedRelationship(communities, 'community_files');
    await closeRelationships(communities);

    const members = await openRelationships(page, 'community_members');
    await addSuggestedRelationship(members, 'community');
    await addSuggestedRelationship(members, 'user');
    await closeRelationships(members);

    const files = await openRelationships(page, 'community_files');
    await addSuggestedRelationship(files, 'community');
    await addSuggestedRelationship(files, 'file');
    await closeRelationships(files);

    await selectDatabaseSchema(page, 'storage');
    const storageFiles = await openRelationships(page, 'files');
    await addSuggestedRelationship(storageFiles, 'community_files');
    await addUploaderRelationship(storageFiles);
    await closeRelationships(storageFiles);
    await selectDatabaseSchema(page, 'public');
  });

  await test.step('Configure community and junction table permissions', async () => {
    await captureTablePermissions(page);
  });

  await test.step('Configure community bucket permissions', async () => {
    const storage = await openStoragePermissions(page);
    await choosePermission(storage, 'user', 'Upload');
    await setCustomCheck(storage, {
      bucket_id: { _in: ['default', 'personal', 'communities'] },
    });
    const uploaderPreset = storage.getByRole('switch', {
      name: /prefill uploaded_by_user_id/i,
    });
    await uploaderPreset.check();
    await expect(
      storage.getByRole('button', { name: 'Remove communities' }),
    ).toBeVisible();
    await expect(
      storage.getByPlaceholder('Select options...'),
    ).not.toBeFocused();
    await centerForCapture(uploaderPreset);
    await captureAndSavePermission(
      storage,
      'storage/permissions-storage_files-upload.png',
    );

    await choosePermission(storage, 'user', 'Download');
    await setCustomCheck(storage, COMMUNITY_DOWNLOAD);
    await withCaptureHeight(page, DOWNLOAD_RULE_CAPTURE_HEIGHT, async () => {
      await expect(storage.getByText('OR', { exact: true })).toBeInViewport();
      await expect(
        storage.getByText(USER_ID, { exact: true }).last(),
      ).toBeInViewport();
      await captureAndSavePermission(
        storage,
        'storage/permissions-storage_files-download.png',
      );
    });

    await choosePermission(storage, 'user', 'Delete');
    await setCustomCheck(storage, OWN_FILE);
    await captureAndSavePermission(
      storage,
      'storage/permissions-storage_files-delete.png',
    );
  });
});

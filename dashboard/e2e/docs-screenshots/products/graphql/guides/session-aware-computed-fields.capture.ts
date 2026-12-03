import type { Page } from '@playwright/test';
import { expect, test } from '@playwright/test';
import {
  createCommunityTables,
  dropCommunityTables,
} from '@/e2e/docs-screenshots/community-files-fixture';
import {
  grantComputedFieldSelect,
  openComputedFieldForm,
  openComputedFields,
  saveComputedField,
  selectComputedFieldSchema,
} from '@/e2e/docs-screenshots/computed-fields-capture';
import {
  captureScreen,
  graphqlUrl,
  openDashboard,
  readGuideSnippet,
  runDashboardSQL,
  withCaptureHeight,
} from '@/e2e/docs-screenshots/dashboard-capture';

const GUIDE = 'products/graphql/guides/session-aware-computed-fields.mdx';
const MEMBER = '00000000-0000-4000-8000-000000000001';
const NONMEMBER = '00000000-0000-4000-8000-000000000002';
const ENGINEERING = '00000000-0000-4000-8000-000000000011';
const DESIGN = '00000000-0000-4000-8000-000000000012';
const JOINED_AT = '2026-01-15T12:00:00+00:00';

async function runAsUser(page: Page, currentUser: string, user: string) {
  await page.getByText(currentUser, { exact: true }).click();
  await page.getByRole('option', { name: user, exact: true }).click();
  await expect(
    page.getByRole('combobox', { name: 'Role', exact: true }),
  ).toHaveText('user');
  const responsePromise = page.waitForResponse((response) => {
    const request = response.request();
    return (
      response.url() === graphqlUrl() &&
      request.method() === 'POST' &&
      Boolean(request.postData()?.includes('GetCommunities'))
    );
  });
  await page
    .getByRole('button', { name: 'Execute GraphQL query', exact: true })
    .click();
  const result = await responsePromise;
  expect(result.ok()).toBe(true);
  return result.json();
}

test.afterEach(async ({ page }) => {
  await dropCommunityTables(page);
  await runDashboardSQL(
    page,
    `DELETE FROM auth.users WHERE id IN ('${MEMBER}', '${NONMEMBER}');`,
  );
});

test('capture the session argument and its results for two users', async ({
  page,
}) => {
  await openDashboard(page);
  await createCommunityTables(page);
  const sql = await readGuideSnippet(
    GUIDE,
    /^([ \t]*)```sql title="up\.sql"\r?\n(\1CREATE OR REPLACE FUNCTION[\s\S]+?)^\1```$/m,
  );
  await runDashboardSQL(
    page,
    `
    INSERT INTO auth.users (id, display_name, locale) VALUES
      ('${MEMBER}', 'Casey Member', 'en'), ('${NONMEMBER}', 'Riley Visitor', 'en');
    INSERT INTO auth.user_roles (user_id, role) VALUES ('${MEMBER}', 'user'), ('${NONMEMBER}', 'user');
    ALTER TABLE public.communities ADD COLUMN updated_at timestamptz NOT NULL DEFAULT now();
    INSERT INTO public.communities (id, name, description) VALUES
      ('${ENGINEERING}', 'Engineering', 'Engineering team files'),
      ('${DESIGN}', 'Design', 'Design team files');
    INSERT INTO public.community_members (community_id, user_id, joined_at) VALUES
      ('${ENGINEERING}', '${MEMBER}', '${JOINED_AT}');
    ${sql}
  `,
  );
  const dialog = await openComputedFields(page, 'communities');

  await withCaptureHeight(page, 1150, async () => {
    for (const [field, functionName] of [
      ['is_member', 'community_is_member'],
      ['my_joined_at', 'community_my_joined_at'],
    ] as const) {
      const form = await openComputedFieldForm(dialog);
      await form.getByLabel('Computed Field Name', { exact: true }).fill(field);
      await selectComputedFieldSchema(form);
      await form
        .getByRole('combobox', { name: 'Function Name', exact: true })
        .click();
      await page
        .getByRole('option')
        .filter({ has: page.getByText(functionName, { exact: true }) })
        .click();
      const sessionArgument = form.getByPlaceholder('user_session', {
        exact: true,
      });
      await sessionArgument.fill('user_session');
      if (field === 'is_member') {
        await form.evaluate((panel) =>
          panel.scrollIntoView({ block: 'center' }),
        );
        await expect(
          form.getByLabel('Computed Field Name', { exact: true }),
        ).toBeInViewport();
        await expect(sessionArgument).toBeInViewport();
        await captureScreen(
          page,
          'graphql/computed-fields-session-argument.png',
        );
      }
      await saveComputedField(form, dialog, field);
    }
  });
  await dialog.getByRole('button', { name: 'Close', exact: true }).click();
  await expect(dialog).toBeHidden();
  await grantComputedFieldSelect(page, 'communities', 'user', [
    'is_member',
    'my_joined_at',
  ]);

  await page.getByRole('link', { name: 'GraphQL', exact: true }).click();
  const query = await readGuideSnippet(
    GUIDE,
    /^([ \t]*)```graphql\r?\n(\1query GetCommunities[\s\S]+?)^\1```$/m,
  );
  const editor = page.locator('.graphiql-query-editor .CodeMirror textarea');
  await editor.press('Control+a');
  await page.keyboard.insertText(query);

  const memberResult = await runAsUser(page, 'Admin', 'Casey Member');
  const engineering = {
    id: ENGINEERING,
    name: 'Engineering',
    description: 'Engineering team files',
  };
  const design = {
    id: DESIGN,
    name: 'Design',
    description: 'Design team files',
    is_member: false,
    my_joined_at: null,
  };
  expect(memberResult).toEqual({
    data: {
      communities: expect.arrayContaining([
        { ...engineering, is_member: true, my_joined_at: JOINED_AT },
        design,
      ]),
    },
  });
  const resultPanel = page.locator('.graphiql-response');
  await expect(resultPanel).toContainText('Engineering');
  await expect(resultPanel).toContainText('my_joined_at');
  await captureScreen(page, 'graphql/computed-fields-communities.png');

  const visitorResult = await runAsUser(page, 'Casey Member', 'Riley Visitor');
  expect(visitorResult).toEqual({
    data: {
      communities: expect.arrayContaining([
        { ...engineering, is_member: false, my_joined_at: null },
        design,
      ]),
    },
  });
});

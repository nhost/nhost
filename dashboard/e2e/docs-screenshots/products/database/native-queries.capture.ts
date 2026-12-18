import type { Locator, Page } from '@playwright/test';
import { expect } from '@playwright/test';
import { testWithMetadataCleanup } from '@/e2e/docs-screenshots/capture-metadata';
import {
  captureAndSavePermission,
  capturePlaygroundResult,
  captureScreen,
  choosePermission,
  createTrackedTable,
  graphqlUrl,
  openDashboard,
  playgroundQueryEditor,
  readGuideSnippet,
  runPlaygroundQuery,
  selectOption,
} from '@/e2e/docs-screenshots/dashboard-capture';

const test = testWithMetadataCleanup(
  'DROP TABLE IF EXISTS public.posts CASCADE;',
);

const IMAGES = 'products/database/native-queries';
const GUIDE = 'products/database/native-queries.mdx';
const STATS_MODEL = 'post_stats';
const STATS_QUERY = 'post_stats_query';
const MODEL = 'post_summary';
const QUERY = 'popular_posts';
const FIELDS = [
  ['id', 'integer'],
  ['title', 'text'],
  ['body', 'text'],
  ['views', 'integer'],
  ['popularity', 'text'],
] as const;

async function selectType(page: Page, selector: Locator, type: string) {
  await selector.click();
  await page.getByPlaceholder('Search types...').fill(type);
  await page
    .getByRole('listbox')
    .getByRole('group')
    .getByRole('option', { name: type, exact: true })
    .click();
}

async function fillModelFields(
  form: Locator,
  fields: readonly (readonly [string, string])[],
) {
  for (const [index, [name, type]] of fields.entries()) {
    if (index > 0) {
      await form
        .getByRole('button', { name: 'Add field', exact: true })
        .click();
    }
    await form
      .getByLabel(`Field ${index + 1} name`, { exact: true })
      .fill(name);
    await selectType(
      form.page(),
      form.getByLabel(`Field ${index + 1} scalar type`, { exact: true }),
      type,
    );
  }
}

test('capture the native query workflow and verify the resulting GraphQL field', async ({
  page,
  request,
}) => {
  await openDashboard(page);
  await createTrackedTable(
    page,
    `
    CREATE TABLE public.posts (id int PRIMARY KEY, title text NOT NULL, body text NOT NULL, views int NOT NULL, published boolean NOT NULL);
    INSERT INTO public.posts VALUES (1, 'A popular post', 'A post that many people read', 320, true), (2, 'A draft', 'Not published', 300, false);
  `,
  );
  await page.getByRole('link', { name: 'Native Queries', exact: true }).click();
  const navigation = page.getByRole('navigation', {
    name: 'Native queries navigation',
  });
  const newModel = navigation.getByRole('button', {
    name: 'New logical model',
    exact: true,
  });
  await expect(newModel).toBeVisible();
  await captureScreen(page, `${IMAGES}/native-queries-nav.png`);
  await newModel.click();
  const modelForm = page.getByRole('dialog', { name: 'Create logical model' });
  await expect(modelForm.getByPlaceholder('Logical model name')).toBeVisible();
  await captureScreen(page, `${IMAGES}/logical-models-new.png`);
  await modelForm.getByPlaceholder('Logical model name').fill(MODEL);
  await modelForm
    .getByPlaceholder('Optional logical model description')
    .fill('Published posts with computed popularity');
  await fillModelFields(modelForm, FIELDS);
  await captureScreen(page, `${IMAGES}/logical-models-create.png`);
  await modelForm.getByRole('button', { name: 'Create', exact: true }).click();
  await expect(
    page.getByRole('link', { name: MODEL, exact: true }),
  ).toBeVisible();

  await navigation
    .getByRole('button', { name: 'New native query', exact: true })
    .click();
  const queryForm = page.getByRole('dialog', { name: 'Create native query' });
  await expect(
    queryForm.getByLabel('Root field name', { exact: true }),
  ).toBeVisible();
  await captureScreen(page, `${IMAGES}/native-queries-new.png`);
  await queryForm.getByLabel('Root field name', { exact: true }).fill(QUERY);
  await queryForm.getByLabel('Returns logical model', { exact: true }).click();
  await page.getByRole('option', { name: MODEL, exact: true }).click();
  const sql = await readGuideSnippet(
    GUIDE,
    /^([ \t]*)```sql\r?\n(\1SELECT[\s\S]+?\{\{min_views\}\}[\s\S]+?)^\1```$/m,
  );
  const sqlEditor = queryForm.locator('[aria-label="SQL"]');
  const sqlContent = sqlEditor.locator('.cm-content');
  await sqlContent.fill(sql);
  // Move the cursor off the completion position without changing the query.
  await sqlContent.press('ArrowLeft');
  await queryForm
    .getByRole('button', { name: 'Add argument', exact: true })
    .click();
  await queryForm
    .getByLabel('Argument 1 name', { exact: true })
    .fill('min_views');
  await selectType(
    page,
    queryForm.getByLabel('Argument 1 type', { exact: true }),
    'integer',
  );
  await expect(sqlEditor.locator('.cm-tooltip-autocomplete')).not.toBeVisible();
  await sqlEditor.locator('.cm-scroller').evaluate((editor) => {
    editor.scrollTo({ top: 0 });
  });
  await captureScreen(page, `${IMAGES}/native-queries-create.png`);
  await queryForm.getByRole('button', { name: 'Create', exact: true }).click();
  await expect(
    page.getByRole('link', { name: QUERY, exact: true }),
  ).toBeVisible();

  await page
    .getByRole('button', { name: `Actions for ${MODEL}`, exact: true })
    .click();
  const permissions = page.getByRole('menuitem', {
    name: 'Edit permissions',
    exact: true,
  });
  await expect(permissions).toBeVisible();
  await captureScreen(page, `${IMAGES}/permissions-nav.png`);
  await permissions.click();
  const dialog = page.getByRole('dialog', {
    name: /permissions.*post_summary/i,
  });
  await expect(dialog.getByRole('table')).toBeVisible();
  await captureScreen(page, `${IMAGES}/permissions-select.png`);
  await choosePermission(dialog, 'public', 'Select');
  await dialog.getByLabel('Without any checks').check();
  await dialog.getByRole('button', { name: 'Select All', exact: true }).click();
  await captureAndSavePermission(dialog, `${IMAGES}/permissions-save.png`);
  await page.keyboard.press('Escape');
  await expect(dialog).toBeHidden();
  const response = await request.post(graphqlUrl(), {
    data: {
      query:
        '{ popular_posts(args: { min_views: 100 }) { title views popularity } }',
    },
  });
  expect(response.ok()).toBe(true);
  expect(await response.json()).toEqual({
    data: {
      popular_posts: [
        { title: 'A popular post', views: 320, popularity: 'hot' },
      ],
    },
  });

  await page.getByRole('link', { name: 'GraphQL', exact: true }).click();
  // Monaco renders plain text before it tokenizes the welcome comments.
  const comment = playgroundQueryEditor(page)
    .locator('.view-line .mtki')
    .first();
  await expect(comment).toBeVisible({ timeout: 30_000 });
  await captureScreen(page, `${IMAGES}/graphql-playground-nav.png`, {
    style: '.monaco-editor .scrollbar { opacity: 0 !important; }',
  });
  const simpleQuery = await readGuideSnippet(
    GUIDE,
    /^([ \t]*)```graphql\r?\n(\1\{\r?\n\s+popular_posts[\s\S]+?)^\1```$/m,
  );
  expect(await runPlaygroundQuery(page, simpleQuery, QUERY)).toEqual({
    data: {
      popular_posts: [
        { id: 1, title: 'A popular post', views: 320, popularity: 'hot' },
      ],
    },
  });
  await capturePlaygroundResult(
    page,
    `${IMAGES}/graphql-playground-query.png`,
    'A popular post',
  );

  await page.getByRole('link', { name: 'Database', exact: true }).click();
  await page.getByRole('link', { name: 'Native Queries', exact: true }).click();
  await newModel.click();
  await modelForm.getByPlaceholder('Logical model name').fill(STATS_MODEL);
  await fillModelFields(modelForm, [
    ['post_id', 'integer'],
    ['word_count', 'integer'],
  ]);
  await modelForm.getByRole('button', { name: 'Create', exact: true }).click();
  await expect(
    page.getByRole('link', { name: STATS_MODEL, exact: true }),
  ).toBeVisible();

  await navigation
    .getByRole('button', { name: 'New native query', exact: true })
    .click();
  await queryForm
    .getByLabel('Root field name', { exact: true })
    .fill(STATS_QUERY);
  await selectOption(queryForm, 'Returns logical model', STATS_MODEL);
  const statsSql = await readGuideSnippet(
    GUIDE,
    /^([ \t]*)```sql\r?\n(\1SELECT\r?\n\s+id AS post_id,[\s\S]+?)^\1```$/m,
  );
  await sqlContent.fill(statsSql);
  await queryForm.getByRole('button', { name: 'Create', exact: true }).click();
  await expect(
    page.getByRole('link', { name: STATS_QUERY, exact: true }),
  ).toBeVisible();

  await page
    .getByRole('button', { name: `Actions for ${QUERY}`, exact: true })
    .click();
  const relationships = page.getByRole('menuitem', {
    name: 'Edit Relationships',
    exact: true,
  });
  await expect(relationships).toBeVisible();
  await captureScreen(page, `${IMAGES}/relationships-nav.png`);
  await relationships.click();
  await page.getByRole('button', { name: 'Relationship', exact: true }).click();
  const relationship = page.getByRole('dialog', {
    name: 'Create Relationship',
    exact: true,
  });
  await relationship
    .getByLabel('Relationship Name', { exact: true })
    .fill('stats');
  await selectOption(relationship, 'Target Native Query', STATS_QUERY);
  await relationship
    .getByRole('button', { name: 'Add New Mapping', exact: true })
    .click();
  await selectOption(relationship, 'Source field 1', 'id');
  await selectOption(relationship, 'Target field 1', 'post_id');
  const target = relationship.getByRole('combobox', {
    name: 'Target field 1',
    exact: true,
  });
  await expect(target).toHaveText('post_id');
  await target.focus();
  await captureScreen(page, `${IMAGES}/relationships-create.png`);
  await relationship
    .getByRole('button', { name: 'Create Relationship', exact: true })
    .click();
  await expect(relationship).toBeHidden();
  await page.keyboard.press('Escape');

  await page.getByRole('link', { name: 'GraphQL', exact: true }).click();
  const nestedQuery = await readGuideSnippet(
    GUIDE,
    /^([ \t]*)```graphql\r?\n(\1query \{\r?\n\s+popular_posts[\s\S]+?)^\1```$/m,
  );
  expect(await runPlaygroundQuery(page, nestedQuery, QUERY)).toEqual({
    data: {
      popular_posts: [
        {
          title: 'A popular post',
          body: 'A post that many people read',
          stats: { word_count: 6 },
        },
      ],
    },
  });
  await capturePlaygroundResult(
    page,
    `${IMAGES}/graphql-playground-query-nested-field.png`,
    'word_count',
  );

  await page.getByRole('link', { name: 'Database', exact: true }).click();
  await page.getByRole('link', { name: 'Native Queries', exact: true }).click();
  await page
    .getByRole('button', { name: `Actions for ${STATS_MODEL}`, exact: true })
    .click();
  await page
    .getByRole('menuitem', { name: 'Delete logical model', exact: true })
    .click();
  const remove = page.getByRole('dialog', { name: 'Delete Logical Model' });
  await expect(remove.getByRole('alert')).toContainText(STATS_QUERY);
  await captureScreen(page, `${IMAGES}/logical-models-delete.png`);
});

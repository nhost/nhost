import { expect, test } from '@playwright/test';
import {
  captureScreen,
  cleanCaptureDatabase,
  createTrackedTable,
  openDashboard,
  readGuideSnippet,
  runDashboardSQL,
  runPlaygroundQuery,
  withCaptureHeight,
} from '@/e2e/docs-screenshots/dashboard-capture';

const GUIDE = 'products/graphite/auto-embeddings.mdx';
const IMAGES = 'ai/auto-embeddings';

test.afterEach(async ({ page }) => {
  await cleanCaptureDatabase(
    page,
    `DROP TABLE IF EXISTS public.movies CASCADE;
     DROP FUNCTION IF EXISTS public.set_outdated_trigger();`,
  );
});

test('capture the local database setup for auto-embeddings', async ({
  page,
}) => {
  await openDashboard(page);
  await runDashboardSQL(
    page,
    'SET LOCAL ROLE postgres;\nCREATE EXTENSION IF NOT EXISTS vector;',
  );
  await createTrackedTable(
    page,
    `
    CREATE TABLE public.movies (
      id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
      name text NOT NULL,
      genre text NOT NULL,
      overview text NOT NULL
    );
    INSERT INTO public.movies (id, name, genre, overview)
    VALUES ('00000000-0000-4000-8000-000000000001', 'The Quiet Coast', 'Drama',
      'A family returns to its hometown.');
  `,
  );
  await page
    .getByRole('link', { name: 'Table editor & Browser', exact: true })
    .click();
  await page.getByRole('link', { name: 'movies', exact: true }).click();
  await expect(
    page.getByRole('row', { name: /The Quiet Coast/ }),
  ).toBeVisible();
  await page.getByTestId('table-management-menu-movies').click();
  await page.getByRole('menuitem', { name: 'Edit Table', exact: true }).click();
  const heading = page.getByRole('heading', {
    name: 'Edit Table',
    exact: true,
  });
  await withCaptureHeight(page, 1150, async () => {
    await expect(heading).toBeVisible();
    for (const [index, column] of [
      'id',
      'name',
      'genre',
      'overview',
    ].entries()) {
      const input = page.getByTestId(`columns.${index}.name`);
      await expect(input).toHaveValue(column);
      await expect(input).toBeInViewport({ ratio: 1 });
    }
    await captureScreen(page, `${IMAGES}/table.png`);
  });
  await page.getByRole('button', { name: 'Cancel', exact: true }).click();
  await expect(heading).toBeHidden();
  const column = await readGuideSnippet(
    GUIDE,
    /^([ \t]*)```sql\r?\n(\1-- in this example we are using "embeddings"[\s\S]+?)^\1```$/m,
  );
  await runDashboardSQL(page, column, { screenshot: `${IMAGES}/column.png` });

  const outdated = await readGuideSnippet(
    GUIDE,
    /^([ \t]*)```sql\r?\n(\1-- Add the "outdated" column[\s\S]+?)^\1```$/m,
  );
  await withCaptureHeight(page, 1150, () =>
    runDashboardSQL(page, outdated, { screenshot: `${IMAGES}/outdated.png` }),
  );
  await page.getByRole('link', { name: 'GraphQL', exact: true }).click();
  expect(
    await runPlaygroundQuery(
      page,
      '{ movies { name embeddings outdated } }',
      'movies',
    ),
  ).toEqual({
    data: {
      movies: [{ name: 'The Quiet Coast', embeddings: null, outdated: true }],
    },
  });
});

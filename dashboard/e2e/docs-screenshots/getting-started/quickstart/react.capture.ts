import { expect, test } from '@playwright/test';
import {
  captureAndSavePermission,
  choosePermission,
  createTrackedTable,
  graphqlUrl,
  openDashboard,
  readGuideSnippet,
} from '@/e2e/docs-screenshots/dashboard-capture';

test('capture the movies quickstart', async ({ page, request }) => {
  await test.step('Create and track movies in the SQL console', async () => {
    await openDashboard(page);
    const sql = await readGuideSnippet(
      'getting-started/quickstart/react.mdx',
      /^([ \t]*)```sql SQL Editor\r?\n([\s\S]+?)^\1```$/m,
    );
    await createTrackedTable(page, sql, 'quickstarts/react/sql-editor.png');
  });

  await test.step('Grant public select permissions on movies', async () => {
    await page.getByRole('link', { name: 'Table editor & Browser' }).click();
    await page.getByRole('link', { name: 'movies', exact: true }).click();
    await expect(page.getByText('Inception', { exact: true })).toBeVisible();
    await page.getByTestId('table-management-menu-movies').click();
    await page.getByRole('menuitem', { name: 'Edit Permissions' }).click();

    const dialog = page.getByRole('dialog', {
      name: /permissions for movies/i,
    });
    await choosePermission(dialog, 'public', 'Select');
    await dialog.getByLabel('Without any checks').check();
    await dialog
      .getByRole('button', { name: 'Select All', exact: true })
      .click();
    await captureAndSavePermission(dialog, 'quickstarts/react/permissions.png');
  });

  await test.step('Query the movies without an admin secret or session', async () => {
    const response = await request.post(graphqlUrl(), {
      data: {
        query: `query GetMovies {
          movies(order_by: {id: asc}) {
            title
            director
            release_year
            genre
            rating
          }
        }`,
      },
    });
    expect(response.ok()).toBe(true);
    const result = await response.json();
    expect(result.errors).toBeUndefined();
    expect(result.data.movies).toEqual([
      expect.objectContaining({ title: 'Inception' }),
      expect.objectContaining({ title: 'The Godfather' }),
      expect.objectContaining({ title: 'Forrest Gump' }),
      expect.objectContaining({ title: 'The Matrix' }),
    ]);
  });
});

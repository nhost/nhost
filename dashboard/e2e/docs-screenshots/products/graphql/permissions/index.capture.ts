import { test } from '@playwright/test';
import {
  captureScreen,
  createTrackedTable,
  openDashboard,
  openTablePermissions,
  readGuideSnippet,
} from '@/e2e/docs-screenshots/dashboard-capture';

test('capture the table permissions grid', async ({ page }) => {
  await openDashboard(page);
  const sql = await readGuideSnippet(
    'getting-started/tutorials/react/4-graphql-operations.mdx',
    /^([ \t]*)```sql\r?\n(CREATE TABLE public\.todos \([\s\S]+?)^\1```$/m,
  );
  await createTrackedTable(page, sql);
  await openTablePermissions(page, 'todos');
  await captureScreen(page, 'graphql/dashboard-permissions.png');
});

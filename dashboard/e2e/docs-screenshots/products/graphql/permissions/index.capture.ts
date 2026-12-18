import { test } from '@playwright/test';
import {
  captureScreen,
  cleanCaptureDatabase,
  createTrackedTable,
  openDashboard,
  openTablePermissions,
  readGuideSnippet,
} from '@/e2e/docs-screenshots/dashboard-capture';

test.afterEach(async ({ page }) => {
  await cleanCaptureDatabase(
    page,
    'DROP TABLE IF EXISTS public.todos CASCADE; DROP FUNCTION IF EXISTS public.update_updated_at_column();',
  );
});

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

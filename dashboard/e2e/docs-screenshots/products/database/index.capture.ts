import { expect, test } from '@playwright/test';
import {
  captureScreen,
  cleanCaptureDatabase,
  createTrackedTable,
  openDashboard,
} from '@/e2e/docs-screenshots/dashboard-capture';

test.afterEach(async ({ page }) => {
  await cleanCaptureDatabase(
    page,
    'DROP TABLE IF EXISTS public.books CASCADE;',
  );
});

test('capture the database table browser', async ({ page }) => {
  await openDashboard(page);
  await createTrackedTable(
    page,
    `
    CREATE TABLE public.books (id int PRIMARY KEY, title text NOT NULL, author text NOT NULL);
    INSERT INTO public.books (id, title, author) VALUES
      (1, 'Pride and Prejudice', 'Jane Austen'),
      (2, 'The Time Machine', 'H. G. Wells'),
      (3, 'Frankenstein', 'Mary Shelley');
  `,
  );
  await page.getByRole('link', { name: 'Table editor & Browser' }).click();
  await page.getByRole('link', { name: 'books', exact: true }).click();
  await expect(
    page.getByText('Pride and Prejudice', { exact: true }),
  ).toBeVisible();
  await captureScreen(page, 'products/database/dashboard-database.png');
});

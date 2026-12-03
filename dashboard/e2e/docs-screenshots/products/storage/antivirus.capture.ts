import { Buffer } from 'node:buffer';
import type { Page } from '@playwright/test';
import { expect, test } from '@playwright/test';
import {
  captureScreen,
  openDashboard,
  runPlaygroundQuery,
  storageUrl,
} from '@/e2e/docs-screenshots/dashboard-capture';

const EICAR_FILE = 'eicar.com.txt';
const EICAR_CONTENT = String.raw`X5O!P%@AP[4\PZX54(P^)7CC)7}$EICAR-STANDARD-ANTIVIRUS-TEST-FILE!$H+H*`;
const EICAR_SIGNATURE = 'Eicar-Test-Signature.UNOFFICIAL';

async function uploadFile(page: Page, name: string, content: string) {
  const endpoint = `${storageUrl()}/files`;
  const response = page.waitForResponse(
    (result) =>
      result.url() === endpoint && result.request().method() === 'POST',
  );
  const chooser = page.waitForEvent('filechooser');
  await page.getByRole('button', { name: 'Upload', exact: true }).click();
  const fileChooser = await chooser;
  await fileChooser.setFiles({
    name,
    mimeType: 'text/plain',
    buffer: Buffer.from(content),
  });
  return response;
}

test('capture a rejected Storage upload and its antivirus record', async ({
  page,
}) => {
  await openDashboard(page);
  await page.getByRole('link', { name: 'Storage', exact: true }).click();
  const storageTabs = page.getByRole('navigation', {
    name: 'Storage section navigation',
  });
  await storageTabs
    .getByRole('link', { name: 'Settings', exact: true })
    .click();
  const antivirus = page.getByRole('switch', { name: 'Toggle Antivirus' });
  await expect(antivirus).toBeChecked();
  await antivirus.evaluate((control) =>
    control.scrollIntoView({ block: 'center' }),
  );
  await captureScreen(page, 'storage/av_03.png');

  await storageTabs.getByRole('link', { name: 'Storage', exact: true }).click();
  await page
    .getByRole('navigation', { name: 'Storage navigation' })
    .getByRole('link', { name: 'default', exact: true })
    .click();
  const upload = page.getByRole('button', { name: 'Upload', exact: true });
  await expect(upload).toBeEnabled();
  await captureScreen(page, 'storage/av_04.png');

  const rejected = await uploadFile(page, EICAR_FILE, EICAR_CONTENT);
  expect(rejected.status()).toBe(403);
  expect(await rejected.json()).toMatchObject({
    error: { data: { file: EICAR_FILE, virus: EICAR_SIGNATURE } },
  });
  await expect(page.getByText(`virus found: ${EICAR_SIGNATURE}`)).toBeVisible();
  await captureScreen(page, 'storage/av_05.png', { showToasts: true });

  const accepted = await uploadFile(page, 'clean.txt', 'This is a clean file.');
  expect(accepted.ok()).toBe(true);
  await expect(page.getByText('clean.txt', { exact: true })).toBeVisible();

  await page.getByRole('link', { name: 'GraphQL', exact: true }).click();
  const detection = { filename: EICAR_FILE, virus: EICAR_SIGNATURE };
  const query = (fields: string) => `query {
  viruses(where: { filename: { _eq: "${EICAR_FILE}" } }) {
    ${fields}
  }
}`;
  expect(
    await runPlaygroundQuery(page, query('filename\n    virus'), 'viruses'),
  ).toEqual({ data: { viruses: [detection] } });
  await expect(page.locator('.graphiql-response')).toContainText(
    EICAR_SIGNATURE,
  );
  await captureScreen(page, 'storage/av_06.png');
  expect(
    await runPlaygroundQuery(
      page,
      query('filename virus createdAt'),
      'viruses',
    ),
  ).toEqual({
    data: { viruses: [{ ...detection, createdAt: expect.any(String) }] },
  });
});

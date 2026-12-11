import { expect, test } from '@playwright/test';
import {
  cleanCaptureDatabase,
  metadataUrl,
} from '@/e2e/docs-screenshots/dashboard-capture';

// The CLI's fixed admin credential for disposable local projects.
const localHeaders = { 'x-hasura-admin-secret': 'nhost-admin-secret' };

export function testWithMetadataCleanup(sql: string) {
  return test.extend<{ restoreMetadata: undefined }>({
    restoreMetadata: [
      async ({ page, request }, use) => {
        const url = metadataUrl();
        const options = { headers: localHeaders, maxRedirects: 0 };
        const original = await request.post(url, {
          ...options,
          data: { type: 'export_metadata', version: 2, args: {} },
        });
        await expect(original).toBeOK();
        const { metadata } = (await original.json()) as { metadata?: object };
        if (!metadata) {
          throw new Error(
            'The local metadata export did not include metadata.',
          );
        }

        await use(undefined);

        // Drop metadata dependencies before removing the scenario's SQL objects.
        const restored = await request.post(url, {
          ...options,
          data: { type: 'replace_metadata', args: { metadata } },
        });
        await expect(restored).toBeOK();
        await cleanCaptureDatabase(page, sql);
      },
      { auto: true },
    ],
  });
}

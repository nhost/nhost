import type { NhostClient } from '@nhost/nhost-js';

export interface GetFileSourceOptions {
  appClient: NhostClient;
  id: string;
  adminSecret: string;
  presignedUrlsEnabled?: boolean;
}

export async function getFileSource({
  appClient,
  id,
  adminSecret,
  presignedUrlsEnabled = true,
}: GetFileSourceOptions): Promise<URL | Blob> {
  if (presignedUrlsEnabled) {
    try {
      const { body } = await appClient.storage.getFilePresignedURL(id, {
        headers: {
          'x-hasura-admin-secret': adminSecret,
        },
      });

      if (body?.url) {
        const url = new URL(body.url);
        if (url.protocol === 'https:' || url.protocol === 'http:') {
          return url;
        }
      }
    } catch {
      // Fall through to fallback path if fetching presigned URL fails
    }
  }

  // Fallback: download the file as a Blob using the admin secret
  const { body: blob, status } = await appClient.storage.getFile(
    id,
    {},
    {
      headers: {
        'x-hasura-admin-secret': adminSecret,
      },
    },
  );

  if (status >= 400 || !blob) {
    throw new Error(`Storage returned status ${status}`);
  }

  return blob;
}

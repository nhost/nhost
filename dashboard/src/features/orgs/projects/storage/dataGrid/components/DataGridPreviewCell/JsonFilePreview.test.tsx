import { Blob as NodeBlob } from 'node:buffer';
import { createClient, type NhostClient } from '@nhost/nhost-js';
import { HttpResponse, http } from 'msw';
import { setupServer } from 'msw/node';
import { vi } from 'vitest';
import { mockMatchMediaValue } from '@/tests/mocks';
import { render, screen, TestUserEvent } from '@/tests/testUtils';
import DataGridPreviewCell from './DataGridPreviewCell';

const storageUrl = 'https://storage.example.test/v1';
const fileUrl = `${storageUrl}/files/file-id`;
let client: NhostClient;
const server = setupServer();

vi.mock('@/features/orgs/projects/hooks/useAppClient', () => ({
  useAppClient: () => client,
}));

vi.mock('@/features/orgs/projects/hooks/useProject', () => ({
  useProject: () => ({
    project: {
      id: 'project',
      config: { hasura: { adminSecret: 'test-secret' } },
    },
  }),
}));

beforeAll(() => {
  // jsdom's Blob does not implement text().
  vi.stubGlobal('Blob', NodeBlob);
  vi.stubGlobal('matchMedia', vi.fn().mockImplementation(mockMatchMediaValue));
  server.listen({ onUnhandledRequest: 'error' });
  client = createClient({ subdomain: 'local', region: 'local', storageUrl });
});

afterEach(() => {
  server.resetHandlers();
  vi.restoreAllMocks();
});

afterAll(() => {
  server.close();
  vi.unstubAllGlobals();
});

async function openPreview(presignedUrlsEnabled = true) {
  const user = new TestUserEvent();
  render(
    <DataGridPreviewCell
      id="file-id"
      mimeType="application/json; charset=utf-8"
      alt="sample.json"
      fetchBlob={async () => null}
      isDisabled={false}
      downloadExpiration={30}
      presignedUrlsEnabled={presignedUrlsEnabled}
    />,
  );
  await user.click(screen.getByRole('button', { name: 'sample.json' }));
}

it.each([true, false])(
  'renders JSON as literal text with presigned URLs enabled: %s',
  async (enabled) => {
    const json = '{"value":"<strong>text</strong>","id":9007199254740993}';
    const requests: Headers[] = [];
    server.use(
      http.get(fileUrl, ({ request }) => {
        requests.push(request.headers);
        return HttpResponse.text(json, {
          headers: { 'Content-Type': 'application/json' },
        });
      }),
    );
    const presign = vi.spyOn(client.storage, 'getFilePresignedURL');
    const createUrl = vi.spyOn(URL, 'createObjectURL');

    await openPreview(enabled);

    expect(await screen.findByRole('code')).toHaveTextContent(json);
    expect(screen.queryByRole('progressbar')).not.toBeInTheDocument();
    expect(
      screen.getByRole('dialog').querySelector('iframe, strong'),
    ).toBeNull();
    expect(presign).not.toHaveBeenCalled();
    expect(createUrl).not.toHaveBeenCalled();
    expect(requests).toHaveLength(1);
    expect(requests[0].get('x-hasura-admin-secret')).toBe('test-secret');
    expect(requests[0].get('range')).toBe('bytes=0-1048576');
  },
);

it('does not display a partial document when the file exceeds the preview limit', async () => {
  server.use(
    http.get(fileUrl, () =>
      HttpResponse.text('a'.repeat(1024 * 1024 + 1), { status: 206 }),
    ),
  );

  await openPreview();

  expect(
    await screen.findByText(/JSON previews are limited to 1 MiB/),
  ).toBeInTheDocument();
  expect(screen.queryByRole('progressbar')).not.toBeInTheDocument();
  expect(screen.queryByRole('code')).not.toBeInTheDocument();
});

it('shows a preview error instead of rendering a failed storage response', async () => {
  server.use(
    http.get(fileUrl, () =>
      HttpResponse.json({ error: 'Not found' }, { status: 404 }),
    ),
  );

  await openPreview();

  expect(await screen.findByRole('alert')).toHaveTextContent(
    'Could not load the JSON preview.',
  );
  expect(screen.queryByRole('progressbar')).not.toBeInTheDocument();
  expect(screen.queryByRole('code')).not.toBeInTheDocument();
});

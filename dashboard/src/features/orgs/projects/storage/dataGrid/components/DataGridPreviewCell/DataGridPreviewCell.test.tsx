import { toast } from 'react-hot-toast';
import { vi } from 'vitest';
import { mockMatchMediaValue } from '@/tests/mocks';
import { render, screen, TestUserEvent, waitFor } from '@/tests/testUtils';
import DataGridPreviewCell from './DataGridPreviewCell';

Object.defineProperty(window, 'matchMedia', {
  writable: true,
  value: vi.fn().mockImplementation(mockMatchMediaValue),
});

const mocks = vi.hoisted(() => ({
  useProject: vi.fn(),
  useAppClient: vi.fn(),
}));

vi.mock('@/features/orgs/projects/hooks/useProject', () => ({
  useProject: mocks.useProject,
}));

vi.mock('@/features/orgs/projects/hooks/useAppClient', () => ({
  useAppClient: mocks.useAppClient,
}));

describe('DataGridPreviewCell and FilePreviewDialog Fallbacks', () => {
  const adminSecret = 'my-admin-secret';
  const fileId = 'test-file-id';

  afterEach(() => {
    toast.remove();
    vi.restoreAllMocks();
  });

  beforeEach(() => {
    vi.clearAllMocks();
    mocks.useProject.mockReturnValue({
      project: {
        config: {
          hasura: {
            adminSecret,
          },
        },
      },
    });
  });

  it('FilePreviewDialog falls back to getFile when getFilePresignedURL fails', async () => {
    const user = new TestUserEvent();
    const getFilePresignedURLMock = vi
      .fn()
      .mockRejectedValue(new Error('Presigned URLs disabled'));
    const mockBlob = new Blob(['image data'], { type: 'image/png' });
    const getFileMock = vi.fn().mockResolvedValue({
      body: mockBlob,
      status: 200,
    });

    mocks.useAppClient.mockReturnValue({
      storage: {
        getFilePresignedURL: getFilePresignedURLMock,
        getFile: getFileMock,
      },
    });

    const createObjectURLSpy = vi
      .spyOn(URL, 'createObjectURL')
      .mockReturnValue('blob:http://localhost/test-blob-url');

    render(
      <DataGridPreviewCell
        id={fileId}
        mimeType="image/png"
        alt="Test Image"
        fetchBlob={async () => null}
        isDisabled={false}
        downloadExpiration={30}
      />,
    );

    // Open preview dialog (images are previewable)
    const button = screen.getByRole('button');
    await user.click(button);

    // Verify it tries to get presigned URL first, then falls back to getFile with admin secret
    await waitFor(() => {
      expect(getFilePresignedURLMock).toHaveBeenCalledWith(fileId, {
        headers: { 'x-hasura-admin-secret': adminSecret },
      });
      expect(getFileMock).toHaveBeenCalledWith(
        fileId,
        {},
        {
          headers: { 'x-hasura-admin-secret': adminSecret },
        },
      );
    });

    // Check that createObjectURL was called with the blob
    expect(createObjectURLSpy).toHaveBeenCalledWith(mockBlob);

    // Check that preview dialog displays image with the mocked blob url
    const img = await screen.findByRole('img');
    expect(img).toHaveAttribute('src', 'blob:http://localhost/test-blob-url');
  });

  it.each([
    { mimeType: 'text/html', name: 'page.html', presignedUrlsEnabled: false },
    {
      mimeType: 'application/xml',
      presignedUrl: 'blob:invalid',
      name: 'data.xml',
      presignedUrlsEnabled: true,
    },
    {
      mimeType: 'application/pdf',
      name: 'file.pdf',
      presignedUrlsEnabled: true,
    },
  ])(
    'downloads $mimeType when a presigned URL is unavailable',
    async ({ mimeType, name, presignedUrlsEnabled, presignedUrl }) => {
      const user = new TestUserEvent();
      const getFilePresignedURL = presignedUrl
        ? vi.fn().mockResolvedValue({ body: { url: presignedUrl } })
        : vi.fn().mockRejectedValue(new Error('Unavailable'));
      const blob = new Blob(['file contents'], { type: mimeType });
      const getFile = vi.fn().mockResolvedValue({ body: blob, status: 200 });
      mocks.useAppClient.mockReturnValue({
        storage: { getFilePresignedURL, getFile },
      });

      const createObjectURL = vi
        .spyOn(URL, 'createObjectURL')
        .mockReturnValue('blob:download');
      const open = vi.spyOn(window, 'open').mockReturnValue(null);
      const click = vi
        .spyOn(HTMLAnchorElement.prototype, 'click')
        .mockImplementation(() => {});

      render(
        <DataGridPreviewCell
          id={fileId}
          mimeType={mimeType}
          alt={name}
          fetchBlob={async () => null}
          isDisabled={false}
          downloadExpiration={30}
          presignedUrlsEnabled={presignedUrlsEnabled}
        />,
      );

      await user.click(screen.getByRole('button', { name }));

      expect(await screen.findByText('Download started.')).toBeInTheDocument();
      expect(getFilePresignedURL).toHaveBeenCalledTimes(
        presignedUrlsEnabled ? 1 : 0,
      );
      expect(getFile).toHaveBeenCalledWith(
        fileId,
        {},
        { headers: { 'x-hasura-admin-secret': adminSecret } },
      );
      expect(open).not.toHaveBeenCalled();
      expect(createObjectURL).toHaveBeenCalledExactlyOnceWith(
        expect.objectContaining({
          type: 'application/octet-stream',
          size: blob.size,
        }),
      );
      expect(click).toHaveBeenCalledOnce();
      expect(click.mock.contexts[0]).toMatchObject({
        href: 'blob:download',
        download: name,
      });
    },
  );

  it('opens a presigned URL in a new tab without fetching a blob', async () => {
    const user = new TestUserEvent();
    const url = 'https://storage.example.com/file.pdf';
    const getFilePresignedURL = vi.fn().mockResolvedValue({ body: { url } });
    const getFile = vi.fn();
    mocks.useAppClient.mockReturnValue({
      storage: { getFilePresignedURL, getFile },
    });
    const open = vi.spyOn(window, 'open').mockReturnValue(null);

    render(
      <DataGridPreviewCell
        id={fileId}
        mimeType="application/pdf"
        alt="file.pdf"
        fetchBlob={async () => null}
        isDisabled={false}
        downloadExpiration={30}
      />,
    );

    await user.click(screen.getByRole('button', { name: 'file.pdf' }));

    expect(
      await screen.findByText('File opened in a new tab.'),
    ).toBeInTheDocument();
    expect(open).toHaveBeenCalledExactlyOnceWith(
      url,
      '_blank',
      'noopener noreferrer',
    );
    expect(getFile).not.toHaveBeenCalled();
  });
});

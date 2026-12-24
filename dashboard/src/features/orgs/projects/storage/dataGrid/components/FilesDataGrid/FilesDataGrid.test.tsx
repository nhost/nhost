import { HttpResponse, http } from 'msw';
import { setupServer } from 'msw/node';
import { ErrorBoundary } from 'react-error-boundary';
import toast from 'react-hot-toast';
import { vi } from 'vitest';
import { DataGridQueryParamsProvider } from '@/features/orgs/projects/database/dataGrid/components/DataBrowserGrid/DataGridQueryParamsProvider';
import { DATA_GRID_FILTER_STORAGE_KEY } from '@/features/orgs/projects/database/dataGrid/utils/PersistentDataGridFilterStorage';
import { COLUMN_CONFIGURATION_STORAGE_KEY } from '@/features/orgs/projects/storage/dataGrid/utils/PersistentDataTableConfigurationStorage';
import { mockMultipartFormData } from '@/tests/mock-multipart-form-data';
import { mockMatchMediaValue } from '@/tests/mocks';
import { getProjectQuery } from '@/tests/msw/mocks/graphql/getProjectQuery';
import nhostGraphQLLink from '@/tests/msw/mocks/graphql/nhostGraphQLLink';
import tokenQuery from '@/tests/msw/mocks/rest/tokenQuery';
import {
  mockScrollIntoViewAndPointerCapture,
  render,
  screen,
  TestUserEvent,
  waitFor,
  within,
} from '@/tests/testUtils';
import FilesDataGrid from './FilesDataGrid';

const mocks = vi.hoisted(() => {
  return {
    useRouter: vi.fn(),
  };
});

vi.mock('next/router', () => ({
  // `useRemoveQueryParamsFromUrl`, which the filter popover calls when filters
  // are applied, uses the default `Router` instead of `useRouter`.
  default: { query: {}, pathname: '/', push: vi.fn() },
  useRouter: mocks.useRouter,
}));

const bucketId = 'bucket-1';

const mockBucket = {
  id: bucketId,
  maxUploadFileSize: 50_000_000,
  minUploadFileSize: 0,
  presignedUrlsEnabled: false,
  downloadExpiration: 30,
  createdAt: '2026-01-01T00:00:00Z',
  updatedAt: '2026-01-01T00:00:00Z',
  cacheControl: 'max-age=3600',
};

function renderFilesDataGrid(bucket = mockBucket) {
  return render(
    <DataGridQueryParamsProvider storageKey={`storage:${bucketId}`}>
      <FilesDataGrid bucket={bucket} />
    </DataGridQueryParamsProvider>,
  );
}

let capturedFilesVariables: Record<string, unknown> | undefined;
let capturedAggregateVariables: Record<string, unknown> | undefined;

const getFilesHandler = nhostGraphQLLink.query('getFiles', ({ variables }) => {
  capturedFilesVariables = variables;
  return HttpResponse.json({
    data: { files: [] },
  });
});

const getFilesAggregateHandler = nhostGraphQLLink.query(
  'getFilesAggregate',
  ({ variables }) => {
    capturedAggregateVariables = variables;
    return HttpResponse.json({
      data: {
        filesAggregate: { aggregate: { count: 0 } },
      },
    });
  },
);

const STORAGE_URL = 'https://local.storage.local.nhost.run/v1';

// The toolbar's maintenance button checks for orphaned files and broken
// metadata when it mounts.
const storageMaintenanceHandlers = [
  http.post(`${STORAGE_URL}/ops/list-orphans`, () =>
    HttpResponse.json({ files: [] }),
  ),
  http.post(`${STORAGE_URL}/ops/list-broken-metadata`, () =>
    HttpResponse.json({ metadata: [] }),
  ),
];

const server = setupServer(
  tokenQuery,
  getProjectQuery,
  getFilesHandler,
  getFilesAggregateHandler,
  ...storageMaintenanceHandlers,
);

beforeAll(() => {
  server.listen();
});
afterEach(() => {
  server.resetHandlers();
  capturedFilesVariables = undefined;
  capturedAggregateVariables = undefined;
  localStorage.removeItem(DATA_GRID_FILTER_STORAGE_KEY);
});
afterAll(() => server.close());

describe('FilesDataGrid integration', () => {
  beforeEach(() => {
    mocks.useRouter.mockReturnValue({
      pathname: '/orgs/xyz/projects/test-project/storage/[bucketId]',
      query: { orgSlug: 'xyz', appSubdomain: 'test-project', bucketId },
      push: vi.fn(),
      replace: vi.fn(),
      events: { on: vi.fn(), off: vi.fn(), emit: vi.fn() },
      isReady: true,
    });
  });

  it('passes only the bucket filter to the query when no filters are active', async () => {
    renderFilesDataGrid();

    await waitFor(() => {
      expect(capturedFilesVariables).toBeDefined();
    });

    expect(capturedFilesVariables?.where).toEqual({
      bucketId: { _eq: bucketId },
    });
    expect(capturedAggregateVariables?.where).toEqual({
      bucketId: { _eq: bucketId },
    });
  });

  it('passes filter conditions in the where clause when filters are seeded in localStorage', async () => {
    const filters = [
      { id: 'f1', column: 'name', op: 'ILIKE', value: '%test%' },
    ];
    localStorage.setItem(
      DATA_GRID_FILTER_STORAGE_KEY,
      JSON.stringify({ [`storage:${bucketId}`]: filters }),
    );

    renderFilesDataGrid();

    await waitFor(() => {
      expect(capturedFilesVariables).toBeDefined();
    });

    const expectedWhere = {
      _and: [{ bucketId: { _eq: bucketId } }, { name: { _ilike: '%test%' } }],
    };

    expect(capturedFilesVariables?.where).toEqual(expectedWhere);
    expect(capturedAggregateVariables?.where).toEqual(expectedWhere);
  });

  it('shows "No matches found" and a reset button when filters are active', async () => {
    const filters = [
      { id: 'f1', column: 'mimeType', op: '=', value: 'image/png' },
    ];
    localStorage.setItem(
      DATA_GRID_FILTER_STORAGE_KEY,
      JSON.stringify({ [`storage:${bucketId}`]: filters }),
    );

    renderFilesDataGrid();

    await waitFor(() => {
      expect(screen.getByText(/No matches found/)).toBeInTheDocument();
      expect(
        screen.getByRole('button', {
          name: 'Click here to reset your filters',
        }),
      ).toBeInTheDocument();
    });
  });

  it('shows "No files are uploaded yet." when no filters are active', async () => {
    renderFilesDataGrid();

    await waitFor(() => {
      expect(
        screen.getByText('No files are uploaded yet.'),
      ).toBeInTheDocument();
    });
  });
});

describe('FilesDataGrid pagination bounds', () => {
  function mockRouterAtPage(page?: string) {
    mocks.useRouter.mockReturnValue({
      pathname: '/orgs/xyz/projects/test-project/storage/[bucketId]',
      query: {
        orgSlug: 'xyz',
        appSubdomain: 'test-project',
        bucketId,
        ...(page ? { page } : {}),
      },
      push: vi.fn(),
      replace: vi.fn(),
      events: { on: vi.fn(), off: vi.fn(), emit: vi.fn() },
      isReady: true,
    });
  }

  // FilesDataGrid paginates at limit=10, so 30 files span 3 pages.
  function seedFileCount(count: number) {
    server.use(
      nhostGraphQLLink.query('getFilesAggregate', () =>
        HttpResponse.json({
          data: { filesAggregate: { aggregate: { count } } },
        }),
      ),
    );
  }

  it('disables Previous and enables Next on the first page', async () => {
    seedFileCount(30);
    mockRouterAtPage();

    renderFilesDataGrid();

    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Next page' })).toBeEnabled();
    });
    expect(
      screen.getByRole('button', { name: 'Previous page' }),
    ).toBeDisabled();
  });

  it('disables Next and enables Previous on the last page', async () => {
    seedFileCount(30);
    mockRouterAtPage('3');

    renderFilesDataGrid();

    await waitFor(() => {
      expect(
        screen.getByRole('button', { name: 'Previous page' }),
      ).toBeEnabled();
    });
    expect(screen.getByRole('button', { name: 'Next page' })).toBeDisabled();
  });
});

// Characterization tests: they record how the files grid behaves today, so
// replacing the grid underneath it can't change that behavior unnoticed.

const catFile = {
  id: 'file-1',
  bucketId,
  name: 'cat.png',
  size: 1024,
  mimeType: 'image/png',
  etag: '"etag-1"',
  isUploaded: true,
  uploadedByUserId: 'user-1',
  createdAt: '2026-03-01T10:00:00Z',
  updatedAt: '2026-03-02T11:30:00Z',
};

const notesFile = {
  id: 'file-2',
  bucketId,
  name: 'notes.txt',
  size: 12,
  mimeType: 'text/plain',
  etag: '"etag-2"',
  isUploaded: true,
  uploadedByUserId: 'user-1',
  createdAt: '2026-03-03T09:00:00Z',
  updatedAt: '2026-03-03T09:00:00Z',
};

const pendingFile = {
  id: 'file-3',
  bucketId,
  name: 'pending.bin',
  size: 0,
  mimeType: 'application/octet-stream',
  etag: null,
  isUploaded: false,
  uploadedByUserId: null,
  createdAt: null,
  updatedAt: '2026-03-04T08:00:00Z',
};

let filesRequests: Record<string, unknown>[] = [];

interface MockFilesOptions {
  /**
   * Error message the files query fails with.
   */
  filesError?: string;
  /**
   * Total number of files reported by the count query. Defaults to the number
   * of files.
   */
  count?: number;
  /**
   * Called for each files request after it is recorded. When it returns a
   * promise, the response waits for it.
   */
  delay?: () => Promise<void> | undefined;
}

/**
 * A promise to hold a response back until the test opens it.
 */
function createGate() {
  let open = () => {};
  const promise = new Promise<void>((resolve) => {
    open = resolve;
  });

  return { promise, open };
}

function mockFiles(
  files: Record<string, unknown>[],
  { filesError, count, delay }: MockFilesOptions = {},
) {
  server.use(
    nhostGraphQLLink.query('getFiles', async ({ variables }) => {
      filesRequests.push(variables);
      await delay?.();

      if (filesError) {
        return HttpResponse.json({ errors: [{ message: filesError }] });
      }

      return HttpResponse.json({ data: { files } });
    }),
    nhostGraphQLLink.query('getFilesAggregate', () =>
      HttpResponse.json({
        data: {
          filesAggregate: { aggregate: { count: count ?? files.length } },
        },
      }),
    ),
    http.get(`${STORAGE_URL}/files/:id`, () =>
      HttpResponse.arrayBuffer(new Uint8Array([137, 80, 78, 71]).buffer, {
        headers: { 'Content-Type': 'image/png' },
      }),
    ),
  );
}

function findRows() {
  return screen.findAllByRole('row');
}

/**
 * Returns the cell of a column in a row. Cell IDs are `<row index>_<column
 * ID>`, which is easier to read than the cell's position in the row.
 */
function getCell(rowIndex: number, columnId: string) {
  const cell = document.getElementById(`${rowIndex}_${columnId}`);

  if (!cell) {
    throw new Error(`Cell ${rowIndex}_${columnId} not found`);
  }

  return cell;
}

/**
 * The toolbar's filter and column-view buttons only hold an icon and have no
 * accessible name, so they are found by their icon.
 */
function getToolbarButton(icon: 'funnel' | 'columns-3') {
  const button = document.querySelector(`.lucide-${icon}`)?.closest('button');

  if (!button) {
    throw new Error(`Toolbar button with icon ${icon} not found`);
  }

  return button;
}

describe('FilesDataGrid with files', () => {
  let createObjectURL: ReturnType<typeof vi.spyOn>;
  let revokeObjectURL: ReturnType<typeof vi.spyOn>;
  let routerPush: ReturnType<typeof vi.fn>;

  function mockRouterQuery(query: Record<string, string> = {}) {
    mocks.useRouter.mockReturnValue({
      pathname: '/orgs/xyz/projects/test-project/storage/[bucketId]',
      query: {
        orgSlug: 'xyz',
        appSubdomain: 'test-project',
        bucketId,
        ...query,
      },
      push: routerPush,
      replace: vi.fn(),
      events: { on: vi.fn(), off: vi.fn(), emit: vi.fn() },
      isReady: true,
    });
  }

  beforeAll(() => {
    Object.defineProperty(window, 'matchMedia', {
      writable: true,
      value: vi.fn(mockMatchMediaValue),
    });
    mockScrollIntoViewAndPointerCapture();
  });

  beforeEach(() => {
    routerPush = vi.fn();
    mockRouterQuery();
    createObjectURL = vi
      .spyOn(URL, 'createObjectURL')
      .mockReturnValue('blob:thumbnail');
    revokeObjectURL = vi
      .spyOn(URL, 'revokeObjectURL')
      .mockImplementation(() => {});
    filesRequests = [];
  });

  afterEach(() => {
    createObjectURL.mockRestore();
    revokeObjectURL.mockRestore();
    toast.remove();
    localStorage.clear();
  });

  describe('rows and columns', () => {
    it('shows a row per file with the columns in order', async () => {
      mockFiles([catFile, notesFile, pendingFile]);
      renderFilesDataGrid();

      expect(await findRows()).toHaveLength(3);
      expect(
        screen.getAllByRole('columnheader').map((header) => header.textContent),
      ).toEqual([
        'id',
        'name',
        'size',
        'mimeType',
        'createdAt',
        'updatedAt',
        'bucketId',
        'etag',
        'isUploaded',
        'uploadedByUserId',
      ]);
      expect(screen.getByText('Preview')).toBeInTheDocument();
    });

    it('shows each value in its column', async () => {
      mockFiles([catFile, notesFile, pendingFile]);
      renderFilesDataGrid();
      await findRows();

      expect(getCell(0, 'id')).toHaveTextContent('file-1');
      expect(getCell(0, 'name')).toHaveTextContent('cat.png');
      expect(getCell(0, 'size')).toHaveTextContent('1024');
      expect(getCell(0, 'mimeType')).toHaveTextContent('image/png');
      expect(getCell(0, 'createdAt')).toHaveTextContent(
        new Date(catFile.createdAt).toLocaleString(),
      );
      expect(getCell(0, 'updatedAt')).toHaveTextContent(
        new Date(catFile.updatedAt).toLocaleString(),
      );
      expect(getCell(0, 'bucketId')).toHaveTextContent(bucketId);
      expect(getCell(0, 'etag')).toHaveTextContent('"etag-1"');
      expect(getCell(0, 'isUploaded')).toHaveTextContent('true');
      expect(getCell(0, 'uploadedByUserId')).toHaveTextContent('user-1');

      expect(getCell(2, 'createdAt')).toHaveTextContent('null');
      expect(getCell(2, 'isUploaded')).toHaveTextContent('false');
    });

    it('shows a copy button on every cell except preview, boolean, and empty ones', async () => {
      mockFiles([catFile, notesFile, pendingFile]);
      renderFilesDataGrid();
      await findRows();

      for (const columnId of ['id', 'name', 'mimeType', 'etag']) {
        expect(
          within(getCell(0, columnId)).getByRole('button', {
            name: 'Copy value',
          }),
        ).toBeInTheDocument();
      }
      for (const [rowIndex, columnId] of [
        [0, 'preview-column'],
        [0, 'isUploaded'],
        [2, 'etag'],
      ] as const) {
        expect(
          within(getCell(rowIndex, columnId)).queryByRole('button', {
            name: 'Copy value',
          }),
        ).not.toBeInTheDocument();
      }
    });
  });

  describe('sorting', () => {
    it('orders by updatedAt descending by default', async () => {
      mockFiles([catFile, notesFile]);
      renderFilesDataGrid();
      await findRows();

      expect(filesRequests.at(-1)?.order_by).toEqual({ updatedAt: 'desc' });
    });

    it('sorts by a column on the server when its header is clicked', async () => {
      const user = new TestUserEvent();
      mockFiles([catFile, notesFile]);
      renderFilesDataGrid();
      await findRows();

      const header = screen.getByRole('columnheader', { name: 'name' });

      await user.click(header);
      await waitFor(() => {
        expect(filesRequests.at(-1)?.order_by).toEqual({ name: 'asc' });
      });

      await user.click(header);
      await waitFor(() => {
        expect(filesRequests.at(-1)?.order_by).toEqual({ name: 'desc' });
      });
    });
  });

  describe('loading, errors, and pagination', () => {
    it('shows a spinner while the files load', async () => {
      const gate = createGate();
      mockFiles([notesFile], { delay: () => gate.promise });
      renderFilesDataGrid();

      expect(await screen.findByRole('progressbar')).toBeInTheDocument();

      gate.open();

      await findRows();
      expect(screen.queryByRole('progressbar')).not.toBeInTheDocument();
    });

    it('keeps showing the current files while a new sort loads', async () => {
      const user = new TestUserEvent();
      const gate = createGate();
      mockFiles([notesFile], {
        delay: () => (filesRequests.length > 1 ? gate.promise : undefined),
      });
      renderFilesDataGrid();
      await findRows();

      await user.click(screen.getByRole('columnheader', { name: 'name' }));

      expect(await screen.findByRole('progressbar')).toBeInTheDocument();
      expect(getCell(0, 'name')).toHaveTextContent('notes.txt');

      gate.open();

      await waitFor(() => {
        expect(screen.queryByRole('progressbar')).not.toBeInTheDocument();
      });
    });

    it('passes query errors to the error boundary when no filters are active', async () => {
      const consoleError = vi
        .spyOn(console, 'error')
        .mockImplementation(() => {});
      mockFiles([], { filesError: 'permission denied' });

      render(
        <ErrorBoundary
          fallbackRender={({ error }) => <p>Caught: {error.message}</p>}
        >
          <DataGridQueryParamsProvider storageKey={`storage:${bucketId}`}>
            <FilesDataGrid bucket={mockBucket} />
          </DataGridQueryParamsProvider>
        </ErrorBoundary>,
      );

      expect(
        await screen.findByText('Caught: permission denied'),
      ).toBeInTheDocument();
      consoleError.mockRestore();
    });

    it('requests the page from the URL as an offset', async () => {
      mockRouterQuery({ page: '2' });
      mockFiles([notesFile], { count: 30 });
      renderFilesDataGrid();
      await findRows();

      expect(filesRequests.at(-1)).toEqual(
        expect.objectContaining({ limit: 10, offset: 10 }),
      );
    });

    it('goes to the next page through the URL', async () => {
      const user = new TestUserEvent();
      mockFiles([notesFile], { count: 30 });
      renderFilesDataGrid();
      await findRows();

      await user.click(screen.getByRole('button', { name: 'Next page' }));

      expect(routerPush).toHaveBeenCalledWith(
        expect.objectContaining({
          query: expect.objectContaining({ page: '2' }),
        }),
      );
    });
  });

  describe('preview', () => {
    it('shows thumbnails for uploaded images only', async () => {
      mockFiles([catFile, notesFile, pendingFile]);
      renderFilesDataGrid();
      await findRows();

      expect(
        await within(getCell(0, 'preview-column')).findByRole('img', {
          name: 'cat.png',
        }),
      ).toHaveAttribute('src', 'blob:thumbnail');
      expect(
        within(getCell(1, 'preview-column')).queryByRole('img'),
      ).not.toBeInTheDocument();
      expect(
        within(getCell(2, 'preview-column')).getByRole('button', {
          name: 'pending.bin',
        }),
      ).toBeDisabled();
    });

    it('turns thumbnails off with the Preview switch and remembers it per project', async () => {
      const user = new TestUserEvent();
      mockFiles([catFile, notesFile]);
      renderFilesDataGrid();
      await findRows();
      await within(getCell(0, 'preview-column')).findByRole('img');

      const previewSwitch = screen.getByRole('switch');
      expect(previewSwitch).toBeChecked();

      await user.click(previewSwitch);

      await waitFor(() => {
        expect(
          within(getCell(0, 'preview-column')).queryByRole('img'),
        ).not.toBeInTheDocument();
      });
      expect(
        Object.values(JSON.parse(localStorage.getItem('preview') ?? '{}')),
      ).toEqual([false]);
    });
  });

  describe('selection and delete', () => {
    it('only lets uploaded files be selected', async () => {
      const user = new TestUserEvent();
      mockFiles([catFile, notesFile, pendingFile]);
      renderFilesDataGrid();
      await findRows();

      const [selectAll, , , pendingCheckbox] = screen.getAllByRole('checkbox');
      expect(pendingCheckbox).toBeDisabled();

      await user.click(selectAll);

      expect(await screen.findByText('2 selected')).toBeInTheDocument();
    });

    it('replaces the toolbar with the selection bar while files are selected', async () => {
      const user = new TestUserEvent();
      mockFiles([catFile, notesFile]);
      renderFilesDataGrid();
      await findRows();

      expect(
        screen.getByRole('button', { name: 'Upload' }),
      ).toBeInTheDocument();

      await user.click(screen.getAllByRole('checkbox')[1]);

      expect(await screen.findByText('1 selected')).toBeInTheDocument();
      expect(
        screen.getByRole('button', { name: 'Delete' }),
      ).toBeInTheDocument();
      expect(
        screen.queryByRole('button', { name: 'Upload' }),
      ).not.toBeInTheDocument();
    });

    it('deletes the selected files after confirmation and refetches', async () => {
      const user = new TestUserEvent();
      const deletedFileIds: string[] = [];
      mockFiles([catFile, notesFile]);
      server.use(
        http.delete(`${STORAGE_URL}/files/:id`, ({ params }) => {
          deletedFileIds.push(params.id as string);

          return new HttpResponse(null, { status: 204 });
        }),
      );
      renderFilesDataGrid();
      await findRows();
      const [, firstFile, secondFile] = screen.getAllByRole('checkbox');

      await user.click(firstFile);
      await user.click(secondFile);
      await user.click(screen.getByRole('button', { name: 'Delete' }));

      const dialog = await screen.findByRole('alertdialog');
      expect(within(dialog).getByText('Delete 2 files')).toBeInTheDocument();
      const requestsBeforeDelete = filesRequests.length;

      await user.click(
        within(dialog).getByRole('button', { name: 'Delete 2 Files' }),
      );

      expect(
        await screen.findByText('2 files were successfully deleted.'),
      ).toBeInTheDocument();
      expect(deletedFileIds.sort()).toEqual(['file-1', 'file-2']);
      await waitFor(() => {
        expect(filesRequests.length).toBeGreaterThan(requestsBeforeDelete);
      });
      expect(screen.queryByText('2 selected')).not.toBeInTheDocument();
    });

    // Known issue: the deletions are awaited with Promise.allSettled, which
    // never rejects, so a failed deletion is still reported as a success.
    it('reports success even when a deletion fails', async () => {
      const user = new TestUserEvent();
      mockFiles([catFile, notesFile]);
      server.use(
        http.delete(`${STORAGE_URL}/files/:id`, () =>
          HttpResponse.json(
            { error: { message: 'Forbidden' } },
            { status: 403 },
          ),
        ),
      );
      renderFilesDataGrid();
      await findRows();

      await user.click(screen.getAllByRole('checkbox')[1]);
      await user.click(screen.getByRole('button', { name: 'Delete' }));
      await user.click(
        within(await screen.findByRole('alertdialog')).getByRole('button', {
          name: 'Delete',
        }),
      );

      expect(
        await screen.findByText('The file was successfully deleted.'),
      ).toBeInTheDocument();
    });
  });

  describe('upload', () => {
    mockMultipartFormData();

    function getFileInput() {
      const input =
        document.querySelector<HTMLInputElement>('input[type="file"]');

      if (!input) {
        throw new Error('File input not found');
      }

      return input;
    }

    it('uploads the file with its encoded name and refetches', async () => {
      const user = new TestUserEvent();
      const uploads: { bucketId: unknown; metadata: unknown; name: string }[] =
        [];
      mockFiles([catFile, notesFile]);
      server.use(
        http.post(`${STORAGE_URL}/files`, async ({ request }) => {
          const data = await request.formData();
          const file = data.get('file[]') as File;
          const metadata = data.get('metadata[]');

          uploads.push({
            bucketId: data.get('bucket-id'),
            metadata: JSON.parse(
              typeof metadata === 'string'
                ? metadata
                : await (metadata as Blob).text(),
            ),
            name: file.name,
          });

          return HttpResponse.json(
            { processedFiles: [{ id: 'file-new', bucketId }] },
            { status: 201 },
          );
        }),
      );
      renderFilesDataGrid();
      await findRows();
      const requestsBeforeUpload = filesRequests.length;

      await user.upload(
        getFileInput(),
        new File(['hello'], 'hello world.txt', { type: 'text/plain' }),
      );

      expect(
        await screen.findByText(
          'File has been uploaded successfully (file-new)',
        ),
      ).toBeInTheDocument();
      expect(uploads).toEqual([
        {
          bucketId,
          metadata: { name: 'hello%20world.txt' },
          name: 'hello world.txt',
        },
      ]);
      await waitFor(() => {
        expect(filesRequests.length).toBeGreaterThan(requestsBeforeUpload);
      });
      expect(getFileInput()).toHaveValue('');
    });

    it('opens the file picker from the Upload button', async () => {
      const user = new TestUserEvent();
      const openPicker = vi.fn();
      mockFiles([notesFile]);
      renderFilesDataGrid();
      await findRows();
      getFileInput().addEventListener('click', openPicker);

      await user.click(screen.getByRole('button', { name: 'Upload' }));

      expect(openPicker).toHaveBeenCalledTimes(1);
    });

    it('rejects files larger than the bucket limit', async () => {
      const user = new TestUserEvent();
      const uploadRequest = vi.fn();
      mockFiles([catFile, notesFile]);
      server.use(
        http.post(`${STORAGE_URL}/files`, () => {
          uploadRequest();

          return HttpResponse.json({ processedFiles: [] });
        }),
      );
      renderFilesDataGrid({ ...mockBucket, maxUploadFileSize: 4 });
      await findRows();

      await user.upload(
        getFileInput(),
        new File(['hello'], 'hello.txt', { type: 'text/plain' }),
      );

      expect(
        await screen.findByText(
          'File size cannot be larger than the maximum allowed size of 0.000004 MB.',
        ),
      ).toBeInTheDocument();
      expect(uploadRequest).not.toHaveBeenCalled();
    });

    it('shows the error when the upload fails', async () => {
      const user = new TestUserEvent();
      mockFiles([catFile, notesFile]);
      server.use(
        http.post(`${STORAGE_URL}/files`, () =>
          HttpResponse.json(
            { error: { message: 'Upload rejected' } },
            { status: 403 },
          ),
        ),
      );
      renderFilesDataGrid();
      await findRows();

      await user.upload(
        getFileInput(),
        new File(['hello'], 'hello.txt', { type: 'text/plain' }),
      );

      expect(await screen.findByText('Upload rejected')).toBeInTheDocument();
    });
  });

  describe('filters', () => {
    it('applies a filter from the filter popover and saves it for the bucket', async () => {
      const user = new TestUserEvent();
      mockFiles([catFile, notesFile]);
      renderFilesDataGrid();
      await findRows();

      await user.click(getToolbarButton('funnel'));
      const popover = await screen.findByRole('dialog');
      await user.click(
        within(popover).getByRole('button', { name: 'Add filter' }),
      );
      await user.click(within(popover).getAllByRole('combobox')[0]);

      const columnOptions = await screen.findAllByRole('option');
      expect(
        columnOptions.map((option) => option.textContent?.split(' ')[0]),
      ).toEqual([
        'id',
        'name',
        'size',
        'mimeType',
        'createdAt',
        'updatedAt',
        'etag',
        'isUploaded',
        'uploadedByUserId',
      ]);

      await user.click(columnOptions[1]);
      await user.type(
        within(popover).getByPlaceholderText('Enter a value'),
        'cat.png',
      );
      await user.click(
        within(popover).getByRole('button', { name: 'Apply filter' }),
      );

      await waitFor(() => {
        expect(filesRequests.at(-1)?.where).toEqual({
          _and: [{ bucketId: { _eq: bucketId } }, { name: { _eq: 'cat.png' } }],
        });
      });
      expect(
        JSON.parse(localStorage.getItem(DATA_GRID_FILTER_STORAGE_KEY) ?? '{}')[
          `storage:${bucketId}`
        ],
      ).toEqual([
        expect.objectContaining({ column: 'name', op: '=', value: 'cat.png' }),
      ]);
    });

    it('shows the query error with a link that resets the filters', async () => {
      const user = new TestUserEvent();
      localStorage.setItem(
        DATA_GRID_FILTER_STORAGE_KEY,
        JSON.stringify({
          [`storage:${bucketId}`]: [
            { id: 'f1', column: 'size', op: '>', value: 'large' },
          ],
        }),
      );
      mockFiles([catFile], {
        filesError: 'invalid input syntax for type bigint: "large"',
      });
      renderFilesDataGrid();

      expect(
        await screen.findByText(
          /Error: invalid input syntax for type bigint: "large"/,
        ),
      ).toBeInTheDocument();

      mockFiles([catFile]);
      await user.click(
        screen.getByRole('button', {
          name: 'Click here to reset your filters',
        }),
      );

      await waitFor(() => {
        expect(filesRequests.at(-1)?.where).toEqual({
          bucketId: { _eq: bucketId },
        });
      });
      await findRows();
      expect(getCell(0, 'name')).toHaveTextContent('cat.png');
    });
  });

  describe('filter operators', () => {
    async function addNameFilter(user: TestUserEvent) {
      await user.click(getToolbarButton('funnel'));
      const popover = await screen.findByRole('dialog');
      await user.click(
        within(popover).getByRole('button', { name: 'Add filter' }),
      );
      await user.click(within(popover).getAllByRole('combobox')[0]);
      await user.click(await screen.findByRole('option', { name: /^name/ }));

      return popover;
    }

    async function chooseOperator(
      user: TestUserEvent,
      popover: HTMLElement,
      operator: string,
    ) {
      await user.click(within(popover).getAllByRole('combobox')[1]);
      await user.click(
        await screen.findByRole('option', {
          name: new RegExp(`^\\[${operator}\\]`),
        }),
      );
    }

    it('fills in %% for pattern operators and applies them', async () => {
      const user = new TestUserEvent();
      mockFiles([catFile, notesFile]);
      renderFilesDataGrid();
      await findRows();

      const popover = await addNameFilter(user);
      await chooseOperator(user, popover, 'ILIKE');

      const value = within(popover).getByPlaceholderText('Enter a value');
      expect(value).toHaveValue('%%');

      await user.clear(value);
      await user.type(value, '%cat%');
      await user.click(
        within(popover).getByRole('button', { name: 'Apply filter' }),
      );

      await waitFor(() => {
        expect(filesRequests.at(-1)?.where).toEqual({
          _and: [
            { bucketId: { _eq: bucketId } },
            { name: { _ilike: '%cat%' } },
          ],
        });
      });
    });

    it('disables the value for IS NULL and applies it', async () => {
      const user = new TestUserEvent();
      mockFiles([catFile, notesFile]);
      renderFilesDataGrid();
      await findRows();

      const popover = await addNameFilter(user);
      await chooseOperator(user, popover, 'IS');

      const value = within(popover).getByPlaceholderText('Enter a value');
      expect(value).toHaveValue('NULL');
      expect(value).toBeDisabled();

      await user.click(
        within(popover).getByRole('button', { name: 'Apply filter' }),
      );

      await waitFor(() => {
        expect(filesRequests.at(-1)?.where).toEqual({
          _and: [{ bucketId: { _eq: bucketId } }, { name: { _is_null: true } }],
        });
      });
    });
  });

  describe('table view', () => {
    it('applies the saved column order', async () => {
      localStorage.setItem(
        COLUMN_CONFIGURATION_STORAGE_KEY,
        JSON.stringify({
          '': {
            columnVisibility: {},
            columnOrder: ['selection-column', 'preview-column', 'name', 'id'],
          },
        }),
      );
      mockFiles([catFile, notesFile]);
      renderFilesDataGrid();
      await findRows();

      expect(
        screen
          .getAllByRole('columnheader')
          .slice(0, 3)
          .map((header) => header.textContent),
      ).toEqual(['name', 'id', 'size']);
    });

    it('resets the saved column order and visibility', async () => {
      const user = new TestUserEvent();
      localStorage.setItem(
        COLUMN_CONFIGURATION_STORAGE_KEY,
        JSON.stringify({
          '': {
            columnVisibility: { etag: false },
            columnOrder: ['selection-column', 'preview-column', 'name', 'id'],
          },
        }),
      );
      mockFiles([catFile, notesFile]);
      renderFilesDataGrid();
      await findRows();

      await user.click(getToolbarButton('columns-3'));
      await user.click(await screen.findByRole('button', { name: 'Reset' }));

      await waitFor(() => {
        expect(
          screen
            .getAllByRole('columnheader')
            .map((header) => header.textContent),
        ).toEqual([
          'id',
          'name',
          'size',
          'mimeType',
          'createdAt',
          'updatedAt',
          'bucketId',
          'etag',
          'isUploaded',
          'uploadedByUserId',
        ]);
      });
      expect(
        JSON.parse(
          localStorage.getItem(COLUMN_CONFIGURATION_STORAGE_KEY) ?? '{}',
        )[''],
      ).toEqual({ columnVisibility: {}, columnOrder: [] });
    });

    it('hides a column from the column-view popover and saves it for all buckets', async () => {
      const user = new TestUserEvent();
      mockFiles([catFile, notesFile]);
      renderFilesDataGrid();
      await findRows();

      await user.click(getToolbarButton('columns-3'));
      const popover = await screen.findByRole('dialog');
      const etagRow = within(popover).getByText('etag').parentElement;

      await user.click(within(etagRow as HTMLElement).getByRole('checkbox'));

      await waitFor(() => {
        expect(
          screen.queryByRole('columnheader', { name: 'etag' }),
        ).not.toBeInTheDocument();
      });
      // Storage pages have no table in the URL, so the view is saved under the
      // empty table path and shared by every bucket.
      expect(
        JSON.parse(
          localStorage.getItem(COLUMN_CONFIGURATION_STORAGE_KEY) ?? '{}',
        )[''].columnVisibility,
      ).toEqual({ etag: false });
    });

    it('switches the row density for all tables', async () => {
      const user = new TestUserEvent();
      mockFiles([catFile, notesFile]);
      renderFilesDataGrid();
      const [firstRow] = await findRows();
      expect(firstRow).toHaveStyle({ height: '3rem' });

      await user.click(getToolbarButton('columns-3'));
      await user.click(await screen.findByRole('radio', { name: 'Compact' }));

      await waitFor(() => {
        expect(screen.getAllByRole('row')[0]).toHaveStyle({ height: '2rem' });
      });
      expect(
        JSON.parse(
          localStorage.getItem('nhost_data_table_configuration_storage') ??
            '{}',
        ).rowDensity,
      ).toBe('compact');
    });

    it('shows a message with a reset when every column is hidden', async () => {
      const user = new TestUserEvent();
      mockFiles([catFile, notesFile]);
      renderFilesDataGrid();
      await findRows();

      await user.click(getToolbarButton('columns-3'));
      await user.click(
        await screen.findByRole('button', { name: 'Hide all columns' }),
      );
      await user.keyboard('{Escape}');

      expect(
        await screen.findByText('All columns are hidden'),
      ).toBeInTheDocument();

      await user.click(
        screen.getByRole('button', { name: 'Reset column settings' }),
      );

      expect(
        await screen.findByRole('columnheader', { name: 'name' }),
      ).toBeInTheDocument();
    });
  });
});

import { HttpResponse, http } from 'msw';
import { setupServer } from 'msw/node';
import { FormProvider, useForm } from 'react-hook-form';
import { toast } from 'react-hot-toast';
import { vi } from 'vitest';
import { Form } from '@/components/form/Form';
import { useSupportTicketAttachments } from '@/features/support/hooks/useSupportTicketAttachments';
import { SUPPORT_ATTACHMENT_BUCKET } from '@/features/support/utils/attachments';
import type { DashboardSupportAttachmentsQuery } from '@/generated/graphql';
import { useNhostClient } from '@/providers/nhost';
import { mockMultipartFormData } from '@/tests/mock-multipart-form-data';
import { mockMatchMediaValue, mockSession } from '@/tests/mocks';
import nhostGraphQLLink from '@/tests/msw/mocks/graphql/nhostGraphQLLink';
import { expectInputValue, selectEditorText } from '@/tests/supportEditor';
import {
  fireEvent,
  queryClient,
  render,
  screen,
  TestUserEvent,
  waitFor,
  within,
} from '@/tests/testUtils';
import SupportMarkdownEditor from './SupportMarkdownEditor';
import TicketAttachments from './TicketAttachments';

type Attachment = NonNullable<
  DashboardSupportAttachmentsQuery['supportTicket']
>['attachments'][number];
const ticketId = '7d442aba-6e61-4854-b354-0d5ec8d198d8';
const mineId = '5b0c7a1e-3f2d-4c8a-9e61-2a4b6c8d0e1f';
const originalToken = mockSession.accessToken;
const originalClaims = structuredClone(mockSession.decodedToken);
const createObjectURL = vi.fn().mockReturnValue('blob:attachment-download');
const revokeObjectURL = vi.fn();
let downloads: { href: string; name: string }[];
let files: Attachment[];
let reservationCount: number;
let failures: Set<string>;
let queries: { role: string | null; variables: Record<string, unknown> }[];
let discards: { role: string | null; id: unknown }[];
let reservations: {
  id: string;
  role: string | null;
  variables: Record<string, unknown>;
}[];
let uploads: {
  id: string;
  name: string;
  body: string;
  bucket: FormDataEntryValue | null;
  role: string | null;
  authorization: string | null;
}[];
let reads: {
  role: string | null;
  authorization: string | null;
  id: string | readonly string[] | undefined;
}[];

function attachment(
  id: string,
  name = 'diagnostic.html',
  uploader = { id: 'another-user', role: 'user' },
): Attachment {
  return {
    id,
    uploaderName: 'Customer Alice',
    uploadedByUserID: uploader.id,
    uploadedByRole: uploader.role,
    createdAt: '2026-01-01T12:00:00Z',
    file: { id, name, size: 30, mimeType: 'text/html' },
  };
}
function setRole(role: 'user' | 'support') {
  const claims = {
    'x-hasura-user-id': mockSession.user!.id,
    'x-hasura-default-role': 'user',
    'x-hasura-allowed-roles': role === 'user' ? ['user'] : ['user', 'support'],
  };
  mockSession.decodedToken = {
    ...originalClaims,
    'https://hasura.io/jwt/claims': claims,
  };
  mockSession.accessToken = `eyJhbGciOiJIUzI1NiJ9.${btoa(JSON.stringify({ sub: mockSession.user!.id, exp: Math.floor(Date.now() / 1000) + 3600, 'https://hasura.io/jwt/claims': claims }))}.test-signature`;
}
const server = setupServer(
  nhostGraphQLLink.query('dashboardSupportInlineAttachment', ({ variables }) =>
    HttpResponse.json({
      data: {
        supportAttachmentUploads: files
          .filter((item) => item.id === variables.id)
          .map((item) => ({ file: item.file })),
      },
    }),
  ),
  http.post('https://local.auth.local.nhost.run/v1/token', () =>
    HttpResponse.json({ ...mockSession }),
  ),
  nhostGraphQLLink.query(
    'dashboardSupportAttachments',
    ({ request, variables }) => {
      queries.push({ role: request.headers.get('x-hasura-role'), variables });
      return HttpResponse.json({
        data: { supportTicket: { attachments: files } },
      });
    },
  ),
  nhostGraphQLLink.mutation(
    'dashboardReserveSupportAttachment',
    ({ request, variables }) => {
      reservationCount += 1;
      const id = `00000000-0000-4000-8000-${String(reservationCount).padStart(12, '0')}`;
      reservations.push({
        id,
        role: request.headers.get('x-hasura-role'),
        variables,
      });
      return HttpResponse.json({
        data: { insertSupportAttachmentUpload: { id } },
      });
    },
  ),
  http.post(
    'https://local.storage.local.nhost.run/v1/files',
    async ({ request }) => {
      const data = await request.formData();
      const metadata = data.get('metadata[]');
      const file = data.get('file[]');
      if (!metadata || !file || typeof file === 'string') {
        return HttpResponse.json(
          { error: { message: 'Missing upload data' } },
          { status: 400 },
        );
      }
      const { id } = JSON.parse(
        typeof metadata === 'string' ? metadata : await metadata.text(),
      ) as { id: string };
      uploads.push({
        id,
        name: file.name,
        body: await file.text(),
        bucket: data.get('bucket-id'),
        role: request.headers.get('x-hasura-role'),
        authorization: request.headers.get('authorization'),
      });
      if (failures.delete(file.name)) {
        return HttpResponse.json(
          { error: { message: 'Upload rejected' } },
          { status: 403 },
        );
      }
      files.push(
        attachment(id, file.name, {
          id: mockSession.user!.id,
          role: request.headers.get('x-hasura-role') ?? 'user',
        }),
      );
      return HttpResponse.json(
        {
          processedFiles: [
            { id, bucketId: SUPPORT_ATTACHMENT_BUCKET, isUploaded: true },
          ],
        },
        { status: 201 },
      );
    },
  ),
  nhostGraphQLLink.mutation(
    'dashboardDiscardSupportTicketAttachment',
    ({ request, variables }) => {
      discards.push({
        role: request.headers.get('x-hasura-role'),
        id: variables.id,
      });
      files = files.filter((item) => item.id !== variables.id);
      return HttpResponse.json({
        data: { updateSupportAttachmentUploads: { affected_rows: 1 } },
      });
    },
  ),
  http.get(
    'https://local.storage.local.nhost.run/v1/files/:id',
    ({ request, params }) => {
      reads.push({
        id: params.id,
        role: request.headers.get('x-hasura-role'),
        authorization: request.headers.get('authorization'),
      });
      return new HttpResponse('<script>untrusted attachment</script>', {
        headers: { 'content-type': 'text/html' },
      });
    },
  ),
);

mockMultipartFormData();
beforeAll(() => server.listen({ onUnhandledRequest: 'error' }));
beforeEach(() => {
  vi.stubGlobal('IntersectionObserver', undefined);
  window.matchMedia = vi.fn().mockImplementation(mockMatchMediaValue);
  vi.stubGlobal(
    'URL',
    class extends URL {
      static createObjectURL = createObjectURL;
      static revokeObjectURL = revokeObjectURL;
    },
  );
  vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(
    function captureDownload(this: HTMLAnchorElement) {
      downloads.push({ href: this.href, name: this.download });
    },
  );
  toast.remove();
  queryClient.clear();
  setRole('user');
  files = [attachment('existing-file')];
  downloads = [];
  reservations = [];
  uploads = [];
  reads = [];
  queries = [];
  discards = [];
  failures = new Set();
  reservationCount = 0;
});
afterEach(() => {
  server.resetHandlers();
  toast.remove();
  queryClient.clear();
  mockSession.accessToken = originalToken;
  mockSession.decodedToken = structuredClone(originalClaims);
  vi.restoreAllMocks();
  vi.clearAllMocks();
  vi.unstubAllGlobals();
});
afterAll(() => server.close());

async function sendReply() {
  await new TestUserEvent().click(
    await screen.findByRole('button', { name: 'Send reply' }),
  );
}

async function chooseFiles(user: TestUserEvent, selected: File[]) {
  await waitFor(() =>
    expect(screen.getByLabelText('Choose attachments')).toBeEnabled(),
  );
  await user.upload(screen.getByLabelText('Choose attachments'), selected);
}
function Attachments({ closed = false }: { closed?: boolean }) {
  const controller = useSupportTicketAttachments(ticketId, closed, false);
  const form = useForm({ defaultValues: { body: '' } });
  if (closed) {
    return <TicketAttachments controller={controller} closed />;
  }
  return (
    <FormProvider {...form}>
      <Form
        onSubmit={async () => {
          try {
            const body = await controller.prepareReply.mutateAsync(
              form.getValues('body'),
            );
            form.setValue('body', body);
            controller.clearReplyFiles();
          } catch {
            form.setError('body', { message: 'Upload could not be confirmed' });
          }
        }}
      >
        <SupportMarkdownEditor
          control={form.control}
          name="body"
          label="Your reply"
          filesDisabled={controller.unavailable}
          attachmentScope={{ ticketId, localFiles: controller.localFiles }}
          onStageFiles={controller.stageFiles}
          replySubmit={<button type="submit">Send reply</button>}
          attachmentPickerInFooter
          attachments={(insert) => (
            <TicketAttachments
              controller={controller}
              closed={false}
              onInsert={insert}
            />
          )}
        />
      </Form>
    </FormProvider>
  );
}
function renderAttachments(closed = false) {
  return render(<Attachments closed={closed} />);
}

describe('ticket attachments', () => {
  it('offers Delete only on open tickets and only for files you uploaded', async () => {
    files = [
      attachment(mineId, 'mine.txt', {
        id: mockSession.user!.id,
        role: 'user',
      }),
      attachment('theirs', 'theirs.txt'),
      attachment('as-staff', 'as-staff.txt', {
        id: mockSession.user!.id,
        role: 'support',
      }),
    ];
    const { unmount } = renderAttachments();
    await screen.findByRole('button', { name: 'Delete mine.txt' });
    expect(
      screen.queryByRole('button', { name: 'Delete theirs.txt' }),
    ).toBeNull();
    expect(
      screen.queryByRole('button', { name: 'Delete as-staff.txt' }),
    ).toBeNull();
    unmount();
    renderAttachments(true);
    await screen.findByRole('button', { name: 'Download mine.txt' });
    expect(
      screen.queryByRole('button', { name: 'Delete mine.txt' }),
    ).toBeNull();
  });

  it('asks before deleting a sent file', async () => {
    files = [
      attachment(mineId, 'mine.txt', {
        id: mockSession.user!.id,
        role: 'user',
      }),
    ];
    const user = new TestUserEvent();
    renderAttachments();
    await user.click(
      await screen.findByRole('button', { name: 'Delete mine.txt' }),
    );
    const dialog = await screen.findByRole('alertdialog');
    expect(dialog).toHaveTextContent('mine.txt will be removed');
    await user.click(screen.getByRole('button', { name: 'Cancel' }));
    expect(discards).toEqual([]);
    await user.click(screen.getByRole('button', { name: 'Delete mine.txt' }));
    await user.click(
      within(await screen.findByRole('alertdialog')).getByRole('button', {
        name: 'Delete',
      }),
    );
    await waitFor(() =>
      expect(
        screen.queryByRole('button', { name: 'Download mine.txt' }),
      ).toBeNull(),
    );
    expect(discards).toEqual([{ role: 'user', id: mineId }]);
  });

  it('leaves no ticket attachment after navigating away without sending', async () => {
    const { unmount } = renderAttachments();
    await chooseFiles(new TestUserEvent(), [
      new File(['photo'], 'draft.png', { type: 'image/png' }),
    ]);
    await screen.findByRole('button', { name: 'Delete draft.png' });
    unmount();
    renderAttachments();
    await screen.findByRole('button', { name: 'Download diagnostic.html' });
    expect(screen.queryByText('draft.png')).toBeNull();
    expect(reservations).toEqual([]);
    expect(uploads).toEqual([]);
  });

  it('removes a local file with its X without contacting storage', async () => {
    const user = new TestUserEvent();
    renderAttachments();
    await chooseFiles(user, [new File(['notes'], 'notes.txt')]);
    await user.click(
      await screen.findByRole('button', { name: 'Delete notes.txt' }),
    );
    expect(discards).toEqual([]);
    expect(reservations).toEqual([]);
    expect(screen.queryByRole('alertdialog')).toBeNull();
    expectInputValue(screen.getByRole('textbox', { name: 'Your reply' }), '\n');
    await waitFor(() =>
      expect(
        screen.queryByRole('button', { name: 'Download notes.txt' }),
      ).toBeNull(),
    );
  });

  it('keeps a sent file when its X takes it out of the reply', async () => {
    files = [
      attachment(mineId, 'mine.txt', {
        id: mockSession.user!.id,
        role: 'user',
      }),
    ];
    const user = new TestUserEvent();
    renderAttachments();
    await user.click(
      await screen.findByRole('button', { name: 'Insert mine.txt into reply' }),
    );
    await user.click(
      await screen.findByRole('button', { name: 'Remove mine.txt' }),
    );
    expect(discards).toEqual([]);
    expect(
      screen.getByRole('button', { name: 'Download mine.txt' }),
    ).toBeInTheDocument();
  });

  it('shows resized image thumbnails on closed tickets with the viewer role', async () => {
    setRole('support');
    const id = '41261576-2d59-4c12-bc6e-e573bdba3af1';
    files = [
      {
        ...attachment(id, 'screenshot.png'),
        file: { id, name: 'screenshot.png', size: 30, mimeType: 'image/png' },
      },
    ];
    const previews: { role: string | null; params: Record<string, string> }[] =
      [];
    server.use(
      http.get(
        'https://local.storage.local.nhost.run/v1/files/:id',
        ({ request }) => {
          previews.push({
            role: request.headers.get('x-hasura-role'),
            params: Object.fromEntries(new URL(request.url).searchParams),
          });
          return new HttpResponse(
            new Uint8Array([82, 73, 70, 70, 0, 0, 0, 0, 87, 69, 66, 80]),
            { headers: { 'content-type': 'image/webp' } },
          );
        },
      ),
    );
    renderAttachments(true);
    await screen.findByRole('img', { name: 'Preview of screenshot.png' });
    expect(previews).toEqual([
      {
        role: 'support',
        params: { w: '128', h: '128', q: '75', f: 'webp' },
      },
    ]);
    expect(
      screen.getByRole('button', { name: 'Download screenshot.png' }),
    ).toBeEnabled();
    expect(
      screen.queryByRole('button', {
        name: 'Insert screenshot.png into reply',
      }),
    ).not.toBeInTheDocument();
  });

  it.each(['text/plain', 'image/png'])(
    'uploads a dropped %s file only when sending',
    async (mimeType) => {
      renderAttachments();
      await waitFor(() =>
        expect(screen.getByLabelText('Choose attachments')).toBeEnabled(),
      );
      fireEvent.drop(screen.getByRole('textbox', { name: 'Your reply' }), {
        dataTransfer: {
          types: ['Files'],
          files: [
            new File(['dropped logs'], 'dropped.txt', { type: mimeType }),
          ],
        },
      });
      await screen.findByRole('button', { name: 'Delete dropped.txt' });
      expect(reservations).toEqual([]);
      await sendReply();
      await screen.findByRole('button', { name: 'Download dropped.txt' });
      expect(uploads).toHaveLength(1);
      expect(uploads[0]).toMatchObject({ name: 'dropped.txt', role: 'user' });
      expect(
        screen.queryByRole('button', { name: 'Upload files' }),
      ).not.toBeInTheDocument();
      await waitFor(() =>
        expectInputValue(
          screen.getByRole('textbox', { name: 'Your reply' }),
          `${mimeType.startsWith('image/') ? '!' : ''}[dropped.txt](attachment:${reservations[0].id})\n`,
        ),
      );
    },
  );

  it('keeps the reply editable if an upload fails on send', async () => {
    failures.add('failed.txt');
    renderAttachments();
    await chooseFiles(new TestUserEvent(), [
      new File(['failed'], 'failed.txt'),
    ]);
    await sendReply();
    await screen.findByText(/Upload could not be confirmed/);
    expect(
      screen.getByRole('button', { name: 'Delete failed.txt' }),
    ).toBeEnabled();
  });

  it.each(['text/plain', 'image/png'])(
    'inserts a %s attachment into the reply at the selection',
    async (mimeType) => {
      const id = '41261576-2d59-4c12-bc6e-e573bdba3af1';
      const name = mimeType === 'image/png' ? 'screenshot.png' : 'logs.txt';
      files = [
        { ...attachment(id, name), file: { id, name, size: 30, mimeType } },
      ];
      const user = new TestUserEvent();
      renderAttachments();
      const insert = await screen.findByRole('button', {
        name: `Insert ${name} into reply`,
      });
      const editor = screen.getByRole('textbox', {
        name: 'Your reply',
      });
      await user.type(editor, 'before selected after');
      selectEditorText(editor, 7, 15);
      await user.click(insert);
      expectInputValue(
        editor,
        `before \n${mimeType === 'image/png' ? '!' : ''}[${name}](attachment:${id})\n\n after`,
      );
    },
  );

  it.each(['user', 'support'] as const)(
    'reserves and uploads files with the native %s role',
    async (role) => {
      setRole(role);
      const user = new TestUserEvent();
      renderAttachments();
      await chooseFiles(user, [
        new File(['diagnostic contents'], 'diagnostic.txt', {
          type: 'text/plain',
        }),
      ]);
      await sendReply();
      await screen.findByRole('button', { name: 'Download diagnostic.txt' });
      expect(reservations).toEqual([
        { id: expect.any(String), role, variables: { ticketId } },
      ]);
      expect(uploads).toEqual([
        {
          id: reservations[0].id,
          name: 'diagnostic.txt',
          body: 'diagnostic contents',
          bucket: SUPPORT_ATTACHMENT_BUCKET,
          role,
          authorization: `Bearer ${mockSession.accessToken}`,
        },
      ]);
      expect(queries[0]).toEqual({ role, variables: { ticketId, offset: 0 } });
    },
  );

  it('rejects empty and oversized files before reserving upload IDs', async () => {
    const user = new TestUserEvent();
    renderAttachments();
    await chooseFiles(user, [
      new File([], 'empty.txt'),
      new File([new Uint8Array(5_000_001)], 'large.txt'),
    ]);
    expect(
      screen.getByText('Empty files cannot be attached.', { selector: 'li p' }),
    ).toBeInTheDocument();
    expect(
      screen.getByText('Files must be 5 MB or smaller.', { selector: 'li p' }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: 'Retry failed uploads' }),
    ).not.toBeInTheDocument();
    expect(reservations).toEqual([]);
    expect(uploads).toEqual([]);
    await user.click(screen.getByRole('button', { name: 'Remove empty.txt' }));
    expect(screen.queryByText('empty.txt')).not.toBeInTheDocument();
  });

  it('reports an oversized dropped file as rejected instead of uploaded', async () => {
    renderAttachments();
    await waitFor(() =>
      expect(screen.getByLabelText('Choose attachments')).toBeEnabled(),
    );
    fireEvent.drop(screen.getByRole('textbox', { name: 'Your reply' }), {
      dataTransfer: {
        types: ['Files'],
        files: [new File([new Uint8Array(5_000_001)], 'large.txt')],
      },
    });
    await waitFor(() =>
      expect(
        screen.getAllByRole('status').map((item) => item.textContent),
      ).toContain('Files must be 5 MB or smaller.'),
    );
    await screen.findByText('large.txt');
    expect(screen.queryByText('Files uploaded')).not.toBeInTheDocument();
    expect(reservations).toEqual([]);
    expect(uploads).toEqual([]);
  });

  it('uploads only the valid files of a batch with an oversized file', async () => {
    renderAttachments();
    await waitFor(() =>
      expect(screen.getByLabelText('Choose attachments')).toBeEnabled(),
    );
    fireEvent.drop(screen.getByRole('textbox', { name: 'Your reply' }), {
      dataTransfer: {
        types: ['Files'],
        files: [
          new File(['kept'], 'kept.txt'),
          new File([new Uint8Array(5_000_001)], 'large.txt'),
        ],
      },
    });
    await waitFor(() =>
      expect(
        screen.getAllByRole('status').map((item) => item.textContent),
      ).toContain('Files must be 5 MB or smaller.'),
    );
    await sendReply();
    await screen.findByRole('button', { name: 'Download kept.txt' });
    expect(uploads.map(({ name }) => name)).toEqual(['kept.txt']);
    expect(reservations).toHaveLength(1);
  });

  it('keeps successful files and reserves a fresh ID when retrying a failed file', async () => {
    failures.add('second.txt');
    const user = new TestUserEvent();
    renderAttachments();
    await chooseFiles(user, [
      new File(['first'], 'first.txt'),
      new File(['second'], 'second.txt'),
    ]);
    await sendReply();
    await screen.findByText(/Upload could not be confirmed/);
    await screen.findByRole('button', { name: 'Download first.txt' });
    await sendReply();
    await screen.findByRole('button', { name: 'Download second.txt' });
    expect(uploads.map(({ name }) => name)).toEqual([
      'first.txt',
      'second.txt',
      'second.txt',
    ]);
    expect(new Set(uploads.map(({ id }) => id)).size).toBe(3);
    expect(reservations).toHaveLength(3);
  });

  it('does not send bytes if the reservation is rejected', async () => {
    server.use(
      nhostGraphQLLink.mutation('dashboardReserveSupportAttachment', () =>
        HttpResponse.json({ errors: [{ message: 'Ticket is closed' }] }),
      ),
    );
    const user = new TestUserEvent();
    renderAttachments();
    await chooseFiles(user, [new File(['logs'], 'logs.txt')]);
    await sendReply();
    await screen.findByText(/Upload could not be confirmed/);
    expect(uploads).toEqual([]);
  });

  it.each(['user', 'support'] as const)(
    'downloads closed-ticket files safely with the native %s role',
    async (role) => {
      setRole(role);
      renderAttachments(true);
      await new TestUserEvent().click(
        await screen.findByRole('button', { name: 'Download diagnostic.html' }),
      );
      await waitFor(() =>
        expect(downloads).toEqual([
          { href: 'blob:attachment-download', name: 'diagnostic.html' },
        ]),
      );
      expect(reads).toEqual([
        {
          id: 'existing-file',
          role,
          authorization: `Bearer ${mockSession.accessToken}`,
        },
      ]);
      expect(createObjectURL.mock.calls[0][0].type).toBe(
        'application/octet-stream',
      );
      expect(
        document.querySelector('iframe, embed, article script'),
      ).toBeNull();
      expect(
        screen.queryByLabelText('Choose attachments'),
      ).not.toBeInTheDocument();
      await waitFor(
        () =>
          expect(revokeObjectURL).toHaveBeenCalledWith(
            'blob:attachment-download',
          ),
        { timeout: 2500 },
      );
    },
  );

  it('does not create a blob URL when Storage denies a download', async () => {
    server.use(
      http.get('https://local.storage.local.nhost.run/v1/files/:id', () =>
        HttpResponse.json(
          { error: { message: 'Access denied' } },
          { status: 403 },
        ),
      ),
    );
    renderAttachments();
    await new TestUserEvent().click(
      await screen.findByRole('button', { name: 'Download diagnostic.html' }),
    );
    await screen.findByText('Access denied');
    expect(createObjectURL).not.toHaveBeenCalled();
    expect(downloads).toEqual([]);
  });

  it('loads every page of the server-limited attachment view without losing the boundary', async () => {
    server.use(
      nhostGraphQLLink.query('dashboardSupportAttachments', ({ variables }) => {
        const offset = Number(variables.offset);
        queries.push({ role: 'user', variables });
        return HttpResponse.json({
          data: {
            supportTicket: {
              attachments: Array.from(
                { length: offset === 0 ? 100 : 1 },
                (_, index) =>
                  attachment(
                    `file-${offset + index}`,
                    `log-${offset + index}.txt`,
                  ),
              ),
            },
          },
        });
      }),
    );
    renderAttachments();
    await screen.findByText('log-100.txt');
    expect(screen.getAllByText('log-99.txt')).toHaveLength(1);
    expect(queries.map(({ variables }) => variables.offset)).toEqual([0, 100]);
  });

  it('hides stale attachment metadata and disables uploads after access fails', async () => {
    renderAttachments();
    await screen.findByRole('button', { name: 'Download diagnostic.html' });
    server.use(
      nhostGraphQLLink.query('dashboardSupportAttachments', () =>
        HttpResponse.json({ data: { supportTicket: null } }),
      ),
    );
    await queryClient.invalidateQueries({ queryKey: ['support'] });
    await screen.findByText(/Unable to load attachments/);
    expect(screen.queryByText('diagnostic.html')).not.toBeInTheDocument();
    expect(screen.getByLabelText('Choose attachments')).toBeDisabled();
  });

  it('discards a download if the signed-in account changes while bytes are in flight', async () => {
    let release: () => void = () => {};
    let started = false;
    const response = new Promise<void>((resolve) => {
      release = resolve;
    });
    server.use(
      http.get(
        'https://local.storage.local.nhost.run/v1/files/:id',
        async () => {
          started = true;
          await response;
          return new HttpResponse('private content');
        },
      ),
    );
    function SwitchAccount() {
      const nhost = useNhostClient();
      return (
        <button
          type="button"
          onClick={() => {
            nhost.sessionStorage.set({
              ...mockSession,
              user: { ...mockSession.user!, id: 'different-user' },
            });
          }}
        >
          Switch account
        </button>
      );
    }
    render(
      <>
        <SwitchAccount />
        <Attachments />
      </>,
    );
    const user = new TestUserEvent();
    await user.click(
      await screen.findByRole('button', { name: 'Download diagnostic.html' }),
    );
    await waitFor(() => expect(started).toBe(true));
    await user.click(screen.getByRole('button', { name: 'Switch account' }));
    release();
    await screen.findByText('Your session changed. Please sign in again.');
    expect(createObjectURL).not.toHaveBeenCalled();
    expect(downloads).toEqual([]);
  });
});

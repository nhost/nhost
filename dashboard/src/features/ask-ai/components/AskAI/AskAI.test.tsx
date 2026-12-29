import { onlineManager } from '@tanstack/react-query';
import { HttpResponse, http } from 'msw';
import { setupServer } from 'msw/node';
import { vi } from 'vitest';
import { DashboardSidebar } from '@/components/layout/DashboardSidebar';
import { CodeEditor } from '@/components/ui/v3/code-editor';
import {
  buildChatMessage,
  currentPage,
} from '@/features/ask-ai/utils/buildChatMessage';
import {
  mockApplication,
  mockOrganization,
  mockRouter,
  mockSession,
} from '@/tests/mocks';
import nhostGraphQLLink from '@/tests/msw/mocks/graphql/nhostGraphQLLink';
import {
  AI_URL,
  chatHandlers,
  SESSION_URL,
  savedChatHandlers,
  stream,
} from '@/tests/msw/mocks/rest/askAI';
import tokenQuery from '@/tests/msw/mocks/rest/tokenQuery';
import {
  act,
  fireEvent,
  mockPointerCapture,
  render,
  screen,
  TestUserEvent,
  waitFor,
  within,
} from '@/tests/testUtils';
import AskAI from './AskAI';

const server = setupServer(tokenQuery);
const created = vi.fn();
const messages: string[] = [];
// Keep streaming requests alive until Stop. Undici holds a weak reference to
// the request's abort controller, so the signal listener alone isn't enough.
const requests: Request[] = [];
const scope = { orgSlug: 'xyz', appSubdomain: 'test-project' };

beforeAll(() => server.listen({ onUnhandledRequest: 'error' }));
afterAll(() => server.close());
beforeEach(() => {
  vi.stubEnv('NEXT_PUBLIC_NHOST_PLATFORM', 'true');
  vi.stubEnv('NEXT_PUBLIC_NHOST_AI_URL', `${AI_URL}/`);
  created.mockClear();
  vi.mocked(mockRouter.push).mockReset();
  messages.length = 0;
  requests.length = 0;
  server.use(
    ...chatHandlers(created, async (request) => {
      requests.push(request);
      messages.push((await request.json()).message);
      return stream(
        ['content_delta', '**Answer'],
        [
          'content_delta',
          ` ${messages.length}** ![tracking](https://example.com/image)`,
        ],
        ['done', ''],
      );
    }),
  );
});

afterEach(() => {
  server.resetHandlers();
  vi.unstubAllEnvs();
  vi.unstubAllGlobals();
  window.localStorage.removeItem('ask-ai-overlay');
  window.localStorage.removeItem('ask-ai-width');
  window.localStorage.removeItem('dashboard-sidebar-collapsed');
  window.history.replaceState(null, '', '/');
  document.title = '';
});

async function openChat(user: TestUserEvent) {
  await user.click(await screen.findByRole('button', { name: 'Ask AI' }));
  await act(() => vi.dynamicImportSettled());
  return screen.findByRole('textbox', { name: 'Message' });
}

function expectUserAuth(headers: Headers) {
  expect(headers.get('Authorization')).toBe(
    `Bearer ${mockSession.accessToken}`,
  );
  expect(headers.get('x-hasura-role')).toBe('user');
  expect(headers.has('x-hasura-admin-secret')).toBe(false);
}

it('docks beside the dashboard and preserves a draft across maximize, restore and minimize', async () => {
  const user = new TestUserEvent();
  vi.stubGlobal('innerWidth', 1440);
  const onClick = vi.fn();
  render(
    <>
      <button type="button" onClick={onClick}>
        Dashboard action
      </button>
      <AskAI />
    </>,
  );
  const input = await openChat(user);
  expect(screen.getByRole('dialog', { name: 'Ask AI' })).toHaveAttribute(
    'aria-modal',
    'false',
  );
  expect(screen.getByRole('button', { name: 'Ask AI' })).toHaveAttribute(
    'aria-expanded',
    'true',
  );
  await user.type(input, 'Unsent question');
  const outside = screen.getByRole('button', { name: 'Dashboard action' });
  await user.click(outside);
  expect(onClick).toHaveBeenCalledOnce();
  expect(
    screen.queryByRole('button', { name: 'Show chat' }),
  ).not.toBeInTheDocument();
  await user.keyboard('{Escape}');
  expect(screen.getByRole('dialog')).toBeVisible();

  await user.click(screen.getByRole('button', { name: 'Maximize chat' }));
  expect(screen.getByRole('dialog')).toHaveAttribute('aria-modal', 'true');
  expect(screen.getByRole('textbox')).toHaveValue('Unsent question');
  expect(
    screen.queryByRole('button', { name: 'Dashboard action' }),
  ).not.toBeInTheDocument();
  await user.keyboard('{Tab}');
  expect(screen.getByRole('button', { name: 'Close chat' })).toHaveFocus();
  await user.keyboard('{Tab}');
  expect(screen.getByRole('textbox')).toHaveFocus();
  outside.focus();
  expect(screen.getByRole('dialog').contains(document.activeElement)).toBe(
    true,
  );
  await user.click(screen.getByRole('button', { name: 'Restore chat' }));
  expect(
    screen.getByRole('button', { name: 'Dashboard action' }),
  ).toBeVisible();
  expect(screen.getByRole('dialog')).toHaveAttribute('aria-modal', 'false');
  await user.click(screen.getByRole('textbox'));
  await user.keyboard('{Escape}');
  await waitFor(() =>
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument(),
  );
  await waitFor(() =>
    expect(screen.getByRole('button', { name: 'Ask AI' })).toHaveFocus(),
  );
  const reopened = await openChat(user);
  expect(reopened).toHaveValue('Unsent question');
  await user.click(screen.getByRole('button', { name: 'Maximize chat' }));
  await user.click(reopened);
  act(() => reopened.blur());
  await user.keyboard('{Escape}');
  await waitFor(() =>
    expect(screen.getByRole('button', { name: 'Ask AI' })).toHaveFocus(),
  );
  expect(
    screen.getByRole('button', { name: 'Dashboard action' }),
  ).toBeVisible();
  expect(created).not.toHaveBeenCalled();
});

it.each([
  ['docked', 1440],
  ['overlay', 1100],
] as const)(
  'lets Tab and Shift+Tab leave the %s chat without closing it',
  async (_, width) => {
    const user = new TestUserEvent();
    vi.stubGlobal('innerWidth', width);
    render(
      <>
        <AskAI hasNavigation>
          <button type="button">Workspace action</button>
        </AskAI>
        <button type="button">After chat</button>
      </>,
    );
    const input = await openChat(user);
    expect(input).toHaveFocus();
    await user.keyboard('{Tab}');
    expect(screen.getByRole('button', { name: 'After chat' })).toHaveFocus();

    screen.getByRole('separator', { name: 'Resize chat' }).focus();
    await user.keyboard('{Shift>}{Tab}{/Shift}');
    expect(
      screen.getByRole('button', { name: 'Workspace action' }),
    ).toHaveFocus();
    expect(screen.getByRole('dialog', { name: 'Ask AI' })).toBeVisible();
  },
);

it('keeps a draft while switching layouts and restores the preferred width and placement', async () => {
  const user = new TestUserEvent();
  vi.stubGlobal('innerWidth', 1280);
  const view = render(<AskAI hasNavigation />);
  const input = await openChat(user);
  await user.type(input, 'Draft');
  const handle = screen.getByRole('separator', { name: 'Resize chat' });
  expect(handle).toHaveAttribute('aria-valuenow', '384');
  handle.focus();
  await user.keyboard('{ArrowLeft}');
  expect(handle).toHaveAttribute('aria-valuenow', '400');
  await user.click(screen.getByRole('button', { name: 'Overlay chat' }));
  expect(screen.getByRole('button', { name: 'Dock chat' })).toBeVisible();

  for (const width of [390, 1100, 1280]) {
    vi.stubGlobal('innerWidth', width);
    fireEvent(window, new Event('resize'));
    expect(screen.getByRole('dialog')).toHaveAttribute(
      'aria-modal',
      String(width === 390),
    );
    expect(screen.getByRole('textbox')).toHaveValue('Draft');
  }
  await user.click(screen.getByRole('button', { name: 'Ask AI' }));
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Ask AI' })).toBeVisible();
  expect(await openChat(user)).toHaveValue('Draft');
  view.unmount();

  render(<AskAI hasNavigation />);
  await openChat(user);
  expect(
    screen.getByRole('separator', { name: 'Resize chat' }),
  ).toHaveAttribute('aria-valuenow', '400');
  await user.click(screen.getByRole('button', { name: 'Dock chat' }));
  fireEvent.doubleClick(screen.getByRole('separator', { name: 'Resize chat' }));
  expect(
    screen.getByRole('separator', { name: 'Resize chat' }),
  ).toHaveAttribute('aria-valuenow', '384');
});

it('temporarily makes room for navigation without overriding saved preferences', async () => {
  vi.stubGlobal('innerWidth', 1280);
  const user = new TestUserEvent();
  render(
    <AskAI hasNavigation>
      <DashboardSidebar>Navigation</DashboardSidebar>
    </AskAI>,
  );
  const nav = screen.getByRole('complementary');
  expect(nav).toHaveClass('w-[200px]');
  await openChat(user);
  expect(nav).toHaveClass('w-[72px]');
  await user.click(screen.getByRole('button', { name: 'Expand sidebar' }));
  expect(nav).toHaveClass('w-[200px]');
  expect(screen.getByRole('button', { name: 'Dock chat' })).toBeVisible();
  await user.click(screen.getByRole('button', { name: 'Close chat' }));
  await openChat(user);
  expect(nav).toHaveClass('w-[72px]');
  await user.click(screen.getByRole('button', { name: 'Close chat' }));
  expect(nav).toHaveClass('w-[200px]');
  expect(window.localStorage.getItem('dashboard-sidebar-collapsed')).toBeNull();
  expect(window.localStorage.getItem('ask-ai-overlay')).toBeNull();
});

it.each([null, 'true'])(
  'docks chat again when temporarily expanded navigation is collapsed (saved: %s)',
  async (saved) => {
    vi.stubGlobal('innerWidth', 1280);
    if (saved) {
      window.localStorage.setItem('dashboard-sidebar-collapsed', saved);
    }
    const user = new TestUserEvent();
    render(
      <AskAI hasNavigation>
        <DashboardSidebar>Navigation</DashboardSidebar>
      </AskAI>,
    );
    const nav = screen.getByRole('complementary');
    await openChat(user);

    await user.click(screen.getByRole('button', { name: 'Expand sidebar' }));
    expect(nav).toHaveClass('w-[200px]');
    await user.click(screen.getByRole('button', { name: 'Collapse sidebar' }));
    expect(nav).toHaveClass('w-[72px]');
    expect(screen.getByRole('button', { name: 'Overlay chat' })).toBeVisible();

    screen.getByRole('button', { name: 'Expand sidebar' }).focus();
    await user.keyboard('{Enter}');
    expect(screen.getByRole('button', { name: 'Dock chat' })).toBeVisible();
    await user.keyboard('{Enter}');
    expect(nav).toHaveClass('w-[72px]');
    expect(screen.getByRole('button', { name: 'Overlay chat' })).toBeVisible();
    expect(window.localStorage.getItem('dashboard-sidebar-collapsed')).toBe(
      saved,
    );
  },
);

it('docks chat beside expanded navigation once the window fits both', async () => {
  vi.stubGlobal('innerWidth', 1280);
  const user = new TestUserEvent();
  render(
    <AskAI hasNavigation>
      <DashboardSidebar>Navigation</DashboardSidebar>
    </AskAI>,
  );
  await openChat(user);
  await user.click(screen.getByRole('button', { name: 'Expand sidebar' }));
  expect(screen.getByRole('button', { name: 'Dock chat' })).toBeVisible();

  vi.stubGlobal('innerWidth', 1920);
  fireEvent(window, new Event('resize'));
  expect(screen.getByRole('button', { name: 'Overlay chat' })).toBeVisible();
  expect(screen.getByRole('complementary')).toHaveClass('w-[200px]');
});

it('docks a wide saved chat in the space available and keeps the saved width', async () => {
  mockPointerCapture();
  vi.stubGlobal('innerWidth', 1280);
  window.localStorage.setItem('ask-ai-width', '540');
  const user = new TestUserEvent();
  render(<AskAI hasNavigation />);
  await openChat(user);
  expect(screen.getByRole('button', { name: 'Overlay chat' })).toBeVisible();
  const handle = screen.getByRole('separator', { name: 'Resize chat' });
  expect(handle).toHaveAttribute('aria-valuenow', '488');

  fireEvent.pointerDown(handle, { button: 0, clientX: 792 });
  fireEvent.pointerUp(handle, { clientX: 792 });
  vi.stubGlobal('innerWidth', 1440);
  fireEvent(window, new Event('resize'));
  expect(handle).toHaveAttribute('aria-valuenow', '540');
  expect(window.localStorage.getItem('ask-ai-width')).toBe('540');
});

it('moves floating chat aside while the mouse is elsewhere', async () => {
  vi.stubGlobal('innerWidth', 1100);
  const user = new TestUserEvent();
  render(
    <AskAI hasNavigation>
      <button type="button">Inspect</button>
    </AskAI>,
  );
  const input = await openChat(user);
  const showChat = () => screen.queryByRole('button', { name: 'Show chat' });
  await user.type(input, 'Draft');
  await user.pointer({ target: screen.getByText('Inspect') });
  await waitFor(() => expect(showChat()).toBeVisible());

  await user.pointer({ target: screen.getByRole('dialog') });
  await waitFor(() => expect(showChat()).not.toBeInTheDocument());

  await user.pointer({ target: screen.getByText('Inspect') });
  await waitFor(() => expect(showChat()).toBeVisible());
  await user.keyboard('!');
  expect(showChat()).not.toBeInTheDocument();
  expect(input).toHaveValue('Draft!');
});

it('lets Escape close editor popups while chat stays open', async () => {
  vi.stubGlobal('innerWidth', 1440);
  const user = new TestUserEvent();
  render(
    <AskAI>
      <CodeEditor aria-label="SQL editor" value="SELECT 1" />
    </AskAI>,
  );
  await openChat(user);
  const editor = screen.getByRole('textbox', { name: 'SQL editor' });
  act(() => editor.focus());
  fireEvent.keyDown(editor, { key: 'f', code: 'KeyF', ctrlKey: true });
  expect(await screen.findByRole('textbox', { name: 'Find' })).toBeVisible();
  act(() => editor.focus());
  await user.keyboard('{Escape}');
  expect(
    screen.queryByRole('textbox', { name: 'Find' }),
  ).not.toBeInTheDocument();
  expect(screen.getByRole('dialog', { name: 'Ask AI' })).toBeVisible();
});

it('moves the overlay aside on a page click without swallowing the dashboard action', async () => {
  vi.stubGlobal('innerWidth', 1100);
  const user = new TestUserEvent();
  const action = vi.fn();
  render(
    <AskAI hasNavigation>
      <button type="button" onClick={action}>
        Inspect
      </button>
    </AskAI>,
  );
  await openChat(user);
  expect(
    screen.queryByRole('button', { name: 'Dock chat' }),
  ).not.toBeInTheDocument();
  await user.click(screen.getByRole('button', { name: 'Inspect' }));
  expect(action).toHaveBeenCalledOnce();
  expect(screen.getByRole('button', { name: 'Inspect' })).toHaveFocus();
  await user.click(await screen.findByRole('button', { name: 'Show chat' }));
  expect(
    screen.queryByRole('button', { name: 'Show chat' }),
  ).not.toBeInTheDocument();
  expect(screen.getByRole('dialog')).toHaveFocus();
});

it('keeps expanded activity and the transcript position when resizing the chat', async () => {
  const user = new TestUserEvent();
  render(<AskAI />);
  await user.type(await openChat(user), 'Question{Enter}');
  await screen.findByText('Answer 1');
  await user.click(screen.getByRole('button', { name: 'Activity' }));
  const transcript = screen.getByRole('log', { name: 'Conversation' });
  Object.defineProperty(transcript, 'scrollHeight', { value: 1000 });
  transcript.scrollTop = 120;
  fireEvent.scroll(transcript);

  for (const name of ['Maximize chat', 'Restore chat']) {
    await user.click(screen.getByRole('button', { name }));
    expect(screen.getByText('First response')).toBeVisible();
    expect(screen.getByRole('log', { name: 'Conversation' }).scrollTop).toBe(
      120,
    );
  }
});

it('sends and displays replies on HTTP previews without crypto.randomUUID', async () => {
  const user = new TestUserEvent();
  render(<AskAI />);
  const input = await openChat(user);
  vi.stubGlobal('crypto', {
    getRandomValues: crypto.getRandomValues.bind(crypto),
  });
  await user.type(input, 'Question{Enter}');
  expect(await screen.findByText('Answer 1')).toBeVisible();
  expect(screen.getByText('Question')).toBeVisible();
  expect(screen.queryByText(/context used/)).not.toBeInTheDocument();
});

it('shares the current page on each turn and keeps its details collapsed', async () => {
  const user = new TestUserEvent();
  render(<AskAI {...scope} />);
  window.history.replaceState(null, '', '/orgs/xyz/projects/test-project/logs');
  document.title = 'Logs';
  const input = await openChat(user);
  expect(created).not.toHaveBeenCalled();
  expect(screen.getByRole('button', { name: 'Send message' })).toBeDisabled();
  await user.type(input, 'What failed?{Enter}');
  expect(await screen.findByText('Answer 1')).toBeInTheDocument();
  expect(screen.getByText('What failed?')).toBeInTheDocument();
  expect(screen.queryByText(/Dashboard context/)).not.toBeInTheDocument();
  expect(screen.queryByRole('img')).not.toBeInTheDocument();
  expect(created.mock.calls[0][1]).toEqual({
    object: { agentID: 'e412de63-afb8-45bc-80dd-bdbc30189d5d' },
  });
  expectUserAuth(created.mock.calls[0][0]);
  expectUserAuth(requests[0].headers);
  expect(messages[0]).toContain(window.location.href);
  expect(messages[0]).toContain('"title":"Logs"');

  await user.click(screen.getByRole('button', { name: 'Close chat' }));
  window.history.replaceState(
    null,
    '',
    '/orgs/xyz/projects/test-project/metrics?metricRange=24h',
  );
  document.title = 'Metrics';
  await user.type(await openChat(user), 'What about here?');
  await user.click(screen.getByRole('button', { name: 'Send message' }));
  expect(await screen.findByText('Answer 2')).toBeInTheDocument();
  expect(screen.getByRole('textbox')).toHaveFocus();
  expect(created).toHaveBeenCalledTimes(1);
  expect(messages[1]).toContain(window.location.href);
  expect(messages[1]).toContain('"title":"Metrics"');
  const pages = screen.getAllByRole('button', { name: 'Page context' });
  await user.click(pages[0]);
  expect(screen.getByText('Logs')).toBeVisible();
  expect(screen.getByText(mockOrganization.id)).toBeVisible();
  expect(screen.queryByText('Metrics')).not.toBeInTheDocument();
  await user.click(pages[1]);
  expect(screen.getByText('Metrics')).toBeVisible();
  for (const message of messages) {
    expect(message).toContain(`"organizationId":"${mockOrganization.id}"`);
    expect(message).toContain(`"projectId":"${mockApplication.id}"`);
    expect(message).toContain('"region":"us-east-1"');
    expect(message).not.toContain('admin-secret');
  }
});

it('shows display names above the composer and keeps the identifiers in the tooltip', async () => {
  const user = new TestUserEvent();
  const view = render(<AskAI {...scope} />);
  await openChat(user);
  const label = screen.getByRole('button', {
    name: /^Test organization\s*\/\s*Test Project$/,
  });
  expect(label).not.toHaveTextContent(scope.orgSlug);
  expect(label).not.toHaveTextContent(scope.appSubdomain);
  await user.keyboard('{Shift>}{Tab}{/Shift}');
  expect(label).toHaveFocus();
  const tooltip = await screen.findByRole('tooltip');
  expect(tooltip).toHaveTextContent('Test organization (xyz)');
  expect(tooltip).toHaveTextContent('Test Project (test-project)');

  view.rerender(<AskAI orgSlug={scope.orgSlug} />);
  const orgLabel = await screen.findByRole('button', {
    name: 'Test organization',
  });
  expect(orgLabel).toHaveTextContent(/^Test organization$/);
  expect(screen.queryByText('Test Project')).not.toBeInTheDocument();

  view.rerender(<AskAI />);
  await screen.findByRole('textbox', { name: 'Message' });
  expect(screen.queryByText('Test organization')).not.toBeInTheDocument();
});

it('resets the conversation and scope when leaving a project or starting a new chat', async () => {
  const user = new TestUserEvent();
  const view = render(<AskAI {...scope} />);
  await user.type(await openChat(user), 'Project question{Enter}');
  await screen.findByText('Answer 1');

  view.rerender(<AskAI orgSlug="xyz" />);
  const input = await screen.findByRole('textbox', { name: 'Message' });
  expect(screen.queryByText('Project question')).not.toBeInTheDocument();
  await user.type(input, 'Org question{Enter}');
  await screen.findByText('Answer 2');
  expect(messages[1]).toContain(mockOrganization.id);
  expect(messages[1]).not.toContain('projectId');

  await user.click(screen.getByRole('button', { name: 'New chat' }));
  expect(screen.queryByText('Org question')).not.toBeInTheDocument();
  await user.type(screen.getByRole('textbox'), 'New question{Enter}');
  await screen.findByText('Answer 3');
  expect(requests.map(({ url }) => url)).toEqual(
    [1, 2, 3].map((id) => `${AI_URL}/agents/sessions/chat-${id}/messages`),
  );
});

it('loads chat history on demand, checks its scope and continues the saved session', async () => {
  const user = new TestUserEvent();
  const read = vi.fn();
  render(<AskAI {...scope} />);
  await user.type(await openChat(user), 'Past question{Enter}');
  await screen.findByText('Answer 1');
  server.use(...savedChatHandlers(messages[0], read));
  await user.click(screen.getByRole('button', { name: 'New chat' }));
  expect(read).not.toHaveBeenCalled();
  await user.click(screen.getByRole('button', { name: 'Chat history' }));
  const previous = await screen.findByRole('button', { name: /Past question/ });
  expect(screen.getByText('Sessions for this context')).toBeVisible();
  expect(screen.getByText('Other sessions')).toBeVisible();
  expect(
    screen.getByRole('button', { name: /Other project.*older-project/ }),
  ).toBeVisible();
  expect(
    screen.getAllByRole('button', { name: /Past question|Other project/ })[0],
  ).toBe(previous);
  expect(screen.queryByText(/Dashboard context/)).not.toBeInTheDocument();
  await user.click(previous);
  expect(await screen.findByText('Saved answer')).toBeVisible();
  expect(screen.getByRole('textbox')).toHaveFocus();
  await user.click(screen.getByRole('button', { name: 'Page context' }));
  expect(screen.getByText(mockOrganization.id)).toBeVisible();
  expect(read.mock.calls[0][1]).toMatchObject({
    agentID: 'e412de63-afb8-45bc-80dd-bdbc30189d5d',
    userID: mockSession.user?.id,
  });
  expect(read.mock.calls[1][1]).toEqual({ sessionID: 'chat-1' });
  for (const [request] of read.mock.calls) {
    expectUserAuth(request.headers);
  }
  document.title = 'New page';
  await user.type(screen.getByRole('textbox'), 'Follow-up{Enter}');
  await screen.findByText('Answer 2');
  expect(created).toHaveBeenCalledOnce();
  expect(requests[1].url).toBe(requests[0].url);
  expect(messages[1]).toContain('New page');
});

it('restores full activity without a previous live stream or a pending-approval field', async () => {
  const user = new TestUserEvent();
  const first = buildChatMessage('Past question', currentPage({}));
  const calls = [
    {
      id: 'read',
      name: 'graphql_query',
      arguments: '{"query":"{ apps { id } }"}',
      provider_metadata: { internal: 'opaque' },
    },
    {
      id: 'write',
      name: 'graphql_mutation',
      arguments: '{"query":"mutation { updateProject }"}',
    },
  ];
  const queries: string[] = [];
  server.use(...savedChatHandlers(first, vi.fn()));
  server.use(
    nhostGraphQLLink.query('DashboardChat', ({ query }) => {
      queries.push(query);
      return HttpResponse.json({
        data: {
          aiAgentSession: {
            id: 'chat-1',
            agentID: 'e412de63-afb8-45bc-80dd-bdbc30189d5d',
            userID: mockSession.user?.id,
            agentMessages: [
              { role: 'user', id: 'user', content: first },
              {
                role: 'assistant',
                id: 'call',
                content: '',
                toolCalls: calls,
                inputTokens: '31',
                outputTokens: 5,
                timeToFirstTokenMs: '730',
                cacheWriteTokens: 12,
              },
              {
                role: 'tool',
                id: 't2',
                toolCallID: 'write',
                toolName: 'graphql_mutation',
                status: 'denied',
                content: 'Declined',
              },
              {
                role: 'tool',
                id: 't1',
                toolCallID: 'read',
                toolName: 'graphql_query',
                status: 'completed',
                durationMs: 88,
                content: '<img src="https://example.com/raw-result">',
              },
              {
                role: 'assistant',
                id: 'reply',
                content: 'Saved answer',
                inputTokens: '50',
                outputTokens: '9',
                reasoningTokens: 6,
                costUSD: '0.0123',
                contextWindow: 500,
                estimatedInputTokens: 75,
                reservedOutputTokens: 25,
                availableTokens: 400,
                contextCompaction: { messages_compacted: 7 },
              },
            ],
          },
        },
      });
    }),
  );
  render(<AskAI />);
  await openChat(user);
  await user.click(screen.getByRole('button', { name: 'Chat history' }));
  await user.click(
    await screen.findByRole('button', { name: /Past question/ }),
  );
  await screen.findByText('Saved answer');
  expect(screen.queryByText(/raw-result/)).not.toBeInTheDocument();
  expect(
    screen.queryByRole('button', { name: 'Approve all' }),
  ).not.toBeInTheDocument();
  await user.click(
    screen.getByRole('button', {
      name: 'Activity · 2 tool calls · 6 reasoning tokens · 15% context used',
    }),
  );
  for (const value of ['81', '14', '0.7 s', '12', '0.0123', '400', '7']) {
    expect(screen.getByText(value)).toBeVisible();
  }
  await user.click(
    screen.getByRole('button', { name: /graphql_query · Result received/ }),
  );
  expect(screen.getByText(/apps.*id/)).toBeVisible();
  expect(screen.getByText(/Duration: 88 ms/)).toBeVisible();
  expect(screen.getByText(/<img.*raw-result/)).toBeVisible();
  expect(screen.queryByRole('img')).not.toBeInTheDocument();
  expect(screen.queryByText(/opaque/)).not.toBeInTheDocument();
  await user.click(
    screen.getByRole('button', { name: /graphql_mutation · Denied/ }),
  );
  expect(screen.getByText('Declined')).toBeVisible();
  expect(queries).toHaveLength(1);
  expect(queries[0]).not.toContain('pendingToolCalls');
  expect(queries[0]).toContain('toolCalls');
  expect(queries[0]).toContain('inputTokens');
  expect(messages).toHaveLength(0);
});

it('restores pending changes for review without running them on open', async () => {
  const user = new TestUserEvent();
  const first = buildChatMessage('Past question', currentPage({}));
  const pending = [
    {
      id: 'approval',
      name: 'graphql_mutation',
      arguments: '{"query":"mutation { updateProject }"}',
    },
  ];
  const decisions = vi.fn();
  server.use(...savedChatHandlers(first, vi.fn()));
  server.use(
    nhostGraphQLLink.query('DashboardChat', () =>
      HttpResponse.json({
        data: {
          aiAgentSession: {
            id: 'chat-1',
            agentID: 'e412de63-afb8-45bc-80dd-bdbc30189d5d',
            userID: mockSession.user?.id,
            agentMessages: [
              { id: 'one', role: 'user', content: first },
              { id: 'two', role: 'assistant', content: '', toolCalls: pending },
            ],
          },
        },
      }),
    ),
    http.post(
      `${AI_URL}/agents/sessions/chat-1/approve-tools`,
      async ({ request }) => {
        decisions(await request.json());
        return stream(['content_delta', 'Denied change'], ['done', '']);
      },
    ),
  );
  render(<AskAI />);
  await openChat(user);
  await user.click(screen.getByRole('button', { name: 'Chat history' }));
  await user.click(
    await screen.findByRole('button', { name: /Past question/ }),
  );
  await screen.findByText(/updateProject/);
  expect(screen.getByRole('textbox')).toHaveAttribute('readonly');
  await user.click(screen.getByRole('button', { name: 'New chat' }));
  expect(screen.queryByText(/updateProject/)).not.toBeInTheDocument();
  expect(screen.getByRole('textbox')).not.toHaveAttribute('readonly');
  await user.click(screen.getByRole('button', { name: 'Chat history' }));
  await user.click(
    await screen.findByRole('button', { name: /Past question/ }),
  );
  await screen.findByText(/updateProject/);
  expect(decisions).not.toHaveBeenCalled();
  await user.click(screen.getByRole('button', { name: 'Deny all' }));
  await screen.findByText('Denied change');
  expect(decisions).toHaveBeenCalledWith({
    decisions: [{ tool_call_id: 'approval', approved: false }],
  });
  expect(screen.getByRole('textbox')).not.toHaveAttribute('readonly');
});

it('keeps history readable on an older text-only schema', async () => {
  const user = new TestUserEvent();
  const first = buildChatMessage('Past question', currentPage({}));
  const requestsSeen: string[] = [];
  server.use(...savedChatHandlers(first, vi.fn()));
  server.use(
    nhostGraphQLLink.query('DashboardChat', ({ query }) => {
      requestsSeen.push(query);
      if (query.includes('toolCalls')) {
        return HttpResponse.json({
          errors: [
            {
              message:
                'Cannot query field "toolCalls" on type "aiAgentMessages".',
            },
          ],
        });
      }
      return undefined;
    }),
  );
  render(<AskAI />);
  await openChat(user);
  await user.click(screen.getByRole('button', { name: 'Chat history' }));
  await user.click(
    await screen.findByRole('button', { name: /Past question/ }),
  );
  expect(await screen.findByText('Saved answer')).toBeVisible();
  expect(requestsSeen).toHaveLength(2);
  expect(requestsSeen[1]).not.toContain('toolCalls');
});

it('keeps a rejected follow-up for a new chat when a saved approval is unavailable', async () => {
  const user = new TestUserEvent();
  render(<AskAI {...scope} />);
  await user.type(await openChat(user), 'Past question{Enter}');
  await screen.findByText('Answer 1');
  server.use(
    ...savedChatHandlers(messages[0], vi.fn()),
    http.post(`${AI_URL}/agents/sessions/chat-1/messages`, () =>
      HttpResponse.json(
        { error: 'session has pending tool approvals' },
        { status: 409 },
      ),
    ),
  );
  await user.click(screen.getByRole('button', { name: 'New chat' }));
  await user.click(screen.getByRole('button', { name: 'Chat history' }));
  await user.click(
    await screen.findByRole('button', { name: /Past question/ }),
  );
  await screen.findByText('Saved answer');
  await user.type(screen.getByRole('textbox'), 'Follow up{Enter}');
  expect(await screen.findByRole('alert')).toHaveTextContent(
    /Message not sent.*tool approval.*New chat/,
  );
  expect(screen.queryByText('Follow up')).not.toBeInTheDocument();
  expect(screen.getByRole('textbox')).toHaveAttribute('readonly');
  expect(screen.getByRole('button', { name: 'Send message' })).toBeDisabled();
  await user.click(screen.getByRole('button', { name: 'New chat' }));
  expect(screen.getByRole('textbox')).toHaveValue('Follow up');
  expect(screen.queryByRole('alert')).not.toBeInTheDocument();
  expect(messages).toHaveLength(1);
  await user.click(screen.getByRole('button', { name: 'Send message' }));
  expect(await screen.findByText('Answer 2')).toBeVisible();
  expect(requests[1].url).toBe(`${AI_URL}/agents/sessions/chat-2/messages`);
  expect(screen.getByRole('textbox')).toHaveValue('');
});

it('resumes the chats of a project that moved from another organization', async () => {
  const user = new TestUserEvent();
  const first = buildChatMessage(
    'Past question',
    currentPage({ organizationId: 'former', projectId: mockApplication.id }),
  );
  server.use(...savedChatHandlers(first, vi.fn()));
  render(<AskAI {...scope} />);
  await openChat(user);
  await user.click(screen.getByRole('button', { name: 'Chat history' }));
  await user.click(
    await screen.findByRole('button', { name: /Past question/ }),
  );
  expect(await screen.findByText('Saved answer')).toBeVisible();
  await user.type(screen.getByRole('textbox'), 'Follow up{Enter}');
  await screen.findByText('Answer 1');
  expect(requests[0].url).toBe(`${AI_URL}/agents/sessions/chat-1/messages`);
  expect(messages[0]).toContain(`"organizationId":"${mockOrganization.id}"`);
});

// Selects a saved project chat from the account page, which navigates first.
async function selectProjectChat(user: TestUserEvent, navigated: boolean) {
  const first = buildChatMessage('Past question', {
    ...currentPage({
      organizationId: mockOrganization.id,
      projectId: mockApplication.id,
    }),
    organizationSlug: 'old-name',
    projectSubdomain: 'old-project',
    url: 'https://example.com/do-not-follow',
  });
  server.use(...savedChatHandlers(first, vi.fn()));
  vi.mocked(mockRouter.push).mockResolvedValueOnce(navigated);
  const view = render(<AskAI key="account" />);
  await openChat(user);
  await user.click(screen.getByRole('button', { name: 'Maximize chat' }));
  await user.click(screen.getByRole('button', { name: 'Chat history' }));
  const target = await screen.findByRole('button', { name: /Past question/ });
  expect(within(target).getByLabelText('Switch context')).toBeVisible();
  await user.click(target);
  await waitFor(() =>
    expect(mockRouter.push).toHaveBeenCalledWith(
      '/orgs/xyz/projects/test-project',
    ),
  );
  return { target, view };
}

it('opens the project overview and restores the verified chat once', async () => {
  const user = new TestUserEvent();
  const { view } = await selectProjectChat(user, true);
  view.rerender(<AskAI key="project" {...scope} />);
  expect(await screen.findByText('Saved answer')).toBeVisible();
  expect(screen.getByRole('button', { name: 'Restore chat' })).toBeVisible();
  expect(requests).toHaveLength(0);
  await user.type(screen.getByRole('textbox'), 'Follow up{Enter}');
  await screen.findByText('Answer 1');
  expect(requests[0].url).toBe(`${AI_URL}/agents/sessions/chat-1/messages`);
  expect(messages[0]).toContain('"projectSubdomain":"test-project"');
  expect(created).not.toHaveBeenCalled();
  view.rerender(<AskAI key="another-instance" {...scope} />);
  expect(await openChat(user)).toHaveValue('');
  expect(screen.queryByText('Saved answer')).not.toBeInTheDocument();
});

it('stays in history and drops the chat when the navigation is cancelled', async () => {
  const user = new TestUserEvent();
  const { target, view } = await selectProjectChat(user, false);
  expect(await screen.findByRole('alert')).toHaveTextContent('Couldn’t open');
  await act(async () => {
    onlineManager.setOnline(false);
    onlineManager.setOnline(true);
    // Leave time for a reload, which would navigate again without a click.
    await new Promise((resolve) => setTimeout(resolve, 50));
  });
  expect(mockRouter.push).toHaveBeenCalledOnce();
  expect(target).toBeEnabled();
  view.rerender(<AskAI key="project" {...scope} />);
  expect(await openChat(user)).toHaveValue('');
  expect(screen.queryByText('Saved answer')).not.toBeInTheDocument();
});

it('switches to an organization chat under the same header', async () => {
  const user = new TestUserEvent();
  const view = render(<AskAI {...scope} />);
  const first = buildChatMessage(
    'Past question',
    currentPage({ organizationId: mockOrganization.id }),
  );
  server.use(...savedChatHandlers(first, vi.fn()));
  vi.mocked(mockRouter.push).mockResolvedValueOnce(true);
  await openChat(user);
  await user.click(screen.getByRole('button', { name: 'Chat history' }));
  await user.click(
    await screen.findByRole('button', { name: /Past question/ }),
  );
  await waitFor(() =>
    expect(mockRouter.push).toHaveBeenCalledWith('/orgs/xyz/projects'),
  );
  view.rerender(<AskAI orgSlug="xyz" />);
  expect(await screen.findByText('Saved answer')).toBeVisible();
  await user.type(screen.getByRole('textbox'), 'Follow up{Enter}');
  await screen.findByText('Answer 1');
  expect(messages[0]).not.toContain('projectId');
});

it('previews another project without replacing the active chat or draft', async () => {
  const user = new TestUserEvent();
  render(<AskAI {...scope} />);
  const input = await openChat(user);
  await user.type(input, 'Past question{Enter}');
  await screen.findByText('Answer 1');
  await user.type(input, 'Keep me');
  const read = vi.fn();
  const response = Promise.withResolvers<void>();
  server.use(...savedChatHandlers(messages[0], read));
  server.use(
    nhostGraphQLLink.query('DashboardChat', async () => {
      await response.promise;
      return undefined;
    }),
  );
  await user.click(screen.getByRole('button', { name: 'Chat history' }));
  const other = await screen.findByRole('button', { name: /Other project/ });
  await user.click(other);
  await waitFor(() => expect(other).toBeDisabled());
  const history = screen.getByRole('region', { name: 'Chat history' });
  expect(history).toHaveFocus();
  await user.click(screen.getByRole('button', { name: 'Maximize chat' }));
  response.resolve();
  expect(await screen.findByText('Saved answer')).toBeVisible();
  for (const name of ['Restore chat', 'Maximize chat']) {
    await user.click(screen.getByRole('button', { name }));
    expect(screen.getByText(/Read-only.*older-project/)).toBeVisible();
    expect(screen.getByText('Saved answer')).toBeVisible();
  }
  expect(read).toHaveBeenCalledTimes(2);
  expect(mockRouter.push).not.toHaveBeenCalled();
  expect(screen.queryByRole('textbox')).not.toBeInTheDocument();
  await user.click(screen.getByRole('button', { name: 'Back to history' }));
  expect(history).toHaveFocus();
  await user.click(
    screen.getByRole('button', { name: /Past question.*Current/ }),
  );
  expect(screen.getByRole('textbox')).toHaveValue('Keep me');
  expect(screen.getByText('Answer 1')).toBeVisible();
  expect(messages).toHaveLength(1);
});

it('finds this project on the next page while keeping all other sessions visible', async () => {
  const user = new TestUserEvent();
  render(<AskAI {...scope} />);
  await user.type(await openChat(user), 'Past question{Enter}');
  await screen.findByText('Answer 1');
  const offsets: number[] = [];
  server.use(
    nhostGraphQLLink.query('DashboardChats', ({ variables }) => {
      offsets.push(variables.offset);
      const updatedAt = '2026-01-15T12:00:00Z';
      const rows =
        variables.offset === 0
          ? Array.from({ length: 30 }, (_, index) => ({
              id: `legacy-${index}`,
              updatedAt,
              agentMessages: [{ content: `Legacy chat ${index}` }],
            }))
          : [
              {
                id: 'chat-1',
                updatedAt,
                agentMessages: [{ content: messages[0] }],
              },
            ];
      return HttpResponse.json({ data: { aiAgentSessions: rows } });
    }),
  );
  await user.click(screen.getByRole('button', { name: 'Chat history' }));
  expect(
    await screen.findByRole('button', { name: /Past question/ }),
  ).toBeVisible();
  expect(offsets).toEqual([0, 30]);
  expect(screen.getAllByText(/Legacy chat/)).toHaveLength(30);
  expect(screen.queryByText(/No sessions/)).not.toBeInTheDocument();
  expect(screen.queryByText('Load older chats')).not.toBeInTheDocument();
});

it.each([
  { mismatch: 'scope', projectId: 'other', userId: mockSession.user?.id },
  { mismatch: 'user', projectId: mockApplication.id, userId: 'other' },
])(
  'rejects mismatched $mismatch in a saved chat without replacing the draft',
  async ({ projectId, userId }) => {
    const user = new TestUserEvent();
    render(<AskAI {...scope} />);
    const input = await openChat(user);
    await user.type(input, 'Past question{Enter}');
    await screen.findByText('Answer 1');
    await user.click(screen.getByRole('button', { name: 'New chat' }));
    await user.type(screen.getByRole('textbox'), 'Draft');
    server.use(
      ...savedChatHandlers(
        messages[0],
        vi.fn(),
        messages[0].replace('"projectId":"1"', `"projectId":"${projectId}"`),
        userId,
      ),
    );
    await user.click(screen.getByRole('button', { name: 'Chat history' }));
    await user.click(
      await screen.findByRole('button', { name: /Past question/ }),
    );
    expect(await screen.findByRole('alert')).toHaveTextContent('Couldn’t open');
    expect(screen.queryByText('Saved answer')).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Back to chat' }));
    expect(screen.getByRole('textbox')).toHaveValue('Draft');
  },
);

it('shows context usage, reasoning counts and tool details without executing returned markup', async () => {
  const user = new TestUserEvent();
  server.use(
    http.post<{ sessionId: string }, { message: string }>(
      `${SESSION_URL}/messages`,
      async ({ request }) => {
        messages.push((await request.json()).message);
        return stream(
          [
            'context_compacted',
            JSON.stringify({
              strategy: 'vcc',
              estimated_tokens_before: 74,
              estimated_tokens_after: 55,
              messages_compacted: 3,
              messages_retained: 8,
              duration_ms: 20,
            }),
          ],
          [
            'context_usage',
            JSON.stringify({
              context_window: 200,
              estimated_input_tokens: 55,
              reserved_output_tokens: 40,
              available_tokens: 105,
            }),
          ],
          ['content_delta', 'I will check.'],
          ['tool_use_start', 'graphql_query'],
          [
            'tool_call',
            JSON.stringify({
              id: 'tc',
              name: 'graphql_query',
              arguments: '{"query":"{ apps { id } }"}',
            }),
          ],
          [
            'usage',
            JSON.stringify({
              input_tokens: 55,
              output_tokens: 13,
              reasoning_tokens: 4,
            }),
          ],
          [
            'tool_result',
            JSON.stringify({
              tool_call_id: 'tc',
              tool_name: 'graphql_query',
              content: '<img src="https://example.com/hidden">',
            }),
          ],
          [
            'context_usage',
            JSON.stringify({
              context_window: 200,
              estimated_input_tokens: 87,
              reserved_output_tokens: 40,
              available_tokens: 73,
            }),
          ],
          ['content_delta', 'Everything looks good.'],
          [
            'usage',
            JSON.stringify({
              input_tokens: 87,
              output_tokens: 11,
              reasoning_tokens: 2,
            }),
          ],
          ['done', ''],
        );
      },
    ),
  );
  render(<AskAI {...scope} />);
  await user.type(await openChat(user), 'Past question{Enter}');
  await screen.findByText('Everything looks good.');
  expect(screen.getByText('I will check.')).toBeVisible();
  expect(screen.queryByText(/hidden/)).not.toBeInTheDocument();
  const activity = {
    name: 'Activity · 1 tool call · 6 reasoning tokens · 43.5% context used',
  };
  await user.click(screen.getByRole('button', activity));
  expect(screen.getByText('73')).toBeVisible();
  expect(screen.getByText('Messages compacted')).toBeVisible();
  expect(screen.getByText('142')).toBeVisible();
  expect(screen.getByText('24')).toBeVisible();
  await user.click(
    screen.getByRole('button', { name: /graphql_query · Result received/ }),
  );
  expect(screen.getByText(/apps.*id/)).toBeVisible();
  expect(screen.getByText(/<img src/)).toBeVisible();
  expect(screen.queryByRole('img')).not.toBeInTheDocument();

  server.use(...savedChatHandlers(messages[0], vi.fn()));
  await user.click(screen.getByRole('button', { name: 'New chat' }));
  expect(screen.queryByRole('button', activity)).not.toBeInTheDocument();
  await user.click(screen.getByRole('button', { name: 'Chat history' }));
  await user.click(
    await screen.findByRole('button', { name: /Past question/ }),
  );
  await user.click(await screen.findByRole('button', activity));
  expect(screen.getByRole('button', { name: /graphql_query/ })).toBeVisible();
});

it.each([
  {
    button: 'Approve all',
    approved: true,
    event: 'tool_result',
    status: 'Result received',
  },
  {
    button: 'Deny all',
    approved: false,
    event: 'tool_denied',
    status: 'Denied',
  },
])(
  'waits for a decision on the whole tool batch ($button)',
  async ({ button, approved, event, status }) => {
    const user = new TestUserEvent();
    const decisions = vi.fn();
    const calls = [
      {
        id: 'one',
        name: 'graphql_mutation',
        arguments: '{"query":"mutation { updateProject }"}',
        requires_approval: true,
      },
      {
        id: 'two',
        name: 'graphql_query',
        arguments: '{}',
        requires_approval: false,
      },
    ];
    server.use(
      http.post(`${SESSION_URL}/messages`, () =>
        stream([
          'tool_approval_required',
          JSON.stringify({ tool_calls: calls }),
        ]),
      ),
      http.post(`${SESSION_URL}/approve-tools`, async ({ request }) => {
        decisions(await request.json(), request.headers);
        return stream(
          [
            event,
            JSON.stringify({
              tool_call_id: 'one',
              tool_name: 'graphql_mutation',
              content: 'Outcome',
            }),
          ],
          ['content_delta', 'Finished'],
          ['done', ''],
        );
      }),
    );
    render(<AskAI />);
    await user.type(await openChat(user), 'Change my project{Enter}');
    await screen.findByText(/updateProject/);
    expect(screen.getByRole('textbox')).toHaveAttribute('readonly');
    expect(decisions).not.toHaveBeenCalled();
    expect(screen.getByRole('button', { name: 'Chat history' })).toBeEnabled();
    expect(
      screen.getByRole('button', { name: /Activity · 2 tool calls/ }),
    ).toBeVisible();
    await user.click(screen.getByRole('button', { name: button }));
    await screen.findByText('Finished');
    expect(screen.getByRole('textbox')).toHaveFocus();
    expect(decisions).toHaveBeenCalledTimes(1);
    expect(decisions.mock.calls[0][0]).toEqual({
      decisions: calls.map(({ id }) => ({ tool_call_id: id, approved })),
    });
    expectUserAuth(decisions.mock.calls[0][1]);
    expect(screen.getByRole('textbox')).not.toHaveAttribute('readonly');
    await user.click(
      screen.getByRole('button', { name: /Activity · 2 tool calls/ }),
    );
    expect(
      screen.getByRole('button', { name: `graphql_mutation · ${status}` }),
    ).toBeVisible();
  },
);

async function requestApproval(user: TestUserEvent) {
  const call = {
    id: 'one',
    name: 'graphql_mutation',
    arguments: '{"query":"mutation { updateProject }"}',
    requires_approval: true,
  };
  server.use(
    http.post(`${SESSION_URL}/messages`, () =>
      stream([
        'tool_approval_required',
        JSON.stringify({ tool_calls: [call] }),
      ]),
    ),
  );
  render(<AskAI />);
  await user.type(await openChat(user), 'Change my project{Enter}');
  return screen.findByRole('button', { name: 'Approve all' });
}

// The first decision gets no answer from the service. The retry gets `reply`.
async function retryFailedDecision(user: TestUserEvent, reply: () => Response) {
  const decisions = vi.fn();
  const url = `${SESSION_URL}/approve-tools`;
  server.use(
    http.post(
      url,
      async ({ request }) => {
        decisions(await request.json());
        return new HttpResponse(null, { status: 502 });
      },
      { once: true },
    ),
    http.post(url, async ({ request }) => {
      decisions(await request.json());
      return reply();
    }),
  );
  await user.click(await requestApproval(user));
  expect(await screen.findByRole('alert')).toHaveTextContent('may have run');
  expect(decisions).toHaveBeenCalledOnce();
  expect(screen.getByRole('textbox')).toHaveAttribute('readonly');
  expect(screen.getByRole('button', { name: 'Deny all' })).toBeEnabled();
  await user.click(screen.getByRole('button', { name: 'Approve all' }));
  await waitFor(() =>
    expect(
      screen.queryByRole('button', { name: 'Approve all' }),
    ).not.toBeInTheDocument(),
  );
  expect(decisions.mock.calls).toEqual([
    [{ decisions: [{ tool_call_id: 'one', approved: true }] }],
    [{ decisions: [{ tool_call_id: 'one', approved: true }] }],
  ]);
  expect(screen.getByRole('textbox')).not.toHaveAttribute('readonly');
}

it('keeps a failed tool decision for a manual retry', async () => {
  await retryFailedDecision(new TestUserEvent(), () =>
    stream(['content_delta', 'Finished'], ['done', '']),
  );
  expect(await screen.findByText('Finished')).toBeVisible();
});

it('clears the approval when the retried decision was already resolved', async () => {
  await retryFailedDecision(new TestUserEvent(), () =>
    HttpResponse.json({ error: 'no pending tool approvals' }, { status: 400 }),
  );
  expect(await screen.findByRole('alert')).toHaveTextContent(
    'already resolved',
  );
});

it('lets the user leave a chat whose tool decision keeps failing', async () => {
  const user = new TestUserEvent();
  server.use(
    http.post(`${SESSION_URL}/approve-tools`, () =>
      HttpResponse.json(
        { error: 'decision references unknown tool call: one' },
        { status: 400 },
      ),
    ),
  );
  await user.click(await requestApproval(user));
  expect(await screen.findByRole('alert')).toBeVisible();
  expect(screen.getByRole('button', { name: 'Approve all' })).toBeEnabled();
  expect(screen.getByRole('button', { name: 'Chat history' })).toBeEnabled();
  await user.click(screen.getByRole('button', { name: 'New chat' }));
  expect(
    screen.queryByRole('button', { name: 'Approve all' }),
  ).not.toBeInTheDocument();
  await user.type(screen.getByRole('textbox'), 'Another question');
  expect(screen.getByRole('textbox')).toHaveValue('Another question');
});

it('keeps the batch if a decision is stopped before the first event', async () => {
  const user = new TestUserEvent();
  server.use(
    http.post(`${SESSION_URL}/approve-tools`, ({ request }) => {
      const body = new ReadableStream({
        start(controller) {
          request.signal.addEventListener('abort', () => controller.close());
          requests.push(request);
        },
      });
      return new HttpResponse(body, {
        headers: { 'Content-Type': 'text/event-stream' },
      });
    }),
  );
  await requestApproval(user);
  await user.click(screen.getByRole('button', { name: 'Deny all' }));
  await waitFor(() => expect(requests).toHaveLength(1));
  expect(screen.getByRole('button', { name: 'Approve all' })).toBeDisabled();
  await user.click(screen.getByRole('button', { name: 'Stop reply' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('Reply stopped');
  expect(requests[0].signal.aborted).toBe(true);
  expect(screen.getByRole('button', { name: 'Deny all' })).toBeEnabled();
  expect(screen.getByRole('textbox')).toHaveAttribute('readonly');
});

it('does not offer to repeat accepted decisions after a mid-reply disconnect', async () => {
  const user = new TestUserEvent();
  server.use(
    http.post(`${SESSION_URL}/approve-tools`, () =>
      stream(['content_delta', 'Partial']),
    ),
  );
  await user.click(await requestApproval(user));
  expect(await screen.findByRole('alert')).toHaveTextContent('may have run');
  expect(screen.getByText('Partial')).toBeVisible();
  expect(
    screen.queryByRole('button', { name: 'Approve all' }),
  ).not.toBeInTheDocument();
  expect(screen.getByRole('textbox')).not.toHaveAttribute('readonly');
});

it('keeps focus on Stop during a reply and moves it to the message box after', async () => {
  const user = new TestUserEvent();
  const encoder = new TextEncoder();
  let reply: ReadableStreamDefaultController<Uint8Array> | undefined;
  server.use(
    http.post(
      `${SESSION_URL}/messages`,
      () =>
        new HttpResponse(
          new ReadableStream<Uint8Array>({
            start(controller) {
              reply = controller;
            },
          }),
          { headers: { 'Content-Type': 'text/event-stream' } },
        ),
    ),
  );
  render(<AskAI />);
  const input = await openChat(user);
  await user.type(input, 'Help{Enter}');
  const stop = await screen.findByRole('button', { name: 'Stop reply' });
  await waitFor(() => expect(reply).toBeDefined());
  await user.keyboard('{Tab}');
  expect(stop).toHaveFocus();
  reply?.enqueue(encoder.encode('event: content_delta\ndata: First words\n\n'));
  await screen.findByText('First words');
  expect(stop).toHaveFocus();
  reply?.enqueue(encoder.encode('event: done\ndata:\n\n'));
  reply?.close();
  await waitFor(() => expect(stop).not.toBeInTheDocument());
  expect(input).toHaveFocus();
});

it('shows partial text, prevents concurrent sends and lets the user stop a reply', async () => {
  const user = new TestUserEvent();
  const aborted = vi.fn();
  server.use(
    http.post(`${SESSION_URL}/messages`, ({ request }) => {
      requests.push(request);
      const body = new ReadableStream({
        start(controller) {
          controller.enqueue(
            new TextEncoder().encode(
              'event: content_delta\ndata: First words\n\n',
            ),
          );
          request.signal.addEventListener('abort', () => {
            aborted();
            controller.close();
          });
        },
      });
      return new HttpResponse(body, {
        headers: { 'Content-Type': 'text/event-stream' },
      });
    }),
  );
  render(<AskAI />);
  const input = await openChat(user);
  await user.type(input, 'Help{Enter}');
  await screen.findByText('First words');
  expect(screen.getByRole('button', { name: 'Chat history' })).toBeDisabled();
  await user.type(input, 'Follow up{Enter}');
  expect(input).toHaveValue('Follow up');
  await user.click(screen.getByRole('button', { name: 'Close chat' }));
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  expect(await openChat(user)).toHaveValue('Follow up');
  expect(screen.getByText('First words')).toBeVisible();
  expect(aborted).not.toHaveBeenCalled();
  const stop = screen.getByRole('button', { name: 'Stop reply' });
  await user.click(stop);
  expect(await screen.findByRole('alert')).toHaveTextContent('Reply stopped');
  expect(aborted).toHaveBeenCalledOnce();
  expect(requests).toHaveLength(1);
  expect(screen.getByRole('textbox')).toHaveValue('Follow up');
  expect(screen.getByRole('textbox')).toHaveFocus();
  // If Send reused this element, browsers would submit the draft on Stop.
  expect(stop).not.toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Send message' })).toBeEnabled();
});

// The service refuses the first message because an earlier reply is finishing.
async function sendToBusySession(user: TestUserEvent) {
  server.use(
    http.post(
      `${SESSION_URL}/messages`,
      () => HttpResponse.json({ error: 'session is busy' }, { status: 409 }),
      { once: true },
    ),
  );
  render(<AskAI />);
  const input = await openChat(user);
  await user.type(input, 'Help{Enter}');
  expect(await screen.findByRole('alert')).toHaveTextContent(
    'Not sent. The previous reply is still finishing.',
  );
  await waitFor(() => expect(input).toHaveValue('Help'));
  expect(screen.queryByText('Help')).not.toBeInTheDocument();
  return input;
}

it('puts a message back in the composer when the session is still busy', async () => {
  const user = new TestUserEvent();
  const input = await sendToBusySession(user);
  await user.click(screen.getByRole('button', { name: 'Send message' }));
  expect(await screen.findByText('Answer 1')).toBeVisible();
  expect(screen.getByText('Help')).toBeVisible();
  expect(input).toHaveValue('');
  expect(created).toHaveBeenCalledOnce();
});

it('keeps an unsent message for a new chat', async () => {
  const user = new TestUserEvent();
  const input = await sendToBusySession(user);
  await user.click(screen.getByRole('button', { name: 'New chat' }));
  expect(screen.queryByRole('alert')).not.toBeInTheDocument();
  expect(input).toHaveValue('Help');
  await user.click(screen.getByRole('button', { name: 'Send message' }));
  expect(await screen.findByText('Answer 1')).toBeVisible();
  expect(requests[0].url).toBe(`${AI_URL}/agents/sessions/chat-2/messages`);
});

it.each([
  {
    failure: 'a service error',
    respond: () => stream(['error', 'internal details'], ['done', '']),
    alert: 'Could not finish',
  },
  {
    failure: 'a disconnect',
    respond: () => stream(['content_delta', 'Partial']),
    alert: 'Could not finish',
  },
  {
    failure: 'a rejected request',
    respond: () => new HttpResponse(null, { status: 403 }),
    alert: 'Could not finish',
  },
  {
    failure: 'a truncated reply',
    respond: () =>
      stream(
        ['content_delta', 'Partial'],
        ['stop_reason', '{"reason":"max_tokens"}'],
        ['done', ''],
      ),
    alert: 'reached its length limit',
  },
  {
    failure: 'a refusal',
    respond: () =>
      stream(['stop_reason', '{"reason":"refusal"}'], ['done', '']),
    alert: 'declined to answer',
  },
  {
    failure: 'a message over the context limit',
    respond: () => stream(['error', 'context budget exceeded']),
    alert: 'Your message is too long',
  },
])(
  'reports $failure without replaying the message',
  async ({ respond, alert }) => {
    const user = new TestUserEvent();
    const attempts = vi.fn();
    server.use(
      http.post(`${SESSION_URL}/messages`, () => {
        attempts();
        return respond();
      }),
    );
    render(<AskAI />);
    await user.type(await openChat(user), 'Help{Enter}');
    expect(await screen.findByRole('alert')).toHaveTextContent(alert);
    expect(attempts).toHaveBeenCalledTimes(1);
    expect(screen.queryByText('internal details')).not.toBeInTheDocument();
    await user.type(screen.getByRole('textbox'), 'Next question');
    await waitFor(() =>
      expect(
        screen.getByRole('button', { name: 'Send message' }),
      ).toBeEnabled(),
    );
  },
);

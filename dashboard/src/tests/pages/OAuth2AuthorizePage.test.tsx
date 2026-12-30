import { HttpResponse, http } from 'msw';
import { setupServer } from 'msw/node';
import { useRouter } from 'next/router';
import type { GetMcpAccessQuery } from '@/generated/graphql';
import OAuth2AuthorizePage from '@/pages/oauth2/authorize';
import { mockMatchMediaValue, mockRouter, mockSession } from '@/tests/mocks';
import nhostGraphQLLink from '@/tests/msw/mocks/graphql/nhostGraphQLLink';
import tokenQuery from '@/tests/msw/mocks/rest/tokenQuery';
import {
  mockScrollIntoViewAndPointerCapture,
  queryClient,
  render,
  screen,
  TestUserEvent,
  waitFor,
} from '@/tests/testUtils';

vi.mock('next/router', () => ({ useRouter: vi.fn() }));

mockScrollIntoViewAndPointerCapture();

const server = setupServer(tokenQuery);
const requests: Request[] = [];

beforeAll(() => {
  server.events.on('request:start', ({ request }) => requests.push(request));
  server.listen({ onUnhandledRequest: 'error' });
});

beforeEach(() => {
  requests.length = 0;
  window.matchMedia = vi.fn().mockImplementation(mockMatchMediaValue);
  vi.mocked(useRouter).mockReturnValue({
    ...mockRouter,
    pathname: '/oauth2/authorize',
    route: '/oauth2/authorize',
    asPath: '/oauth2/authorize?request_id=request-123',
    query: { request_id: 'request-123' },
  });
  vi.stubGlobal(
    'window',
    Object.create(window, {
      location: {
        value: new URL(
          'http://localhost:3000/oauth2/authorize?request_id=request-123',
        ),
      },
    }),
  );
});

afterEach(() => {
  queryClient.clear();
  server.resetHandlers();
  vi.unstubAllGlobals();
  vi.clearAllMocks();
});

afterAll(() => {
  server.close();
  server.events.removeAllListeners();
});

describe('OAuth2AuthorizePage Cancel', () => {
  it.each([
    {
      name: 'neither state nor issuer',
      details: {},
      expectedSuffix: '',
    },
    {
      name: 'state only',
      details: { state: 'opaque +/?=&%#' },
      expectedSuffix: '&state=opaque+%2B%2F%3F%3D%26%25%23',
    },
    {
      name: 'issuer only',
      details: { issuer: 'https://auth.example.com/v1' },
      expectedSuffix: '&iss=https%3A%2F%2Fauth.example.com%2Fv1',
    },
    {
      name: 'both state and issuer',
      details: {
        state: 'opaque +/?=&%#',
        issuer: 'https://auth.example.com/v1',
      },
      expectedSuffix:
        '&state=opaque+%2B%2F%3F%3D%26%25%23&iss=https%3A%2F%2Fauth.example.com%2Fv1',
    },
  ])(
    'redirects with $name without completing consent',
    async ({ details, expectedSuffix }) => {
      server.use(
        http.get('*/oauth2/login', () =>
          HttpResponse.json({
            requestId: 'request-123',
            clientId: 'test-client',
            redirectUri:
              'https://client.example.com/callback?existing=keep%2Bme&repeated=one&repeated=two',
            scopes: ['openid', 'profile'],
            ...details,
          }),
        ),
      );
      const user = new TestUserEvent();
      render(<OAuth2AuthorizePage />);

      await user.click(await screen.findByRole('button', { name: 'Cancel' }));

      await waitFor(() =>
        expect(window.location.href).toBe(
          `https://client.example.com/callback?existing=keep%2Bme&repeated=one&repeated=two&error=access_denied&error_description=The+user+denied+the+authorization+request.${expectedSuffix}`,
        ),
      );
      expect(
        requests
          .filter(({ url }) => new URL(url).pathname === '/v1/oauth2/login')
          .map(({ method, url }) => ({ method, url })),
      ).toEqual([
        {
          method: 'GET',
          url: 'https://local.auth.local.nhost.run/v1/oauth2/login?request_id=request-123',
        },
      ]);
    },
  );
});

describe('OAuth2AuthorizePage projects', () => {
  const callback = 'https://client.example.com/callback?code=code-123';
  const website = { id: 'website-id', name: 'Website' };
  const api = { id: 'api-id', name: 'API' };
  const store = { id: 'store-id', name: 'Store' };
  const organizations = [
    { id: 'acme-id', name: 'Acme', apps: [website, api] },
    { id: 'globex-id', name: 'Globex', apps: [store] },
  ];
  const everything = {
    sessionID: 'request-123',
    session: {
      sessionID: 'request-123',
      clientID: 'test-client',
      allOrganizations: true,
    },
  };
  const noChoice: GetMcpAccessQuery = { organizations, mcpSessions: [] };
  /** What the page sent, in order. */
  let sent: unknown[];
  /** Whose earlier choice the page asked for. */
  let loaded: unknown;

  interface RenderOptions {
    scopes?: string[];
    access?: { data?: GetMcpAccessQuery; errors?: { message: string }[] };
    /** How many times saving the choice fails. */
    saveErrors?: number;
    approval?: () => Response | Promise<Response>;
  }

  function renderPage({
    scopes = ['openid', 'graphql:role:user_mcp'],
    access = { data: noChoice },
    saveErrors = 0,
    approval = () => HttpResponse.json({ redirectUri: callback }),
  }: RenderOptions = {}) {
    let errorsLeft = saveErrors;
    sent = [];
    server.use(
      http.get('*/oauth2/login', () =>
        HttpResponse.json({
          requestId: 'request-123',
          clientId: 'test-client',
          redirectUri: 'https://client.example.com/callback',
          scopes,
        }),
      ),
      http.post('*/oauth2/login', () => {
        sent.push('approval');
        return approval();
      }),
      nhostGraphQLLink.query('getMcpAccess', ({ variables }) => {
        loaded = variables;
        return HttpResponse.json(access);
      }),
      nhostGraphQLLink.mutation('saveMcpSession', ({ variables }) => {
        sent.push(variables);
        if (errorsLeft > 0) {
          errorsLeft -= 1;
          return HttpResponse.json({ errors: [{ message: 'not allowed' }] });
        }
        return HttpResponse.json({
          data: {
            deleteMcpSessions: { affected_rows: 0 },
            insertMcpSession: { sessionID: 'request-123' },
          },
        });
      }),
    );
    render(<OAuth2AuthorizePage />);

    return new TestUserEvent();
  }

  const findAuthorize = () =>
    screen.findByRole('button', { name: 'Authorize' });
  const findRadio = (name: string) => screen.findByRole('radio', { name });

  async function chooseProjects(
    user: TestUserEvent,
    organization: string,
    choice: string,
  ) {
    await user.click(
      screen.getByRole('combobox', { name: `Projects of ${organization}` }),
    );
    await user.click(await screen.findByRole('option', { name: choice }));
  }

  it('sends nothing until the user chooses', async () => {
    const user = renderPage();
    await findRadio('All organizations');
    expect(
      screen.queryByText(/an earlier connection of this app/),
    ).not.toBeInTheDocument();

    await user.click(await findAuthorize());
    expect(
      await screen.findByText('Choose which projects it can read.'),
    ).toBeInTheDocument();

    await user.click(await findRadio('Selected organizations'));
    await chooseProjects(user, 'Acme', 'Selected projects');
    await user.click(await findAuthorize());
    expect(
      await screen.findByText('Select at least one organization or project.'),
    ).toBeInTheDocument();

    expect(sent).toEqual([]);
  });

  it('can be used with the keyboard', async () => {
    const user = renderPage();
    const allOrganizations = await findRadio('All organizations');

    await user.keyboard('{Tab}');
    expect(allOrganizations).toHaveFocus();
    await user.keyboard(' ');
    await user.keyboard('{Tab}');
    await user.keyboard('{Enter}');

    await waitFor(() => expect(window.location.href).toBe(callback));
    expect(sent).toEqual([everything, 'approval']);
  });

  it('saves whole organizations and selected projects', async () => {
    const user = renderPage();

    await user.click(await findRadio('Selected organizations'));
    await chooseProjects(user, 'Globex', 'All projects');
    await chooseProjects(user, 'Acme', 'Selected projects');
    await user.click(screen.getByRole('checkbox', { name: 'API' }));
    await user.click(screen.getByRole('checkbox', { name: 'Website' }));
    await user.click(screen.getByRole('checkbox', { name: 'Website' }));
    await user.click(await findAuthorize());

    await waitFor(() => expect(window.location.href).toBe(callback));
    expect(sent).toEqual([
      {
        sessionID: 'request-123',
        session: {
          sessionID: 'request-123',
          clientID: 'test-client',
          allOrganizations: false,
          organizations: { data: [{ organizationID: 'globex-id' }] },
          apps: { data: [{ appID: 'api-id' }] },
        },
      },
      'approval',
    ]);
  });

  it('leaves out an organization that is set back to no access', async () => {
    const user = renderPage();

    await user.click(await findRadio('Selected organizations'));
    await chooseProjects(user, 'Acme', 'All projects');
    await chooseProjects(user, 'Globex', 'All projects');
    await chooseProjects(user, 'Acme', 'No access');
    await user.click(await findAuthorize());

    await waitFor(() => expect(window.location.href).toBe(callback));
    expect(sent).toEqual([
      {
        sessionID: 'request-123',
        session: {
          sessionID: 'request-123',
          clientID: 'test-client',
          allOrganizations: false,
          organizations: { data: [{ organizationID: 'globex-id' }] },
        },
      },
      'approval',
    ]);
  });

  it('does not authorize the app until the choice is saved', async () => {
    const user = renderPage({ saveErrors: 1 });
    await user.click(await findRadio('All organizations'));
    await user.click(await findAuthorize());
    expect(
      await screen.findByText(/Your choice of projects could not be saved/),
    ).toBeInTheDocument();
    expect(sent).toEqual([everything]);

    await user.click(await findAuthorize());

    await waitFor(() => expect(window.location.href).toBe(callback));
    expect(sent).toEqual([everything, everything, 'approval']);
  });

  it('shows why the approval failed', async () => {
    const user = renderPage({
      approval: () =>
        HttpResponse.json({ message: 'Request expired' }, { status: 400 }),
    });
    await user.click(await findRadio('All organizations'));

    await user.click(await findAuthorize());

    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Request expired',
    );
    expect(window.location.href).not.toBe(callback);
  });

  it('saves nothing if the request was approved in another tab', async () => {
    const user = renderPage();
    await user.click(await findRadio('All organizations'));
    server.use(
      http.get('*/oauth2/login', () =>
        HttpResponse.json(
          { message: 'Authorization request already completed' },
          { status: 400 },
        ),
      ),
    );

    await user.click(await findAuthorize());

    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Authorization request already completed',
    );
    expect(sent).toEqual([]);
  });

  it('cannot be changed while it is being saved', async () => {
    const approval = Promise.withResolvers<Response>();
    const user = renderPage({ approval: () => approval.promise });
    await user.click(await findRadio('All organizations'));

    await user.click(await findAuthorize());

    expect(
      await screen.findByRole('button', { name: 'Authorizing...' }),
    ).toBeDisabled();
    expect(await findRadio('Selected organizations')).toBeDisabled();
    approval.resolve(HttpResponse.json({ redirectUri: callback }));
    await waitFor(() => expect(window.location.href).toBe(callback));
  });

  it('starts with the choice of an earlier connection', async () => {
    renderPage({
      access: {
        data: {
          organizations,
          mcpSessions: [
            {
              allOrganizations: false,
              organizations: [{ organizationID: 'globex-id' }],
              apps: [{ appID: 'api-id' }],
            },
          ],
        },
      },
    });

    expect(await findRadio('Selected organizations')).toBeChecked();
    expect(loaded).toEqual({
      clientID: 'test-client',
      userID: mockSession.user?.id,
    });
    expect(
      screen.getByRole('combobox', { name: 'Projects of Globex' }),
    ).toHaveTextContent('All projects');
    expect(
      screen.getByRole('combobox', { name: 'Projects of Acme' }),
    ).toHaveTextContent('Selected projects');
    expect(screen.getByRole('checkbox', { name: 'API' })).toBeChecked();
    expect(screen.getByRole('checkbox', { name: 'Website' })).not.toBeChecked();
    expect(
      screen.getByText(/That connection does not change/),
    ).toBeInTheDocument();
  });

  it.each([
    { name: 'without GraphQL', scopes: ['openid', 'profile'] },
    { name: 'with full access', scopes: ['graphql'] },
  ])('does not ask for projects $name', async ({ scopes }) => {
    const user = renderPage({ scopes });
    const authorize = await findAuthorize();
    expect(screen.queryByRole('radiogroup')).not.toBeInTheDocument();

    await user.click(authorize);

    await waitFor(() => expect(window.location.href).toBe(callback));
    expect(sent).toEqual(['approval']);
  });

  it('explains that there are no organizations', async () => {
    const user = renderPage({
      access: { data: { organizations: [], mcpSessions: [] } },
    });

    await user.click(await findRadio('Selected organizations'));

    expect(
      await screen.findByText('No organizations found.'),
    ).toBeInTheDocument();
  });

  it('loads the projects again after an error', async () => {
    const user = renderPage({
      access: { errors: [{ message: 'unavailable' }] },
    });
    expect(
      await screen.findByText('Your projects could not be loaded.'),
    ).toBeInTheDocument();
    expect(await findAuthorize()).toBeDisabled();
    server.use(
      nhostGraphQLLink.query('getMcpAccess', () =>
        HttpResponse.json({ data: noChoice }),
      ),
    );

    await user.click(screen.getByRole('button', { name: 'Try again' }));

    expect(await findRadio('All organizations')).toBeInTheDocument();
    expect(await findAuthorize()).toBeEnabled();
  });
});

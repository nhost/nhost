import { HttpResponse, http } from 'msw';
import { setupServer } from 'msw/node';
import { useRouter } from 'next/router';
import OAuth2AuthorizePage from '@/pages/oauth2/authorize';
import { mockMatchMediaValue, mockRouter } from '@/tests/mocks';
import tokenQuery from '@/tests/msw/mocks/rest/tokenQuery';
import {
  queryClient,
  render,
  screen,
  TestUserEvent,
  waitFor,
} from '@/tests/testUtils';

vi.mock('next/router', () => ({ useRouter: vi.fn() }));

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

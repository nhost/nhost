import { HttpResponse } from 'msw';
import { setupServer } from 'msw/node';
import nhostGraphQLLink from '@/tests/msw/mocks/graphql/nhostGraphQLLink';
import { render, screen } from '@/tests/testUtils';
import SecurityKeyList from './SecurityKeyList';

const unnamedKeyId = '1b7e6c52-0f3a-4d2b-9a41-6c8e2f0d5a17';

const server = setupServer(
  nhostGraphQLLink.query('securityKeys', () =>
    HttpResponse.json({
      data: {
        authUserSecurityKeys: [
          { id: '4a9d1c3e-8b2f-4e6a-b5d7-0c1f2e3a4b5c', nickname: 'My laptop' },
          { id: unnamedKeyId, nickname: null },
        ],
      },
    }),
  ),
);

describe('SecurityKeyList', () => {
  beforeAll(() => server.listen({ onUnhandledRequest: 'error' }));
  afterEach(() => server.resetHandlers());
  afterAll(() => server.close());

  it('names each delete button after the passkey shown in its row', async () => {
    render(<SecurityKeyList />);

    expect(
      await screen.findByRole('button', { name: 'Delete My laptop' }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole('button', { name: `Delete ${unnamedKeyId}` }),
    ).toBeInTheDocument();
  });
});

import { HttpResponse } from 'msw';
import { setupServer } from 'msw/node';
import nhostGraphQLLink from '@/tests/msw/mocks/graphql/nhostGraphQLLink';
import { render, screen, TestUserEvent, waitFor } from '@/tests/testUtils';
import PATSettings from './PATSettings';

const server = setupServer(
  nhostGraphQLLink.query('GetPersonalAccessTokens', () =>
    HttpResponse.json({ data: { personalAccessTokens: [] } }),
  ),
);

describe('PATSettings', () => {
  beforeAll(() => server.listen({ onUnhandledRequest: 'error' }));
  afterEach(() => server.resetHandlers());
  afterAll(() => server.close());

  it('returns focus to the create button when the dialog closes', async () => {
    const user = new TestUserEvent();
    render(<PATSettings />);

    const createButton = await screen.findByRole('button', {
      name: 'Create personal access token',
    });
    await user.click(createButton);
    expect(await screen.findByRole('dialog')).toBeInTheDocument();

    await user.keyboard('{Escape}');

    await waitFor(() => {
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    });
    expect(createButton).toHaveFocus();
  });
});

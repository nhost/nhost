import UserSelect from '@/features/orgs/projects/graphql/common/components/UserSelect/UserSelect';
import {
  act,
  mockScrollIntoViewAndPointerCapture,
  render,
  screen,
  TestUserEvent,
  waitFor,
} from '@/tests/testUtils';

const USER_ID = '00000000-0000-0000-0000-000000000001';

const mocks = vi.hoisted(() => ({
  fetchAppUsers: vi.fn(),
  userApplicationClient: {},
}));

vi.mock('lodash.debounce', () => ({
  default: (callback: (...args: unknown[]) => unknown) => callback,
}));

vi.mock('@/features/orgs/hooks/useRemoteApplicationGQLClient', () => ({
  useRemoteApplicationGQLClient: () => mocks.userApplicationClient,
}));

vi.mock('@/generated/graphql', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/generated/graphql')>();

  return {
    ...actual,
    useRemoteAppGetUsersAndAuthRolesLazyQuery: () => [mocks.fetchAppUsers],
  };
});

mockScrollIntoViewAndPointerCapture();

const usersResponse = {
  data: {
    users: [
      {
        id: USER_ID,
        displayName: 'Tutorial User',
        roles: [{ role: 'user' }],
      },
    ],
    authRoles: [{ role: 'user' }],
  },
};

describe('UserSelect', () => {
  afterEach(() => {
    vi.clearAllMocks();
  });

  it('describes Admin as the admin secret without a user ID', async () => {
    mocks.fetchAppUsers.mockResolvedValue(usersResponse);
    const user = new TestUserEvent();

    render(<UserSelect onUserChange={vi.fn()} />);

    await user.click(screen.getByTestId('graphql-request-as-trigger'));

    expect(
      await screen.findByRole('option', { name: /Admin/ }),
    ).toHaveTextContent('Admin secret, no user ID');
  });

  it('finds a user by the email it shows', async () => {
    mocks.fetchAppUsers.mockResolvedValue({
      data: {
        users: [
          {
            id: USER_ID,
            displayName: 'Jane Doe',
            email: 'jane@example.com',
            roles: [{ role: 'user' }],
          },
        ],
        authRoles: [{ role: 'user' }],
      },
    });
    const user = new TestUserEvent();

    render(<UserSelect onUserChange={vi.fn()} />);

    await user.click(screen.getByTestId('graphql-request-as-trigger'));
    await user.type(screen.getByPlaceholderText('Search users...'), 'jane@');

    expect(
      await screen.findByRole('option', { name: /Jane Doe/ }),
    ).toHaveTextContent('jane@example.com');
    expect(mocks.fetchAppUsers).toHaveBeenLastCalledWith(
      expect.objectContaining({
        variables: expect.objectContaining({
          where: {
            _or: [
              { displayName: { _ilike: '%jane@%' } },
              { email: { _ilike: '%jane@%' } },
            ],
          },
        }),
      }),
    );
  });

  it('keeps the selected user when the user list is refreshed', async () => {
    let resolveRefetch: (response: typeof usersResponse) => void = () => {};
    const refetchResponse = new Promise<typeof usersResponse>((resolve) => {
      resolveRefetch = resolve;
    });

    mocks.fetchAppUsers
      .mockResolvedValueOnce(usersResponse)
      .mockReturnValueOnce(refetchResponse);

    const onUserChange = vi.fn();
    const user = new TestUserEvent();

    render(<UserSelect onUserChange={onUserChange} />);

    await waitFor(() => {
      expect(mocks.fetchAppUsers).toHaveBeenCalledTimes(1);
      expect(onUserChange).toHaveBeenCalledWith('', [
        'admin',
        'public',
        'anonymous',
        'user',
      ]);
    });

    await user.click(screen.getByTestId('graphql-request-as-trigger'));
    await user.click(screen.getByRole('option', { name: /Tutorial User/ }));

    expect(screen.getByTestId('graphql-request-as-trigger')).toHaveTextContent(
      'Tutorial User',
    );
    await waitFor(() => {
      expect(
        screen.queryByPlaceholderText('Search users...'),
      ).not.toBeInTheDocument();
    });

    expect(onUserChange).toHaveBeenLastCalledWith(USER_ID, ['user']);

    await waitFor(() => {
      expect(mocks.fetchAppUsers).toHaveBeenCalledTimes(2);
    });

    await act(async () => {
      resolveRefetch(usersResponse);
      await refetchResponse;
    });

    expect(onUserChange).toHaveBeenLastCalledWith(USER_ID, ['user']);
  });
});

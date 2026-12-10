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
        defaultRole: 'user',
        roles: [{ role: 'user' }],
      },
    ],
    authRoles: [{ role: 'user' }],
  },
};

function searchUser(id: string, displayName: string) {
  return { id, displayName, defaultRole: 'user', roles: [{ role: 'user' }] };
}

const jane = searchUser(USER_ID, 'Jane Doe');
const carol = searchUser('00000000-0000-0000-0000-000000000002', 'Carol Roe');
const bob = searchUser('00000000-0000-0000-0000-000000000003', 'Bob Smith');

// The users each search finds: Bob isn't among the first users the empty
// search loads.
const searchResults: Record<string, (typeof jane)[]> = {
  '%%': [jane, carol],
  '%jane%': [jane],
  '%bob%': [bob],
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
            defaultRole: 'user',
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

  it('finds other users by searching after a pick', async () => {
    mocks.fetchAppUsers.mockImplementation(
      async ({
        variables,
      }: {
        variables: { where: { _or: [{ displayName: { _ilike: string } }] } };
      }) => ({
        data: {
          users: searchResults[variables.where._or[0].displayName._ilike] ?? [],
          authRoles: [{ role: 'user' }],
        },
      }),
    );
    const onUserChange = vi.fn();
    const user = new TestUserEvent();

    render(<UserSelect onUserChange={onUserChange} />);

    await user.click(screen.getByTestId('graphql-request-as-trigger'));
    await user.type(screen.getByPlaceholderText('Search users...'), 'jane');
    await user.click(await screen.findByRole('option', { name: /Jane Doe/ }));

    expect(onUserChange).toHaveBeenLastCalledWith(USER_ID, ['user']);

    // Reopened with an empty search box, it lists every user again.
    await user.click(screen.getByTestId('graphql-request-as-trigger'));

    expect(
      await screen.findByRole('option', { name: /Carol Roe/ }),
    ).toBeInTheDocument();

    await user.type(screen.getByPlaceholderText('Search users...'), 'bob');

    expect(
      await screen.findByRole('option', { name: /Bob Smith/ }),
    ).toBeInTheDocument();
    expect(onUserChange).toHaveBeenLastCalledWith(USER_ID, ['user']);
  });

  it('keeps the selected user when a search refreshes the user list', async () => {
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

    await user.click(screen.getByTestId('graphql-request-as-trigger'));
    await user.type(screen.getByPlaceholderText('Search users...'), 'z');

    await waitFor(() => {
      expect(mocks.fetchAppUsers).toHaveBeenCalledTimes(2);
    });

    // The search finds nobody: the selected user drops out of the list.
    await act(async () => {
      resolveRefetch({
        data: { users: [], authRoles: usersResponse.data.authRoles },
      });
      await refetchResponse;
    });

    expect(screen.getByTestId('graphql-request-as-trigger')).toHaveTextContent(
      'Tutorial User',
    );
    expect(onUserChange).toHaveBeenLastCalledWith(USER_ID, ['user']);
  });
});

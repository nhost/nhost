import UserAndRoleSelect from '@/features/orgs/projects/graphql/common/components/UserAndRoleSelect/UserAndRoleSelect';
import {
  act,
  mockScrollIntoViewAndPointerCapture,
  render,
  screen,
  TestUserEvent,
  waitFor,
} from '@/tests/testUtils';

const USER_ID = '00000000-0000-0000-0000-000000000001';
const SECOND_USER_ID = '00000000-0000-0000-0000-000000000002';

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
        roles: [{ role: 'user' }, { role: 'editor' }],
      },
    ],
    authRoles: [{ role: 'user' }, { role: 'editor' }],
  },
};

const multipleUsersResponse = {
  data: {
    users: [
      {
        id: USER_ID,
        displayName: 'First User',
        defaultRole: 'user',
        roles: [{ role: 'user' }],
      },
      {
        id: SECOND_USER_ID,
        displayName: 'Second User',
        defaultRole: 'user',
        roles: [{ role: 'me' }, { role: 'user' }],
      },
    ],
    authRoles: [{ role: 'user' }, { role: 'me' }],
  },
};

describe('UserAndRoleSelect', () => {
  beforeEach(() => {
    mocks.fetchAppUsers.mockReset();
  });

  it('keeps a non-admin role when the Admin user roles are refreshed by search', async () => {
    let resolveRefetch: (response: typeof usersResponse) => void = () => {};
    const refetchResponse = new Promise<typeof usersResponse>((resolve) => {
      resolveRefetch = resolve;
    });

    mocks.fetchAppUsers
      .mockResolvedValueOnce(usersResponse)
      .mockReturnValueOnce(refetchResponse);

    const onSelectionChange = vi.fn();
    const user = new TestUserEvent();

    render(<UserAndRoleSelect onSelectionChange={onSelectionChange} />);

    await waitFor(() => {
      expect(mocks.fetchAppUsers).toHaveBeenCalledTimes(1);
      expect(onSelectionChange).toHaveBeenLastCalledWith({
        userId: '',
        role: 'admin',
      });
    });

    const trigger = screen.getByTestId('graphql-request-as-trigger');
    await user.click(screen.getByRole('combobox', { name: 'Role' }));
    await user.click(await screen.findByRole('option', { name: 'public' }));

    expect(screen.getByTestId('graphql-role-tag')).toHaveTextContent('public');

    await user.click(trigger);
    await user.type(screen.getByPlaceholderText('Search users...'), 't');

    await waitFor(() => {
      expect(mocks.fetchAppUsers).toHaveBeenCalledTimes(2);
    });

    await act(async () => {
      resolveRefetch(usersResponse);
      await refetchResponse;
    });

    expect(trigger).toHaveTextContent('Admin');
    expect(screen.getByTestId('graphql-role-tag')).toHaveTextContent('public');
    expect(onSelectionChange).toHaveBeenLastCalledWith({
      userId: '',
      role: 'public',
    });
  });

  it('keeps the role when a user search finds nobody', async () => {
    let resolveSearch: (response: typeof usersResponse) => void = () => {};
    const searchResponse = new Promise<typeof usersResponse>((resolve) => {
      resolveSearch = resolve;
    });

    mocks.fetchAppUsers
      .mockResolvedValueOnce(usersResponse)
      .mockReturnValueOnce(searchResponse);

    const onSelectionChange = vi.fn();
    const user = new TestUserEvent();

    render(<UserAndRoleSelect onSelectionChange={onSelectionChange} />);

    await waitFor(() => {
      expect(mocks.fetchAppUsers).toHaveBeenCalledTimes(1);
    });

    await user.click(screen.getByRole('combobox', { name: 'Role' }));
    await user.click(await screen.findByRole('option', { name: 'editor' }));

    expect(screen.getByTestId('graphql-role-tag')).toHaveTextContent('editor');

    await user.click(screen.getByTestId('graphql-request-as-trigger'));
    await user.type(screen.getByPlaceholderText('Search users...'), 'z');

    await waitFor(() => {
      expect(mocks.fetchAppUsers).toHaveBeenCalledTimes(2);
    });

    await act(async () => {
      resolveSearch({
        data: { users: [], authRoles: usersResponse.data.authRoles },
      });
      await searchResponse;
    });

    expect(screen.getByTestId('graphql-role-tag')).toHaveTextContent('editor');
    expect(onSelectionChange).toHaveBeenLastCalledWith({
      userId: '',
      role: 'editor',
    });
  });

  it("offers the project's roles for Admin when it has no users", async () => {
    mocks.fetchAppUsers.mockResolvedValue({
      data: { users: [], authRoles: [{ role: 'user' }] },
    });

    const user = new TestUserEvent();

    render(<UserAndRoleSelect onSelectionChange={vi.fn()} />);

    await waitFor(() => {
      expect(mocks.fetchAppUsers).toHaveBeenCalledTimes(1);
    });

    await user.click(screen.getByRole('combobox', { name: 'Role' }));

    expect(
      await screen.findByRole('option', { name: 'user' }),
    ).toBeInTheDocument();
  });

  it('resets the role to the first available role when the user changes', async () => {
    mocks.fetchAppUsers.mockResolvedValue(multipleUsersResponse);

    const onSelectionChange = vi.fn();
    const user = new TestUserEvent();

    render(<UserAndRoleSelect onSelectionChange={onSelectionChange} />);

    await waitFor(() => {
      expect(mocks.fetchAppUsers).toHaveBeenCalledTimes(1);
    });

    await user.click(screen.getByTestId('graphql-request-as-trigger'));
    await user.click(await screen.findByRole('option', { name: /First User/ }));

    expect(onSelectionChange).toHaveBeenLastCalledWith({
      userId: USER_ID,
      role: 'user',
    });

    await user.click(screen.getByTestId('graphql-request-as-trigger'));
    await user.click(
      await screen.findByRole('option', { name: /Second User/ }),
    );

    expect(screen.getByTestId('graphql-role-tag')).toHaveTextContent('me');
    expect(onSelectionChange).toHaveBeenLastCalledWith({
      userId: SECOND_USER_ID,
      role: 'me',
    });
  });

  it("offers a user's default role alongside their user roles", async () => {
    mocks.fetchAppUsers.mockResolvedValue({
      data: {
        users: [
          {
            id: USER_ID,
            displayName: 'Editor User',
            defaultRole: 'user',
            roles: [{ role: 'editor' }],
          },
        ],
        authRoles: [{ role: 'user' }, { role: 'editor' }],
      },
    });

    const user = new TestUserEvent();

    render(<UserAndRoleSelect onSelectionChange={vi.fn()} />);

    await user.click(screen.getByTestId('graphql-request-as-trigger'));
    await user.click(
      await screen.findByRole('option', { name: /Editor User/ }),
    );
    await user.click(screen.getByRole('combobox', { name: 'Role' }));

    expect(
      await screen.findByRole('option', { name: 'editor' }),
    ).toBeInTheDocument();
    expect(screen.getByRole('option', { name: 'user' })).toBeInTheDocument();
  });

  it('requests as a user without user roles with their default role', async () => {
    mocks.fetchAppUsers.mockResolvedValue({
      data: {
        users: [
          {
            id: USER_ID,
            displayName: 'First User',
            defaultRole: 'user',
            roles: [{ role: 'editor' }],
          },
          {
            id: SECOND_USER_ID,
            displayName: 'No Roles User',
            defaultRole: 'user',
            roles: [],
          },
        ],
        authRoles: [{ role: 'user' }, { role: 'editor' }],
      },
    });

    const onSelectionChange = vi.fn();
    const user = new TestUserEvent();

    render(<UserAndRoleSelect onSelectionChange={onSelectionChange} />);

    await user.click(screen.getByTestId('graphql-request-as-trigger'));
    await user.click(await screen.findByRole('option', { name: /First User/ }));

    expect(onSelectionChange).toHaveBeenLastCalledWith({
      userId: USER_ID,
      role: 'editor',
    });

    await user.click(screen.getByTestId('graphql-request-as-trigger'));
    await user.click(
      await screen.findByRole('option', { name: /No Roles User/ }),
    );

    expect(screen.getByTestId('graphql-request-as-trigger')).toHaveTextContent(
      'No Roles User',
    );
    expect(screen.getByTestId('graphql-role-tag')).toHaveTextContent('user');
    expect(onSelectionChange).toHaveBeenLastCalledWith({
      userId: SECOND_USER_ID,
      role: 'user',
    });
  });

  it('finds a role by searching, for projects with many roles', async () => {
    const manyRoles = Array.from({ length: 12 }, (_, i) => ({
      role: `role${i + 1}`,
    }));
    mocks.fetchAppUsers.mockResolvedValue({
      data: {
        users: [
          {
            id: USER_ID,
            displayName: 'Many Roles User',
            defaultRole: 'role1',
            roles: manyRoles,
          },
        ],
        authRoles: manyRoles,
      },
    });

    const user = new TestUserEvent();

    render(<UserAndRoleSelect onSelectionChange={vi.fn()} />);

    await waitFor(() => {
      expect(mocks.fetchAppUsers).toHaveBeenCalledTimes(1);
    });

    await user.click(screen.getByTestId('graphql-request-as-trigger'));
    await user.click(
      await screen.findByRole('option', { name: /Many Roles User/ }),
    );
    await user.click(screen.getByRole('combobox', { name: 'Role' }));
    await user.type(screen.getByPlaceholderText('Search roles...'), 'role12');

    expect(
      await screen.findByRole('option', { name: 'role12' }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole('option', { name: 'role5' }),
    ).not.toBeInTheDocument();
  });
});

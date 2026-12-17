import { renderRouter, screen } from 'expo-router/testing-library';
import { SettingsSection } from '@/components/Setting';
import type { listPasskeys } from '@/screens/auth/passkey/manage/actions';
import PasskeysSetting from '@/screens/auth/passkey/manage/PasskeysSetting';

const mockListPasskeys = jest.fn<ReturnType<typeof listPasskeys>, []>();

jest.mock('@/screens/auth/passkey/manage/actions', () => ({
  listPasskeys: () => mockListPasskeys(),
}));

const open = () =>
  renderRouter(
    {
      account: () => (
        <SettingsSection>
          <PasskeysSetting />
        </SettingsSection>
      ),
    },
    { initialUrl: '/account' },
  );

beforeEach(() => {
  mockListPasskeys.mockReset();
});

describe('passkeys setting', () => {
  // Before the list arrives the row offers neither "None" nor "Add", which
  // would be wrong for an account that has passkeys.
  it('says it is loading until the list arrives', async () => {
    mockListPasskeys.mockReturnValueOnce(new Promise(() => undefined));

    await open();

    expect(screen.getAllByText('Loading…')[0]).toBeOnTheScreen();
    expect(screen.queryByText('None')).toBeNull();
    expect(screen.queryByHintText('Add')).toBeNull();
  });

  it('shows the names of the passkeys it loaded', async () => {
    mockListPasskeys.mockResolvedValueOnce({
      keys: [
        { id: 'k1', credentialId: 'c1', nickname: 'laptop' },
        { id: 'k2', credentialId: 'c2', nickname: null },
      ],
    });

    await open();

    expect(screen.getByText('laptop, Passkey 2')).toBeOnTheScreen();
    expect(screen.getByHintText('Manage')).toBeOnTheScreen();
  });

  // A list that failed to load is no more known than one still loading.
  it('does not offer to add one when the list failed to load', async () => {
    mockListPasskeys.mockResolvedValueOnce({ error: 'Could not reach auth.' });

    await open();

    expect(screen.getByText('Could not load')).toBeOnTheScreen();
    expect(screen.queryByHintText('Add')).toBeNull();
    expect(screen.getByHintText('Manage')).toBeOnTheScreen();
  });

  it('offers to add one when there are none', async () => {
    mockListPasskeys.mockResolvedValueOnce({ keys: [] });

    await open();

    expect(screen.getByText('None')).toBeOnTheScreen();
    expect(screen.getByHintText('Add')).toBeOnTheScreen();
  });
});

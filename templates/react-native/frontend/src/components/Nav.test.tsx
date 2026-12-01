import type { StoredSession } from '@nhost/nhost-js/session';
import { router } from 'expo-router';
import { fireEvent, renderRouter, screen } from 'expo-router/testing-library';
import { NavHome, NavUser, navOptions } from '@/components/Nav';

const mockSession = { current: null as Pick<StoredSession, 'user'> | null };

jest.mock('@/lib/nhost/AuthProvider', () => ({
  useSession: () => mockSession.current,
}));

// A made-up method, so this test names no real one's screens.
jest.mock('@/screens/signin/methods', () => ({
  methods: [{ signedOutPaths: ['/auth/method/finish'] }],
}));

function Screen() {
  return (
    <>
      <NavHome />
      <NavUser />
    </>
  );
}

const routes = {
  index: Screen,
  'signin/index': Screen,
  'account/index': Screen,
  'auth/method/finish/index': Screen,
};

const signedIn = (displayName: string) => {
  mockSession.current = {
    user: { displayName } as StoredSession['user'],
  };
};

beforeEach(() => {
  mockSession.current = null;
});

describe('navOptions', () => {
  const options = (name: string, signedIn: boolean) =>
    navOptions({ route: { name } }, signedIn);

  it('keeps the way back, or puts home where there is nothing to go back to', () => {
    const { headerLeft, headerBackVisible } = options('index', false);
    const left = (canGoBack: boolean) =>
      headerLeft?.({ canGoBack, tintColor: undefined, label: undefined });

    expect(headerBackVisible).toBe(true);
    expect(left(true)).toBeNull();
    expect(left(false)).not.toBeNull();
  });

  // iOS draws a button's background around an empty end too.
  it('shows the account only when there is one, and not on its own screen', () => {
    expect(options('index', true).headerRight).toEqual(expect.any(Function));
    expect(options('index', false).headerRight).toBeUndefined();
    expect(options('account', true).headerRight).toBeUndefined();
    expect(options('auth', true).headerRight).toBeUndefined();
  });
});

describe('NavHome', () => {
  it('goes home in place of the screen it is on', async () => {
    await renderRouter(routes, { initialUrl: '/signin' });

    await fireEvent.press(screen.getByRole('link', { name: 'Nhost' }));

    expect(screen).toHavePathname('/');
    expect(router.canGoBack()).toBe(false);
  });
});

describe('NavUser', () => {
  it('shows nothing to a signed-out visitor', async () => {
    await renderRouter(routes);

    expect(screen.queryByRole('link', { name: 'Your account' })).toBeNull();
  });

  it('links a signed-in visitor to their account by their initial', async () => {
    signedIn('ada');
    await renderRouter(routes);

    const account = screen.getByRole('link', { name: 'Your account' });
    expect(account).toHaveTextContent('A');

    await fireEvent.press(account);

    expect(screen).toHavePathname('/account');
    expect(screen.queryByRole('link', { name: 'Your account' })).toBeNull();
  });

  // A reset link signs the visitor in only so the new password can be saved;
  // until then the header should not say they are signed in.
  it('looks signed out on a method screen that asks for it', async () => {
    signedIn('Ada');
    await renderRouter(routes, { initialUrl: '/auth/method/finish' });

    expect(screen.queryByRole('link', { name: 'Your account' })).toBeNull();
  });

  it('shows a dot for an account without a display name', async () => {
    signedIn(' ');
    await renderRouter(routes);

    expect(
      screen.getByRole('link', { name: 'Your account' }),
    ).toHaveTextContent('·');
  });
});

import { Link, usePathname } from 'expo-router';
import type { NativeStackNavigationOptions } from 'expo-router/native-stack';
import { Platform, Pressable, StyleSheet, Text } from 'react-native';
import NavAccount from '@/components/NavAccount';
import NhostLogo from '@/components/NhostLogo';
import UserAvatar from '@/components/UserAvatar';
import { useSession } from '@/lib/nhost/AuthProvider';
import { methods } from '@/screens/signin/methods';
import { colors, fontSize } from '@/theme';

const signedOutPaths = methods.flatMap((method) => method.signedOutPaths ?? []);

/**
 * The header's left end on a screen with nothing to go back to: the way home,
 * in place of the screen it is on.
 */
export function NavHome() {
  return (
    <Link href="/" replace asChild>
      <Pressable role="link" hitSlop={8} style={styles.home}>
        <NhostLogo size={22} />
        <Text style={styles.brand}>Nhost</Text>
      </Pressable>
    </Link>
  );
}

/** The header's right end: the account, while there is a session. */
export function NavUser() {
  const user = useSession()?.user;
  const pathname = usePathname();

  if (pathname === '/account') {
    return null;
  }

  return (
    <NavAccount
      signedOutPaths={signedOutPaths}
      signedIn={
        user ? (
          <Link href="/account" asChild>
            <Pressable role="link" aria-label="Your account" hitSlop={8}>
              <UserAvatar
                avatarUrl={user.avatarUrl}
                displayName={user.displayName}
                width={64}
                size={34}
              />
            </Pressable>
          </Link>
        ) : null
      }
      signedOut={null}
    />
  );
}

// Screens that leave the account out of the header: the account itself, and
// the sign-in screens, which a signed-in visitor only sees mid-reset.
const withoutAccount = new Set(['account', 'auth', 'signin/index']);

/**
 * Every screen's native header: the platform's way back, or home where there
 * is nothing to go back to, and the account. Titles are in the screens. Each
 * end is left out rather than left empty, since iOS draws a button's
 * background for it either way.
 */
export function navOptions(
  { route }: { route: { name: string } },
  signedIn: boolean,
): NativeStackNavigationOptions {
  return {
    title: '',
    headerBackButtonDisplayMode: 'minimal',
    headerShadowVisible: false,
    headerStyle: { backgroundColor: colors.background },
    headerTintColor: colors.foreground,
    // The stack says whether there is a way back; the back button stays
    // beside a left end that is empty.
    headerBackVisible: true,
    headerLeft: ({ canGoBack }) => (canGoBack ? null : <NavHome />),
    headerRight:
      signedIn && !withoutAccount.has(route.name)
        ? () => <NavUser />
        : undefined,
    contentStyle: { backgroundColor: colors.background },
  };
}

const styles = StyleSheet.create({
  home: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 8,
    // iOS 26 draws a glass pill around a header item, as tight as its
    // content; Android draws none.
    ...Platform.select({ ios: { paddingHorizontal: 12 } }),
  },
  brand: {
    color: colors.foreground,
    fontSize: fontSize.body,
    fontWeight: '600',
  },
});

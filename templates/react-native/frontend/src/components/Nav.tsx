import { Link } from 'expo-router';
import type {
  NativeStackHeaderItem,
  NativeStackNavigationOptions,
} from 'expo-router/native-stack';
import type { ReactElement } from 'react';
import { Platform, Pressable, StyleSheet, Text, View } from 'react-native';
import NavAccount from '@/components/NavAccount';
import NhostLogo from '@/components/NhostLogo';
import UserAvatar from '@/components/UserAvatar';
import { useSession } from '@/lib/nhost/AuthProvider';
import { methods } from '@/screens/signin/methods';
import { colors, fontSize } from '@/theme';

const signedOutPaths = methods.flatMap((method) => method.signedOutPaths ?? []);

function Mark() {
  return (
    <>
      <NhostLogo size={22} />
      {/* The header keeps its height, and iOS's own titles there don't grow
          with the text size at all. */}
      <Text maxFontSizeMultiplier={1.5} style={styles.brand}>
        Nhost
      </Text>
    </>
  );
}

/**
 * The header's left end on a screen with nothing to go back to: the way home,
 * in place of the screen it is on. Home shows the mark alone.
 */
export function NavHome({ isHome = false }: { isHome?: boolean }) {
  if (isHome) {
    return (
      <View style={styles.home}>
        <Mark />
      </View>
    );
  }

  return (
    <Link href="/" replace asChild>
      <Pressable role="link" hitSlop={8} style={styles.home}>
        <Mark />
      </Pressable>
    </Link>
  );
}

/**
 * The header's right end: the account, while there is a session. Which screens
 * leave it out is `navOptions`'s call, made per screen: a header stays mounted
 * under the screens opened over it, and one reading the current path would
 * hide its avatar until the way back had finished.
 */
export function NavUser() {
  const user = useSession()?.user;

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

// iOS 26 puts a glass pill behind every header button; the mark and the
// avatar are not buttons of that kind, so they go without one.
const withoutPill = (element: ReactElement): NativeStackHeaderItem => ({
  type: 'custom',
  element,
  hidesSharedBackground: true,
});

/**
 * Every screen's native header: the platform's way back, or home where there
 * is nothing to go back to, and the account. Titles are in the screens.
 */
export function navOptions(
  { route }: { route: { name: string } },
  signedIn: boolean,
): NativeStackNavigationOptions {
  const home = <NavHome isHome={route.name === 'index'} />;
  const showAccount = signedIn && !withoutAccount.has(route.name);

  return {
    title: '',
    headerBackButtonDisplayMode: 'minimal',
    headerShadowVisible: false,
    headerStyle: { backgroundColor: colors.background },
    headerTintColor: colors.foreground,
    // The stack says whether there is a way back; the back button stays
    // beside a left end that is empty.
    headerBackVisible: true,
    ...(Platform.OS === 'ios'
      ? {
          // Header items, the only way to leave out iOS's pill; they take the
          // place of `headerLeft` and `headerRight` there.
          unstable_headerLeftItems: ({ canGoBack }) =>
            canGoBack ? [] : [withoutPill(home)],
          unstable_headerRightItems: () =>
            showAccount ? [withoutPill(<NavUser />)] : [],
        }
      : {
          headerLeft: ({ canGoBack }) => (canGoBack ? null : home),
          headerRight: showAccount ? () => <NavUser /> : undefined,
        }),
    contentStyle: { backgroundColor: colors.background },
  };
}

const styles = StyleSheet.create({
  home: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 8,
  },
  brand: {
    color: colors.foreground,
    fontSize: fontSize.body,
    fontWeight: '600',
  },
});

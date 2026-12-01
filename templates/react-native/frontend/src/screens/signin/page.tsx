import { Link, useLocalSearchParams } from 'expo-router';
import { StyleSheet, Text, View } from 'react-native';
import Chevron from '@/components/Chevron';
import LastUsedBadge from '@/components/LastUsedBadge';
import ListRow from '@/components/ListRow';
import ScreenTitle from '@/components/ScreenTitle';
import type { SearchParam } from '@/lib/utils';
import { signInDestination } from '@/screens/signin/destination';
import { type Intent, signInIntent } from '@/screens/signin/intent';
import { lastUsedSignIn } from '@/screens/signin/lastUsed';
import { buttons, methods } from '@/screens/signin/methods';
import { signInQuery } from '@/screens/signin/query';
import { colors, fontSize, radius } from '@/theme';

// What the screen says depends on why the visitor is here.
const copy: Record<
  Intent,
  {
    title: string;
    description: string;
    switchTo: { intent: Intent; prompt: string; label: string };
  }
> = {
  'sign-up': {
    title: 'Create an account',
    description: 'Choose how you want to sign up.',
    switchTo: {
      intent: 'sign-in',
      prompt: 'Already have an account?',
      label: 'Sign in',
    },
  },
  'sign-in': {
    title: 'Sign in',
    description: 'Choose how you want to sign in.',
    switchTo: {
      intent: 'sign-up',
      prompt: 'New here?',
      label: 'Create an account',
    },
  },
};

/** Lists the ways to sign in. */
export default function SignIn() {
  const params = useLocalSearchParams<{
    next?: SearchParam;
    intent?: SearchParam;
  }>();
  const destination = signInDestination(params.next);
  const chosen = signInIntent(params.intent);
  const query = signInQuery(destination, chosen);
  const { switchTo } = copy[chosen];
  const lastUsed = lastUsedSignIn();

  return (
    <View>
      <ScreenTitle
        title={copy[chosen].title}
        description={copy[chosen].description}
      />

      {methods.length > 0 ? (
        <View style={styles.list}>
          {methods.map((method, index) => (
            <Link key={method.href} href={`${method.href}${query}`} asChild>
              <ListRow role="link" style={index > 0 && styles.line}>
                <View style={styles.methodText}>
                  <View style={styles.methodTitleLine}>
                    <Text style={styles.methodTitle}>{method.title}</Text>
                    {method.href === lastUsed ? <LastUsedBadge /> : null}
                  </View>
                  <Text style={styles.methodDescription}>
                    {method.description}
                  </Text>
                </View>
                <Chevron />
              </ListRow>
            </Link>
          ))}
        </View>
      ) : null}

      {buttons.length > 0 ? (
        <>
          {/* Set apart from the list: these leave for the provider straight
              away, where a row opens a screen of the app's. */}
          {methods.length > 0 ? (
            <View style={styles.divider}>
              <View style={styles.rule} />
              <Text style={styles.or}>or</Text>
              <View style={styles.rule} />
            </View>
          ) : null}
          <View style={styles.buttons}>
            {buttons.map((Buttons) => (
              <Buttons
                key={Buttons.name}
                destination={destination}
                lastUsed={lastUsed}
              />
            ))}
          </View>
        </>
      ) : null}

      {/* A clear gap, not a nudge: this is the way out of the list, not
          another item in it. */}
      <Text style={styles.switch}>
        {`${switchTo.prompt} `}
        <Link
          href={`/signin${signInQuery(destination, switchTo.intent)}`}
          asChild
        >
          <Text role="link" style={styles.switchLink}>
            {switchTo.label}
          </Text>
        </Link>
      </Text>
    </View>
  );
}

const styles = StyleSheet.create({
  list: {
    overflow: 'hidden',
    borderRadius: radius.lg,
    borderWidth: StyleSheet.hairlineWidth,
    borderColor: colors.border,
    backgroundColor: colors.card,
  },
  line: {
    borderTopWidth: StyleSheet.hairlineWidth,
    borderTopColor: colors.border,
  },
  methodText: {
    flex: 1,
    gap: 2,
  },
  methodTitleLine: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 8,
  },
  methodTitle: {
    color: colors.foreground,
    fontSize: fontSize.body,
    fontWeight: '600',
  },
  methodDescription: {
    color: colors.mutedForeground,
    fontSize: fontSize.subhead,
  },
  divider: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 12,
    paddingVertical: 20,
  },
  rule: {
    flex: 1,
    height: StyleSheet.hairlineWidth,
    backgroundColor: colors.border,
  },
  or: {
    color: colors.mutedForeground,
    fontSize: fontSize.footnote,
  },
  buttons: {
    gap: 12,
  },
  switch: {
    paddingTop: 32,
    color: colors.mutedForeground,
    fontSize: fontSize.body,
    lineHeight: 24,
    textAlign: 'center',
  },
  switchLink: {
    color: colors.foreground,
    fontWeight: '600',
  },
});

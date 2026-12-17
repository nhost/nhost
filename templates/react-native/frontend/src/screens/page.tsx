import { Link } from 'expo-router';
import type { ReactNode } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import Code from '@/components/Code';
import Footer from '@/components/Footer';
import SignOutLink from '@/components/SignOutLink';
import StackTitle from '@/components/StackTitle';
import { Button } from '@/components/ui/button';
import { useSession } from '@/lib/nhost/AuthProvider';
import { DEFAULT_DESTINATION } from '@/screens/signin/destination';
import { signInQuery } from '@/screens/signin/query';
import { colors, fontSize } from '@/theme';

const signUpLink = `/signin${signInQuery(DEFAULT_DESTINATION, 'sign-up')}`;
const signInLink = `/signin${signInQuery(DEFAULT_DESTINATION, 'sign-in')}`;

function Step({
  n,
  title,
  children,
}: {
  n: number;
  title: string;
  children: ReactNode;
}) {
  return (
    <View style={styles.step}>
      <View style={styles.number}>
        {/* As large as the disc holds. */}
        <Text maxFontSizeMultiplier={1.5} style={styles.numberText}>
          {n}
        </Text>
      </View>
      <View style={styles.stepBody}>
        <Text role="heading" style={styles.stepTitle}>
          {title}
        </Text>
        {children}
      </View>
    </View>
  );
}

/**
 * The starter's home screen: what this is and what to try first, with the way
 * in at the foot of the screen, under the thumb.
 */
export default function Home() {
  const user = useSession()?.user;

  return (
    <View style={styles.page}>
      <View style={styles.top}>
        <View style={styles.header}>
          <StackTitle />
          <Text style={styles.tagline}>
            An auth starter for iOS and Android.
          </Text>
        </View>

        <View style={styles.section}>
          <Text role="heading" style={styles.sectionTitle}>
            Get started
          </Text>
          <View style={styles.steps}>
            <Step n={1} title="Create an account">
              <Text style={styles.text}>
                {user
                  ? `Done: you are signed in as ${user.email ?? user.id}.`
                  : 'Sign up with any of the ways the sign-in screen offers.'}
              </Text>
            </Step>

            <Step n={2} title="Explore your account">
              {/* The link is whichever half the visitor can do now: signed in,
                  signing out; signed out, the sign-in screen, which a session
                  would only send on to the account. */}
              {user ? (
                <Text style={styles.text}>
                  Edit your profile and how you sign in, then{' '}
                  <SignOutLink>sign out</SignOutLink> and try another way in.
                </Text>
              ) : (
                <Text style={styles.text}>
                  Edit your profile and how you sign in, then sign out and try{' '}
                  <Link href={signInLink} asChild>
                    <Text role="link" style={styles.link}>
                      another way in
                    </Text>
                  </Link>
                  .
                </Text>
              )}
            </Step>

            <Step n={3} title="Make it yours">
              <Text style={styles.text}>
                Edit <Code>src/screens/page.tsx</Code>. Sign-in methods live in{' '}
                <Code>src/screens/auth/</Code>.
              </Text>
            </Step>
          </View>
        </View>
      </View>

      <View style={styles.actions}>
        {user ? (
          <Link href="/account" asChild>
            <Button title="Go to your account" role="link" />
          </Link>
        ) : (
          <>
            <Link href={signUpLink} asChild>
              <Button title="Sign up" role="link" />
            </Link>
            <Link href={signInLink} asChild>
              <Button title="Sign in" variant="secondary" role="link" />
            </Link>
          </>
        )}
        <Footer />
      </View>
    </View>
  );
}

const styles = StyleSheet.create({
  page: {
    flexGrow: 1,
    justifyContent: 'space-between',
    gap: 40,
  },
  top: {
    gap: 40,
    paddingTop: 16,
  },
  header: {
    alignItems: 'center',
    gap: 12,
  },
  tagline: {
    color: colors.mutedForeground,
    fontSize: fontSize.body,
    textAlign: 'center',
  },
  section: {
    gap: 20,
  },
  sectionTitle: {
    color: colors.mutedForeground,
    fontSize: fontSize.footnote,
    fontWeight: '600',
    letterSpacing: 0.5,
    textTransform: 'uppercase',
  },
  steps: {
    gap: 24,
  },
  step: {
    flexDirection: 'row',
    gap: 16,
  },
  number: {
    width: 32,
    height: 32,
    alignItems: 'center',
    justifyContent: 'center',
    borderRadius: 16,
    backgroundColor: colors.secondary,
  },
  numberText: {
    color: colors.foreground,
    fontSize: fontSize.subhead,
    fontWeight: '600',
  },
  stepBody: {
    flex: 1,
    gap: 4,
    paddingTop: 4,
  },
  stepTitle: {
    color: colors.foreground,
    fontSize: fontSize.body,
    fontWeight: '600',
  },
  text: {
    color: colors.mutedForeground,
    fontSize: fontSize.subhead,
    lineHeight: 21,
  },
  link: {
    color: colors.foreground,
    textDecorationLine: 'underline',
  },
  actions: {
    gap: 12,
  },
});

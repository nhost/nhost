import { useLocalSearchParams } from 'expo-router';
import { StyleSheet, View } from 'react-native';
import ScreenTitle from '@/components/ScreenTitle';
import type { SearchParam } from '@/lib/utils';
import PasswordForm from '@/screens/auth/password/PasswordForm';
import { signInDestination } from '@/screens/signin/destination';
import { signInIntent } from '@/screens/signin/intent';
import OtherWaysLink from '@/screens/signin/OtherWaysLink';
import { signInQuery } from '@/screens/signin/query';

export default function Password() {
  const params = useLocalSearchParams<{
    next?: SearchParam;
    intent?: SearchParam;
  }>();
  const destination = signInDestination(params.next);
  const chosen = signInIntent(params.intent);
  const query = signInQuery(destination, chosen);

  return (
    <View>
      <ScreenTitle
        title="Email and password"
        description="Sign in, or sign up and confirm your address by email."
      />
      <View style={styles.content}>
        <PasswordForm next={destination} intent={chosen} />
        <OtherWaysLink query={query} />
      </View>
    </View>
  );
}

const styles = StyleSheet.create({
  content: {
    gap: 24,
  },
});

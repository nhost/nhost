import { useLocalSearchParams } from 'expo-router';
import { StyleSheet, View } from 'react-native';
import ScreenTitle from '@/components/ScreenTitle';
import type { SearchParam } from '@/lib/utils';
import { signInDestination } from '@/screens/signin/destination';
import { signInIntent } from '@/screens/signin/intent';
import OtherWaysLink from '@/screens/signin/OtherWaysLink';
import { signInQuery } from '@/screens/signin/query';
import OtpForm from './OtpForm';

export default function OtpSignIn() {
  const params = useLocalSearchParams<{
    next?: SearchParam;
    intent?: SearchParam;
  }>();
  const destination = signInDestination(params.next);
  const query = signInQuery(destination, signInIntent(params.intent));

  return (
    <View>
      <ScreenTitle
        title="Email code"
        description="We email you a one-time code and you type it in here."
      />
      <View style={styles.content}>
        <OtpForm next={destination} />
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

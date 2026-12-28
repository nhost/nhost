import { useLocalSearchParams } from 'expo-router';
import { StyleSheet, View } from 'react-native';
import ScreenTitle from '@/components/ScreenTitle';
import type { SearchParam } from '@/lib/utils';
import { signInDestination } from '@/screens/signin/destination';
import { signInIntent } from '@/screens/signin/intent';
import OtherWaysLink from '@/screens/signin/OtherWaysLink';
import { signInQuery } from '@/screens/signin/query';
import MagicLinkForm from './MagicLinkForm';

/** Magic link sign-in. */
export default function MagicLink() {
  const params = useLocalSearchParams<{
    next?: SearchParam;
    intent?: SearchParam;
  }>();
  const destination = signInDestination(params.next);
  const query = signInQuery(destination, signInIntent(params.intent));

  return (
    <View>
      <ScreenTitle
        title="Magic link"
        description="Enter your email and we will send you a link that signs you in."
      />
      <View style={styles.content}>
        <MagicLinkForm next={destination} />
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

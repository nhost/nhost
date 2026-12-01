import { Link } from 'expo-router';
import { View } from 'react-native';
import ScreenTitle from '@/components/ScreenTitle';
import { Button } from '@/components/ui/button';

/** What any path without a screen shows. */
export default function NotFound() {
  return (
    <View>
      <ScreenTitle title="404" description="This page could not be found." />
      <Link href="/" replace asChild>
        <Button title="Go home" variant="secondary" role="link" />
      </Link>
    </View>
  );
}

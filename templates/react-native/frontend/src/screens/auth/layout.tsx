import { Stack } from 'expo-router';
import { screenLayout } from '@/components/ScreenLayout';
import { colors } from '@/theme';

/**
 * Every method's screens, in a stack of their own under the root's header.
 * The root stack leaves this one bare, so its `screenLayout` frames and guards
 * each screen.
 */
export default function AuthLayout() {
  return (
    <Stack
      screenOptions={{
        headerShown: false,
        contentStyle: { backgroundColor: colors.background },
      }}
      screenLayout={screenLayout}
    />
  );
}

import { Link } from 'expo-router';
import { View } from 'react-native';
import ScreenTitle from '@/components/ScreenTitle';
import { Button } from '@/components/ui/button';
import { passwordSignIn } from '@/screens/auth/password/passwordSignIn';

export default function PasswordChanged() {
  return (
    <View>
      <ScreenTitle
        title="Password changed"
        description="Changing it signed you out everywhere, this device included. Sign in again with the new password."
      />
      <Link href={passwordSignIn} asChild>
        <Button title="Sign in" role="link" />
      </Link>
    </View>
  );
}

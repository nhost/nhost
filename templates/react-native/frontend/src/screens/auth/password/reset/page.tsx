import { Link } from 'expo-router';
import { View } from 'react-native';
import ScreenTitle from '@/components/ScreenTitle';
import { Button } from '@/components/ui/button';
import { useSession } from '@/lib/nhost/AuthProvider';
import { passwordSignIn } from '@/screens/auth/password/passwordSignIn';
import ResetPasswordForm from '@/screens/auth/password/reset/ResetPasswordForm';

// The reset email's link goes through the auth service, which sends the user
// back here with a code `consumeLink` trades only for a signed-out visitor.
export default function ResetPassword() {
  const session = useSession();

  if (!session) {
    return (
      <View>
        <ScreenTitle
          title="This link no longer works"
          description="It has expired or was already used. Request another one and open it on this device."
        />
        <Link href={passwordSignIn} asChild>
          <Button title="Request a new link" role="link" />
        </Link>
      </View>
    );
  }

  return (
    <View>
      <ScreenTitle
        title="Choose a new password"
        description={`You are signed in as ${session.user?.email ?? 'this account'}. Choose a new password for this account.`}
      />
      <ResetPasswordForm />
    </View>
  );
}

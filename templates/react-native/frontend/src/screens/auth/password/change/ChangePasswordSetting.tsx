import type { User } from '@nhost/nhost-js/auth';
import { DialogSetting } from '@/components/Setting';
import ChangePasswordForm from '@/screens/auth/password/change/ChangePasswordForm';

// The value is a mask, not a fact: the auth service never says whether an
// account has a password, and one made by magic link has none until it is set
// here.
export default function ChangePasswordSetting({ user }: { user: User }) {
  const staysSignedIn = Boolean(user.email);

  return (
    <DialogSetting
      label="Password"
      value="••••••••"
      // Read out, the mask is just eight bullets.
      valueLabel=""
      action="Change"
      title="Change password"
      description={
        staysSignedIn
          ? "Your other devices will be signed out. You'll stay signed in here."
          : "You'll be signed out everywhere, this device included."
      }
    >
      <ChangePasswordForm needsCode={user.activeMfaType === 'totp'} />
    </DialogSetting>
  );
}

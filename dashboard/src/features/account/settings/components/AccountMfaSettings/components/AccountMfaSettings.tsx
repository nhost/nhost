import { ShieldCheck } from 'lucide-react';
import useMfaEnabled from '@/features/account/settings/components/AccountMfaSettings/hooks/useMfaEnabled';
import { AccountSettingsTile } from '@/features/account/settings/components/AccountSettingsTile';
import DisableMfaButton from './DisableMfaButton/DisableMfaButton';
import EnableMfaButton from './EnableMfaButton/EnableMfaButton';

function AccountMfaSettings() {
  const { isMfaEnabled } = useMfaEnabled();

  return (
    <AccountSettingsTile
      icon={<ShieldCheck className="h-5 w-5" aria-hidden="true" />}
      title="Multi-factor authentication"
      active={isMfaEnabled}
      status={isMfaEnabled ? 'On' : 'Off'}
      description="Add a second step when you sign in, using a code from an authenticator app."
      action={isMfaEnabled ? <DisableMfaButton /> : <EnableMfaButton />}
    />
  );
}

export default AccountMfaSettings;

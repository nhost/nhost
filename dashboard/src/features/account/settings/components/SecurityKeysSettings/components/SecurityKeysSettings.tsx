import { SettingsCardHeader } from '@/components/layout/SettingsCard';
import { AccountSettingsCard } from '@/features/account/settings/components/AccountSettingsCard';
import AddSecurityKeyButton from './AddSecurityKeyButton';
import SecurityKeyList from './SecurityKeyList';

function SecurityKeysSettings() {
  return (
    <AccountSettingsCard>
      <SettingsCardHeader
        className="sm:items-start"
        title="Passkeys"
        description="Sign in to Nhost with Touch ID, Face ID, your phone or a hardware key, no password needed."
        control={<AddSecurityKeyButton />}
      />

      <SecurityKeyList />
    </AccountSettingsCard>
  );
}

export default SecurityKeysSettings;

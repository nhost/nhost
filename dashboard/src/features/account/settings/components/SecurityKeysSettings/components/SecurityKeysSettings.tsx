import {
  SettingsCardContent,
  SettingsCardFooter,
  SettingsCardHeader,
} from '@/components/layout/SettingsCard';
import { AccountSettingsCard } from '@/features/account/settings/components/AccountSettingsCard';
import AddSecurityKeyButton from './AddSecurityKeyButton';
import SecurityKeyList from './SecurityKeyList';

function SecurityKeysSettings() {
  return (
    <AccountSettingsCard>
      <SettingsCardHeader title="Manage your security keys" />

      <SettingsCardContent>
        <SecurityKeyList />
      </SettingsCardContent>

      <SettingsCardFooter className="justify-start sm:justify-start">
        <AddSecurityKeyButton />
      </SettingsCardFooter>
    </AccountSettingsCard>
  );
}

export default SecurityKeysSettings;

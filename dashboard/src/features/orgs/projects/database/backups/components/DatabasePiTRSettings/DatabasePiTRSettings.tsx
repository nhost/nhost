import { DatabaseIcon } from 'lucide-react';
import {
  SettingsCard,
  SettingsCardContent,
  SettingsCardFooter,
  SettingsCardHeader,
} from '@/components/layout/SettingsCard';
import { Alert, AlertDescription } from '@/components/ui/v3/alert';
import { ButtonWithLoading } from '@/components/ui/v3/button';
import { Switch } from '@/components/ui/v3/switch';
import { TextLink } from '@/components/ui/v3/text-link';
import { UpgradeBanner } from '@/features/orgs/components/UpgradeBanner';
import { useDatabasePiTRSettings } from '@/features/orgs/projects/database/backups/hooks/useDatabasePiTRSettings';
import { useUpdateDatabasePiTRConfig } from '@/features/orgs/projects/database/backups/hooks/useUpdateDatabasePiTRConfig';
import { useCurrentOrg } from '@/features/orgs/projects/hooks/useCurrentOrg';
import { isEmptyValue } from '@/lib/utils';

export default function DatabasePiTRSettings() {
  const { org } = useCurrentOrg();
  const {
    isPiTREnabled,
    setIsPiTREnabled,
    isSwitchDisabled,
    setIsNotSwitchTouched,
  } = useDatabasePiTRSettings();
  const { updatePiTRConfig, loading } = useUpdateDatabasePiTRConfig();

  const pricingNotice = (
    <Alert>
      <AlertDescription>
        Point-in-Time Recovery is available as an add-on for organizations on
        Pro, Team, or Enterprise plans for <strong>$100 per month.</strong>{' '}
        <TextLink href="https://nhost.io/pricing" external>
          View pricing details
        </TextLink>
      </AlertDescription>
    </Alert>
  );

  if (org?.plan?.isFree) {
    return (
      <div className="grid gap-6">
        <UpgradeBanner section="settings-pitr" icon={DatabaseIcon} />
        {pricingNotice}
      </div>
    );
  }

  function handleEnabledChange(enabled: boolean) {
    setIsPiTREnabled(enabled);
    setIsNotSwitchTouched(false);
  }

  function handleSubmit() {
    updatePiTRConfig(isPiTREnabled);
  }

  return (
    <SettingsCard>
      <SettingsCardHeader
        title="Point-in-Time Recovery"
        description="Enable Point-in-Time Recovery (PiTR)."
        control={
          !isEmptyValue(org) ? (
            <Switch
              checked={isPiTREnabled}
              onCheckedChange={handleEnabledChange}
              aria-label="Toggle Point-in-Time Recovery"
            />
          ) : null
        }
        docsLink={{
          href: 'https://docs.nhost.io/products/database/backups#point-in-time-recovery',
          topic: 'enabling or disabling PiTR',
        }}
      />

      <SettingsCardContent className="flex flex-col lg:flex-row">
        {pricingNotice}
      </SettingsCardContent>

      <SettingsCardFooter>
        <ButtonWithLoading
          type="button"
          disabled={isSwitchDisabled}
          loading={loading}
          onClick={handleSubmit}
          className="w-full sm:w-auto"
        >
          Save
        </ButtonWithLoading>
      </SettingsCardFooter>
    </SettingsCard>
  );
}

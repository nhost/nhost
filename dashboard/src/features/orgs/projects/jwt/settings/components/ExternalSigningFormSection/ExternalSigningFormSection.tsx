import { Alert, AlertDescription } from '@/components/ui/v3/alert';
import { Label } from '@/components/ui/v3/label';
import { RadioGroup, RadioGroupItem } from '@/components/ui/v3/radio-group';

import { ExternalSigningField } from '@/features/orgs/projects/jwt/settings/components/ExternalSigningField';
import type { ExternalSigningType } from '@/features/orgs/projects/jwt/settings/types';
import { KEY_FIELDS_GRID } from '@/features/orgs/projects/jwt/settings/utils/constants';

interface ExternalSigningFormSectionProps {
  externalSigningType: ExternalSigningType;
  handleExternalSigningTypeChange: (value: ExternalSigningType) => void;
}

export default function ExternalSigningFormSection({
  externalSigningType,
  handleExternalSigningTypeChange,
}: ExternalSigningFormSectionProps) {
  return (
    <div className="flex flex-col gap-6">
      <Alert variant="warning">
        <AlertDescription>
          When using external signing the Auth service will be automatically
          disabled.
        </AlertDescription>
      </Alert>
      <div className={KEY_FIELDS_GRID}>
        <div className="col-span-5">
          <RadioGroup
            defaultValue="jwk-endpoint"
            value={externalSigningType}
            onValueChange={handleExternalSigningTypeChange}
            className="flex flex-col gap-4 lg:flex-row"
          >
            <div className="flex items-center space-x-2">
              <RadioGroupItem value="jwk-endpoint" id="jwk-endpoint" />
              <Label htmlFor="jwk-endpoint">JWK Endpoint</Label>
            </div>
            <div className="flex items-center space-x-2">
              <RadioGroupItem value="public-key" id="public-key" />
              <Label htmlFor="public-key">Public Key</Label>
            </div>
          </RadioGroup>
        </div>
        <ExternalSigningField externalSigningType={externalSigningType} />
      </div>
    </div>
  );
}

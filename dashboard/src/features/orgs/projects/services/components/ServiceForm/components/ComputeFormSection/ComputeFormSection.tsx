import { ArrowLeftIcon, ArrowRightIcon } from 'lucide-react';
import { useFormContext, useWatch } from 'react-hook-form';
import { Button } from '@/components/ui/v3/button';
import { TextLink } from '@/components/ui/v3/text-link';
import { InfoTooltip } from '@/features/orgs/projects/common/components/InfoTooltip';
import {
  MAX_SERVICES_MEM,
  MEM_CPU_RATIO,
  MIN_SERVICES_MEM,
} from '@/features/orgs/projects/resources/settings/utils/resourceSettingsValidationSchema';
import type { ServiceFormValues } from '@/features/orgs/projects/services/components/ServiceForm/ServiceFormTypes';
import { RESOURCE_VCPU_MULTIPLIER } from '@/utils/constants/common';

const MEMORY_STEP = 128;

interface ComputeFormSectionProps {
  showTooltip?: boolean;
}

function useServiceCompute() {
  const { setValue, control } = useFormContext<ServiceFormValues>();
  const { memory, cpu } = useWatch({ control, name: 'compute' });

  function updateMemory(value: number) {
    const boundedMemory = Math.min(
      Math.max(value, MIN_SERVICES_MEM),
      MAX_SERVICES_MEM,
    );

    setValue('compute.memory', Math.floor(boundedMemory), {
      shouldDirty: true,
    });
    setValue('compute.cpu', Math.floor(boundedMemory / MEM_CPU_RATIO), {
      shouldDirty: true,
    });
  }

  return { memory, cpu, updateMemory };
}

export default function ComputeFormSection({
  showTooltip = false,
}: ComputeFormSectionProps) {
  const { memory, cpu, updateMemory } = useServiceCompute();

  return (
    <div className="space-y-4 rounded border-1 p-4">
      <div className="flex flex-row items-center space-x-2">
        <h4 className="font-semibold">
          vCPUs: {cpu / RESOURCE_VCPU_MULTIPLIER} / Memory: {memory} MiB
        </h4>

        {showTooltip && (
          <InfoTooltip>
            Compute resources dedicated for the service. Refer to{' '}
            <TextLink
              href="https://docs.nhost.io/products/run/resources#compute"
              external
              className="font-medium"
            >
              resources
            </TextLink>{' '}
            for more information.
          </InfoTooltip>
        )}
      </div>

      <div className="flex flex-row items-center justify-between space-x-4">
        <Button
          disabled={memory <= MIN_SERVICES_MEM}
          variant="outline"
          size="icon"
          aria-label="Decrease compute"
          onClick={() => updateMemory(memory - MEMORY_STEP)}
        >
          <ArrowLeftIcon className="h-4 w-4" />
        </Button>

        <input
          type="range"
          value={memory}
          onChange={(event) => updateMemory(event.currentTarget.valueAsNumber)}
          max={MAX_SERVICES_MEM}
          min={MIN_SERVICES_MEM}
          step={MEMORY_STEP}
          aria-label="Compute resources"
          className="h-2 w-full cursor-pointer accent-primary"
        />
        <Button
          disabled={memory >= MAX_SERVICES_MEM}
          variant="outline"
          size="icon"
          aria-label="Increase compute"
          onClick={() => updateMemory(memory + MEMORY_STEP)}
        >
          <ArrowRightIcon className="h-4 w-4" />
        </Button>
      </div>
    </div>
  );
}

import { memo, useMemo } from 'react';
import {
  type Control,
  type FieldPath,
  type FieldValues,
  useWatch,
} from 'react-hook-form';
import { FormSelect } from '@/components/form/FormSelect';
import { SelectItem } from '@/components/ui/v3/select';
import { useIsPlatform } from '@/features/orgs/projects/common/hooks/useIsPlatform';
import { useProject } from '@/features/orgs/projects/hooks/useProject';
import {
  CORE_LOG_SERVICE_TO_LABEL,
  CoreLogService,
} from '@/features/orgs/projects/logs/utils/constants/services';
import { useGetServiceLabelValuesQuery } from '@/generated/graphql';
import { localLogsClient } from '@/utils/localLogsClient';

// Shared across log headers that each have their own form shape, so it is
// generic over the form values and only requires the `service` field's name.
interface LogsServiceFilterProps<TFieldValues extends FieldValues> {
  control: Control<TFieldValues>;
  name: FieldPath<TFieldValues>;
  onChange?: () => void;
}

function LogsServiceFilter<TFieldValues extends FieldValues>({
  control,
  name,
  onChange,
}: LogsServiceFilterProps<TFieldValues>) {
  const isPlatform = useIsPlatform();
  const { project } = useProject();
  const { data } = useGetServiceLabelValuesQuery({
    variables: { appID: project?.id },
    skip: !project?.id,
    ...(!isPlatform ? { client: localLogsClient } : {}),
  });

  const selected = useWatch({ control, name });
  const serviceOptions = useMemo(() => {
    const services = new Set([
      CoreLogService.ALL,
      ...(data?.getServiceLabelValues ?? []),
    ]);
    // A linked service might not have emitted logs in the label lookup window.
    if (selected) {
      services.add(selected);
    }
    return Array.from(services, (service) => (
      <SelectItem
        key={service}
        value={service}
        className="font-medium text-sm+"
      >
        {Object.hasOwn(CORE_LOG_SERVICE_TO_LABEL, service)
          ? CORE_LOG_SERVICE_TO_LABEL[service]
          : service}
      </SelectItem>
    ));
  }, [data, selected]);

  return (
    <FormSelect
      control={control}
      name={name}
      onChange={onChange}
      containerClassName="space-y-0"
      className="w-full font-normal"
      placeholder="All Services"
      data-testid="ServicePicker"
    >
      {serviceOptions}
    </FormSelect>
  );
}

// `memo` drops the generic call signature, so cast it back to keep callers type-safe.
export default memo(LogsServiceFilter) as typeof LogsServiceFilter;

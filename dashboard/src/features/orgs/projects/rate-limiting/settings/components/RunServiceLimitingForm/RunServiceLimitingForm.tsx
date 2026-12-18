import { yupResolver } from '@hookform/resolvers/yup';
import { useEffect } from 'react';
import { FormProvider, useForm } from 'react-hook-form';
import * as Yup from 'yup';
import { ApplyLocalSettingsDialog } from '@/components/common/ApplyLocalSettingsDialog';
import { useDialog } from '@/components/common/DialogProvider';
import { Form } from '@/components/form/Form';
import { FormSwitch } from '@/components/form/FormSwitch';
import {
  SettingsCard,
  SettingsCardContent,
  SettingsCardFooter,
  SettingsCardHeader,
} from '@/components/layout/SettingsCard';
import { ButtonWithLoading } from '@/components/ui/v3/button';
import { useIsPlatform } from '@/features/orgs/projects/common/hooks/useIsPlatform';
import { executeWithProjectToast } from '@/features/orgs/projects/common/utils/executeWithProjectToast';
import { useLocalMimirClient } from '@/features/orgs/projects/hooks/useLocalMimirClient';
import { useProject } from '@/features/orgs/projects/hooks/useProject';
import { RateLimitField } from '@/features/orgs/projects/rate-limiting/settings/components/RateLimitField';
import { rateLimitingItemValidationSchema } from '@/features/orgs/projects/rate-limiting/settings/components/validationSchemas';
import type { UseGetRunServiceRateLimitsReturn } from '@/features/orgs/projects/rate-limiting/settings/hooks/useGetRunServiceRateLimits/useGetRunServiceRateLimits';
import { DEFAULT_RATE_LIMITS } from '@/features/orgs/projects/rate-limiting/settings/utils/constants';
import { useUpdateRunServiceConfigMutation } from '@/generated/graphql';
import { isNotEmptyValue } from '@/lib/utils';

export const validationSchema = Yup.object({
  enabled: Yup.boolean().label('Enabled'),
  ports: Yup.array().of(rateLimitingItemValidationSchema),
});

export type RunServiceLimitingFormValues = Yup.InferType<
  typeof validationSchema
>;

export interface RunServiceLimitingFormProps {
  title?: string;
  serviceId?: string;
  loading?: boolean;
  enabledDefault?: boolean;
  ports?: UseGetRunServiceRateLimitsReturn['services'][0]['ports'];
}

// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
export default function RunServiceLimitingForm({
  title,
  serviceId,
  ports,
  loading,
  enabledDefault,
}: RunServiceLimitingFormProps) {
  const { project } = useProject();
  const isPlatform = useIsPlatform();
  const { openDialog } = useDialog();
  const localMimirClient = useLocalMimirClient();

  const [updateRunServiceRateLimit] = useUpdateRunServiceConfigMutation({
    ...(!isPlatform ? { client: localMimirClient } : {}),
  });

  const form = useForm<RunServiceLimitingFormValues>({
    defaultValues: {
      enabled: enabledDefault,
      ports: [
        ...(ports ?? []).map((port) => ({
          limit: port?.rateLimit?.limit,
          interval: port?.rateLimit?.interval,
          intervalUnit:
            port?.rateLimit?.intervalUnit ?? DEFAULT_RATE_LIMITS.intervalUnit,
        })),
      ],
    },
    reValidateMode: 'onSubmit',
    resolver: yupResolver(validationSchema),
  });

  useEffect(() => {
    if (!loading && enabledDefault) {
      form.reset({
        enabled: enabledDefault,
        ports: [
          ...(ports ?? []).map((port) => ({
            limit: port?.rateLimit?.limit,
            interval: port?.rateLimit?.interval,
            intervalUnit:
              port?.rateLimit?.intervalUnit ?? DEFAULT_RATE_LIMITS.intervalUnit,
          })),
        ],
      });
    }
  }, [loading, enabledDefault, ports, form]);

  const { formState, watch } = form;

  const enabled = watch('enabled');

  const handleSubmit = async (formValues: RunServiceLimitingFormValues) => {
    const updateConfigPromise = updateRunServiceRateLimit({
      variables: {
        appID: project?.id,
        serviceID: serviceId,
        config: {
          ports:
            isNotEmptyValue(ports) && isNotEmptyValue(formValues.ports)
              ? ports.map((port, index) => {
                  const rateLimit = formValues.ports![index];
                  return {
                    ...port,
                    rateLimit: enabled
                      ? {
                          limit: rateLimit.limit,
                          interval: `${rateLimit.interval}${rateLimit.intervalUnit}`,
                        }
                      : null,
                  };
                })
              : [],
        },
      },
    });
    await executeWithProjectToast(
      async () => {
        await updateConfigPromise;
        form.reset(formValues);

        if (!isPlatform) {
          openDialog({
            title: 'Apply your changes',
            component: <ApplyLocalSettingsDialog />,
            props: {
              PaperProps: {
                className: 'max-w-2xl',
              },
            },
          });
        }
      },
      {
        loadingMessage: 'Updating Run service rate limit settings...',
        successMessage: 'Run service rate limit settings updated successfully',
        errorMessage: 'Failed to update Run service rate limit settings',
      },
    );
  };

  return (
    <FormProvider {...form}>
      <Form
        onSubmit={handleSubmit}
        className="flex h-full flex-col overflow-hidden"
      >
        <SettingsCard>
          <SettingsCardHeader
            title={title}
            control={
              <FormSwitch
                control={form.control}
                name="enabled"
                label={`Toggle ${title ?? 'Run service rate limiting'}`}
                labelClassName="sr-only"
                containerClassName="space-y-0"
              />
            }
          />

          <SettingsCardContent className="flex flex-col px-0">
            <div className="border-t" />
            {(ports ?? []).map((port, index) => {
              if (port?.type !== 'http' || !port?.publish) {
                return null;
              }

              const fieldTitle = `${port.type} <-> ${port.port}`.toUpperCase();
              const showDivider =
                isNotEmptyValue(ports) && index < ports.length - 1;
              return (
                <div key={`ports.${port.port}`}>
                  <RateLimitField
                    title={fieldTitle}
                    disabled={!enabled}
                    id={`ports.${index}`}
                  />
                  {showDivider && <div className="border-t" />}
                </div>
              );
            })}
          </SettingsCardContent>

          <SettingsCardFooter>
            <ButtonWithLoading
              type="submit"
              disabled={!formState.isDirty}
              loading={formState.isSubmitting}
              className="w-full sm:w-auto"
            >
              Save
            </ButtonWithLoading>
          </SettingsCardFooter>
        </SettingsCard>
      </Form>
    </FormProvider>
  );
}

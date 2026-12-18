import { yupResolver } from '@hookform/resolvers/yup';
import { useEffect, useState } from 'react';
import { FormProvider, useForm } from 'react-hook-form';
import * as Yup from 'yup';
import { ApplyLocalSettingsDialog } from '@/components/common/ApplyLocalSettingsDialog';
import { useDialog } from '@/components/common/DialogProvider';
import { Form } from '@/components/form/Form';
import { FormInput } from '@/components/form/FormInput';
import {
  SettingsCard,
  SettingsCardContent,
  SettingsCardFooter,
  SettingsCardHeader,
} from '@/components/layout/SettingsCard';
import { ButtonWithLoading } from '@/components/ui/v3/button';
import { useIsPlatform } from '@/features/orgs/projects/common/hooks/useIsPlatform';
import { executeWithProjectToast } from '@/features/orgs/projects/common/utils/executeWithProjectToast';
import { VerifyDomain } from '@/features/orgs/projects/custom-domains/settings/components/VerifyDomain';
import { useLocalMimirClient } from '@/features/orgs/projects/hooks/useLocalMimirClient';
import { useProject } from '@/features/orgs/projects/hooks/useProject';
import {
  type ConfigIngressUpdateInput,
  useGetServerlessFunctionsSettingsQuery,
  useUpdateConfigMutation,
} from '@/generated/graphql';
import { useTrackEvent } from '@/hooks/useTrackEvent';
import { isEmptyValue, isNotEmptyValue } from '@/lib/utils';

const validationSchema = Yup.object({
  functions_fqdn: Yup.string(),
});

export type ServerlessFunctionsDomainFormValues = Yup.InferType<
  typeof validationSchema
>;

// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
export default function ServerlessFunctionsDomain() {
  const { openDialog } = useDialog();
  const isPlatform = useIsPlatform();
  const localMimirClient = useLocalMimirClient();
  const track = useTrackEvent();
  const [isVerified, setIsVerified] = useState(false);
  const { project, refetch: refetchProject } = useProject();

  const [updateConfig] = useUpdateConfigMutation({
    ...(!isPlatform ? { client: localMimirClient } : {}),
  });

  const form = useForm<ServerlessFunctionsDomainFormValues>({
    reValidateMode: 'onSubmit',
    defaultValues: { functions_fqdn: '' },
    resolver: yupResolver(validationSchema),
  });

  const { data, loading, error } = useGetServerlessFunctionsSettingsQuery({
    variables: {
      appId: project?.id,
    },
    ...(!isPlatform ? { client: localMimirClient } : {}),
  });

  const { networking } = data?.config?.functions?.resources || {};
  const initialValue = networking?.ingresses?.[0]?.fqdn?.[0];

  useEffect(() => {
    if (!loading && data) {
      form.reset({ functions_fqdn: initialValue });
    }
  }, [data, loading, form, initialValue]);

  const { formState, watch } = form;
  const isDirty = Object.keys(formState.dirtyFields).length > 0;

  const functions_fqdn = watch('functions_fqdn');

  const submitButtonDisabled = (() => {
    if (!isPlatform) {
      return !isDirty;
    }

    if (isEmptyValue(functions_fqdn) && isDirty) {
      return false;
    }

    return !isDirty || !isVerified;
  })();

  if (error) {
    throw error;
  }

  async function handleSubmit(formValues: ServerlessFunctionsDomainFormValues) {
    let ingresses: ConfigIngressUpdateInput[] | null;
    let successMessage = '';

    if (isNotEmptyValue(formValues.functions_fqdn)) {
      ingresses = [{ fqdn: [formValues.functions_fqdn] }];
      successMessage =
        'Serverless Functions custom domain has been updated successfully.';
    } else {
      ingresses = null;
      successMessage =
        'Serverless Functions custom domain has been removed successfully.';
    }

    const updateConfigPromise = updateConfig({
      variables: {
        appId: project!.id,
        config: {
          functions: {
            resources: {
              networking: {
                ingresses,
              },
            },
          },
        },
      },
    });

    await executeWithProjectToast(
      async () => {
        await updateConfigPromise;
        if (!initialValue && isNotEmptyValue(formValues.functions_fqdn)) {
          track('Custom Domain Added', { service: 'functions' });
        }
        form.reset(formValues);
        await refetchProject();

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
        loadingMessage:
          'Serverless Functions custom domain is being updated...',
        successMessage,
        errorMessage:
          'An error occurred while trying to update the Serverless Functions custom domain.',
      },
    );
  }

  return (
    <FormProvider {...form}>
      <Form onSubmit={handleSubmit}>
        <SettingsCard>
          <SettingsCardHeader
            title="Serverless Functions Custom Domain"
            description="Enter below your custom domain for Serverless Functions."
          />

          <SettingsCardContent className="gap-x-4 gap-y-4 lg:grid-cols-5">
            <FormInput
              control={form.control}
              name="functions_fqdn"
              containerClassName="col-span-5 lg:col-span-2"
              placeholder="functions.mydomain.dev"
              onChange={() => {
                if (isVerified) {
                  setIsVerified(false);
                }
              }}
            />
            <div className="col-span-5 row-start-2">
              <VerifyDomain
                recordType="CNAME"
                hostname={functions_fqdn}
                value={`lb.${project!.region.name}.${project!.region.domain}.`}
                onHostNameVerified={() => setIsVerified(true)}
                saveEnabled={!submitButtonDisabled}
              />
            </div>
          </SettingsCardContent>

          <SettingsCardFooter>
            <ButtonWithLoading
              type="submit"
              disabled={submitButtonDisabled}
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

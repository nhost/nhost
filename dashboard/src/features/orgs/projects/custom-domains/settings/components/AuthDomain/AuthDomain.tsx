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
  useGetAuthenticationSettingsQuery,
  useUpdateConfigMutation,
} from '@/generated/graphql';
import { useTrackEvent } from '@/hooks/useTrackEvent';
import { isEmptyValue, isNotEmptyValue } from '@/lib/utils';

const validationSchema = Yup.object({
  auth_fqdn: Yup.string(),
});

export type AuthDomainFormValues = Yup.InferType<typeof validationSchema>;

// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
export default function AuthDomain() {
  const { openDialog } = useDialog();
  const isPlatform = useIsPlatform();
  const localMimirClient = useLocalMimirClient();
  const track = useTrackEvent();
  const [isVerified, setIsVerified] = useState(false);

  const { project, refetch: refetchProject } = useProject();

  const [updateConfig] = useUpdateConfigMutation({
    ...(!isPlatform ? { client: localMimirClient } : {}),
  });

  const form = useForm<Yup.InferType<typeof validationSchema>>({
    reValidateMode: 'onSubmit',
    defaultValues: { auth_fqdn: '' },
    resolver: yupResolver(validationSchema),
  });

  const { data, loading, error } = useGetAuthenticationSettingsQuery({
    variables: {
      appId: project?.id,
    },
    ...(!isPlatform ? { client: localMimirClient } : {}),
  });

  const { networking } = data?.config?.auth?.resources || {};
  const initialValue = networking?.ingresses?.[0]?.fqdn?.[0];

  const { formState, watch } = form;
  const isDirty = Object.keys(formState.dirtyFields).length > 0;

  const auth_fqdn = watch('auth_fqdn');

  const submitButtonDisabled = (() => {
    if (!isPlatform) {
      return !isDirty;
    }

    if (isEmptyValue(auth_fqdn) && isDirty) {
      return false;
    }

    return !isDirty || !isVerified;
  })();

  useEffect(() => {
    if (!loading && data) {
      form.reset({ auth_fqdn: initialValue });
    }
  }, [data, loading, form, initialValue]);

  if (error) {
    throw error;
  }

  async function handleSubmit(formValues: AuthDomainFormValues) {
    let ingresses: ConfigIngressUpdateInput[] | null;
    let successMessage = '';

    if (isNotEmptyValue(formValues.auth_fqdn)) {
      ingresses = [{ fqdn: [formValues.auth_fqdn] }];
      successMessage = 'Auth custom domain has been updated successfully.';
    } else {
      ingresses = null;
      successMessage = 'Auth custom domain has been removed successfully.';
    }

    const updateConfigPromise = updateConfig({
      variables: {
        appId: project!.id,
        config: {
          auth: {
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
        if (!initialValue && isNotEmptyValue(formValues.auth_fqdn)) {
          track('Custom Domain Added', { service: 'auth' });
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
        loadingMessage: 'Auth custom domain is being updated...',
        successMessage,
        errorMessage:
          'An error occurred while trying to update the Auth custom domain.',
      },
    );
  }

  return (
    <FormProvider {...form}>
      <Form onSubmit={handleSubmit}>
        <SettingsCard>
          <SettingsCardHeader
            title="Auth Custom Domain"
            description="Enter below your custom domain for the authentication service."
          />

          <SettingsCardContent className="gap-x-4 gap-y-4 lg:grid-cols-5">
            <FormInput
              control={form.control}
              name="auth_fqdn"
              containerClassName="col-span-5 lg:col-span-2"
              placeholder="auth.mydomain.dev"
              onChange={() => {
                if (isVerified) {
                  setIsVerified(false);
                }
              }}
            />
            <div className="col-span-5 row-start-2">
              <VerifyDomain
                recordType="CNAME"
                hostname={auth_fqdn}
                value={`lb.${project?.region.name}.${project?.region.domain}.`}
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

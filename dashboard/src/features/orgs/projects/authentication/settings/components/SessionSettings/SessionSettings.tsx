import { yupResolver } from '@hookform/resolvers/yup';
import { useEffect } from 'react';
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
import { useLocalMimirClient } from '@/features/orgs/projects/hooks/useLocalMimirClient';
import { useProject } from '@/features/orgs/projects/hooks/useProject';
import {
  useGetAuthenticationSettingsQuery,
  useUpdateConfigMutation,
} from '@/generated/graphql';

const validationSchema = Yup.object({
  accessTokenExpiresIn: Yup.number()
    .label('Access token expiration')
    .typeError('Access token expiration must be a number')
    .required(),
  refreshTokenExpiresIn: Yup.number()
    .label('Refresh token expiration')
    .typeError('Refresh token expiration must be a number')
    .required(),
});

export type SessionFormValues = Yup.InferType<typeof validationSchema>;

// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
export default function SessionSettings() {
  const { project } = useProject();
  const isPlatform = useIsPlatform();
  const { openDialog } = useDialog();
  const localMimirClient = useLocalMimirClient();

  const [updateConfig] = useUpdateConfigMutation({
    ...(!isPlatform ? { client: localMimirClient } : {}),
  });

  const { data, loading, error } = useGetAuthenticationSettingsQuery({
    variables: { appId: project?.id },
    ...(!isPlatform ? { client: localMimirClient } : {}),
  });

  const { accessToken, refreshToken } = data?.config?.auth?.session || {};

  const form = useForm<SessionFormValues>({
    reValidateMode: 'onSubmit',
    defaultValues: {
      accessTokenExpiresIn: accessToken?.expiresIn || 900,
      refreshTokenExpiresIn: refreshToken?.expiresIn || 43200,
    },
    resolver: yupResolver(validationSchema),
  });

  useEffect(() => {
    if (!loading && accessToken && refreshToken) {
      form.reset({
        accessTokenExpiresIn: accessToken?.expiresIn || 900,
        refreshTokenExpiresIn: refreshToken?.expiresIn || 43200,
      });
    }
  }, [loading, accessToken, refreshToken, form]);

  if (error) {
    throw error;
  }

  const { formState } = form;
  const isDirty = Object.keys(formState.dirtyFields).length > 0;

  const handleSessionSettingsChange = async (formValues: SessionFormValues) => {
    const updateConfigPromise = updateConfig({
      variables: {
        appId: project!.id,
        config: {
          auth: {
            session: {
              accessToken: { expiresIn: formValues.accessTokenExpiresIn },
              refreshToken: { expiresIn: formValues.refreshTokenExpiresIn },
            },
          },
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
        loadingMessage: 'Session settings are being updated...',
        successMessage: 'Session settings have been updated successfully.',
        errorMessage:
          "An error occurred while trying to update the project's session settings.",
      },
    );
  };

  return (
    <FormProvider {...form}>
      <Form onSubmit={handleSessionSettingsChange}>
        <SettingsCard>
          <SettingsCardHeader
            title="Session"
            description="Change the expiration time of the access and refresh tokens."
          />

          <SettingsCardContent className="grid-cols-5 grid-rows-2 gap-y-6">
            <FormInput
              control={form.control}
              name="accessTokenExpiresIn"
              type="number"
              label="Access Token Expires In (Seconds)"
              containerClassName="col-span-5 lg:col-span-2"
            />

            <FormInput
              control={form.control}
              name="refreshTokenExpiresIn"
              type="number"
              label="Refresh Token Expires In (Seconds)"
              containerClassName="col-span-5 row-start-2 lg:col-span-2"
            />
          </SettingsCardContent>

          <SettingsCardFooter>
            <ButtonWithLoading
              type="submit"
              disabled={!isDirty}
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

import { yupResolver } from '@hookform/resolvers/yup';
import { useEffect } from 'react';
import { FormProvider, useForm } from 'react-hook-form';
import * as Yup from 'yup';
import { ApplyLocalSettingsDialog } from '@/components/common/ApplyLocalSettingsDialog';
import { useDialog } from '@/components/common/DialogProvider';
import { Form } from '@/components/form/Form';
import { FormCheckbox } from '@/components/form/FormCheckbox';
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
  useGetSignInMethodsQuery,
  useUpdateConfigMutation,
} from '@/generated/graphql';

const validationSchema = Yup.object({
  emailVerificationRequired: Yup.boolean(),
  hibpEnabled: Yup.boolean(),
  passwordMinLength: Yup.number()
    .label('Minimum password length')
    .min(3)
    .typeError('Minimum password length must be a number')
    .required(),
});

export type EmailAndPasswordFormValues = Yup.InferType<typeof validationSchema>;

// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
export default function EmailAndPasswordSettings() {
  const { project } = useProject();
  const { openDialog } = useDialog();
  const isPlatform = useIsPlatform();
  const localMimirClient = useLocalMimirClient();

  const [updateConfig] = useUpdateConfigMutation({
    ...(!isPlatform ? { client: localMimirClient } : {}),
  });

  const { data, error, loading } = useGetSignInMethodsQuery({
    variables: { appId: project?.id },
    ...(!isPlatform ? { client: localMimirClient } : {}),
  });

  const { hibpEnabled, emailVerificationRequired, passwordMinLength } =
    data?.config?.auth?.method?.emailPassword || {};

  const form = useForm<EmailAndPasswordFormValues>({
    reValidateMode: 'onChange',
    defaultValues: {
      hibpEnabled: hibpEnabled || false,
      emailVerificationRequired: emailVerificationRequired || false,
      passwordMinLength: passwordMinLength || 9,
    },
    resolver: yupResolver(validationSchema),
  });

  useEffect(() => {
    if (!loading) {
      form.reset({
        hibpEnabled: !!hibpEnabled,
        emailVerificationRequired: !!emailVerificationRequired,
        passwordMinLength,
      });
    }
  }, [
    loading,
    hibpEnabled,
    emailVerificationRequired,
    passwordMinLength,
    form,
  ]);

  if (error) {
    throw error;
  }

  const { formState } = form;

  async function handleSubmit(formValues: EmailAndPasswordFormValues) {
    const updateConfigPromise = updateConfig({
      variables: {
        appId: project!.id,
        config: {
          auth: {
            method: {
              emailPassword: formValues,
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
        loadingMessage: `Email and password sign-in settings are being updated...`,
        successMessage:
          'Email and password sign-in settings have been updated successfully.',
        errorMessage:
          'An error occurred while trying to update email sign-in settings.',
      },
    );
  }

  return (
    <FormProvider {...form}>
      <Form onSubmit={handleSubmit}>
        <SettingsCard>
          <SettingsCardHeader
            title="Email and Password"
            description="Email and password sign-in is always available. Set its rules below."
            docsLink={{
              href: 'https://docs.nhost.io/products/auth/sign-in-email-password',
              topic: 'how to sign in users with email and password',
            }}
          />

          <SettingsCardContent>
            <FormInput
              control={form.control}
              name="passwordMinLength"
              type="number"
              label="Minimum required password length"
              containerClassName="lg:max-w-[50%]"
            />

            <FormCheckbox
              control={form.control}
              name="emailVerificationRequired"
              label="Require Verified Emails"
              helperText="Users must verify their email to be able to sign in."
            />

            <FormCheckbox
              control={form.control}
              name="hibpEnabled"
              label="Password Protection"
              helperText="Passwords must pass haveibeenpwned.com during sign-up."
            />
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

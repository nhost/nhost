import { yupResolver } from '@hookform/resolvers/yup';
import { CopyIcon } from 'lucide-react';
import { FormProvider, useForm } from 'react-hook-form';
import { useDialog } from '@/components/common/DialogProvider';
import { Form } from '@/components/form/Form';
import { FormInput } from '@/components/form/FormInput';
import {
  SettingsCard,
  SettingsCardContent,
  SettingsCardFooter,
  SettingsCardHeader,
} from '@/components/layout/SettingsCard';
import { Button, ButtonWithLoading } from '@/components/ui/v3/button';
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/v3/tooltip';
import { executeWithProjectToast } from '@/features/orgs/projects/common/utils/executeWithProjectToast';
import { generateRandomDatabasePassword } from '@/features/orgs/projects/database/common/utils/generateRandomDatabasePassword';
import type { ResetDatabasePasswordFormValues } from '@/features/orgs/projects/database/settings/utils/resetDatabasePasswordValidationSchema';
import { resetDatabasePasswordValidationSchema } from '@/features/orgs/projects/database/settings/utils/resetDatabasePasswordValidationSchema';
import { useProject } from '@/features/orgs/projects/hooks/useProject';
import { useResetDatabasePasswordMutation } from '@/generated/graphql';
import { useLeaveConfirm } from '@/hooks/useLeaveConfirm';
import { useUserData } from '@/hooks/useUserData';
import { copy } from '@/utils/copy';
import { discordAnnounce } from '@/utils/discordAnnounce';
import { triggerToast } from '@/utils/toast';

// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
export default function ResetDatabasePasswordSettings() {
  const [resetPassword, { loading: resetPasswordLoading }] =
    useResetDatabasePasswordMutation();
  const user = useUserData();
  const { project } = useProject();
  const { openAlertDialog } = useDialog();

  const form = useForm<ResetDatabasePasswordFormValues>({
    reValidateMode: 'onSubmit',
    defaultValues: {
      databasePassword: '',
    },
    mode: 'onSubmit',
    criteriaMode: 'all',
    shouldFocusError: true,
    resolver: yupResolver(resetDatabasePasswordValidationSchema),
  });

  const {
    setValue,
    getValues,
    formState: { dirtyFields, errors, isSubmitting },
  } = form;

  const isDirty = Object.keys(dirtyFields).length > 0;
  const hasDatabasePasswordError = Boolean(errors.databasePassword);

  useLeaveConfirm({ isDirty });

  function handleGenerateRandomPassword() {
    const newRandomDatabasePassword = generateRandomDatabasePassword();
    triggerToast(
      'Random database password was generated and copied to clipboard. Submit the form to save it.',
    );
    copy(newRandomDatabasePassword);
    setValue('databasePassword', newRandomDatabasePassword, {
      shouldDirty: true,
    });
  }

  async function handleChangeDatabasePassword(
    formValues: ResetDatabasePasswordFormValues,
  ) {
    await executeWithProjectToast(
      async () => {
        await resetPassword({
          variables: {
            appId: project?.id,
            newPassword: formValues.databasePassword!,
          },
        });

        form.reset(formValues);
      },
      {
        loadingMessage: 'Updating the database password...',
        successMessage: `The database password for ${project?.name} has been updated successfully.`,
        errorMessage: `An error occurred while trying to update the database password for ${project?.name}`,
        onError: (error) => {
          discordAnnounce(
            `An error occurred while trying to update the database password: ${project?.name} (${user?.email}): ${error.message}`,
          ).catch((announceError) => {
            console.error(announceError);
          });
        },
      },
    );
  }

  function handleSubmit(formValues: ResetDatabasePasswordFormValues) {
    openAlertDialog({
      title: 'Confirm Change',
      payload: 'Are you sure you want to change the database password?',
      props: {
        primaryButtonColor: 'error',
        primaryButtonText: 'Confirm',
        onPrimaryAction: () => handleChangeDatabasePassword(formValues),
      },
    });
  }

  return (
    <FormProvider {...form}>
      <Form onSubmit={handleSubmit}>
        <SettingsCard>
          <SettingsCardHeader
            title="Reset Password"
            description="The root password used to access your database. Make it strong and hard to guess."
          />

          <SettingsCardContent className="pb-4">
            <FormInput
              control={form.control}
              name="databasePassword"
              type="password"
              autoComplete="new-password"
              aria-label="Database password"
              containerClassName="lg:w-1/2"
              helperText={
                <Button
                  onClick={handleGenerateRandomPassword}
                  variant="link"
                  size="inline"
                  className="text-xs underline underline-offset-2 hover:underline"
                >
                  Generate a password
                </Button>
              }
              addonEnd={
                <Tooltip>
                  <TooltipTrigger asChild>
                    <Button
                      variant="subtle"
                      size="icon-sm"
                      onClick={() => {
                        copy(
                          getValues('databasePassword') as string,
                          'Postgres password',
                        );
                      }}
                      aria-label="Copy password"
                      className={
                        hasDatabasePasswordError ? 'invisible' : undefined
                      }
                    >
                      <CopyIcon className="h-4 w-4" />
                    </Button>
                  </TooltipTrigger>
                  <TooltipContent>Copy password</TooltipContent>
                </Tooltip>
              }
            />
          </SettingsCardContent>

          <SettingsCardFooter>
            <ButtonWithLoading
              type="submit"
              variant="destructive"
              disabled={!isDirty}
              loading={isSubmitting || resetPasswordLoading}
              className="w-full sm:w-auto"
            >
              Reset password
            </ButtonWithLoading>
          </SettingsCardFooter>
        </SettingsCard>
      </Form>
    </FormProvider>
  );
}

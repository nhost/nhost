import { useEffect } from 'react';
import { FormProvider, useForm } from 'react-hook-form';
import { Form } from '@/components/form/Form';
import {
  SettingsCard,
  SettingsCardFooter,
  SettingsCardHeader,
} from '@/components/layout/SettingsCard';
import { ButtonWithLoading } from '@/components/ui/v3/button';
import { FormField } from '@/components/ui/v3/form';
import { Switch } from '@/components/ui/v3/switch';
import { executeWithProjectToast } from '@/features/orgs/projects/common/utils/executeWithProjectToast';
import { useProject } from '@/features/orgs/projects/hooks/useProject';
import { useUpdateApplicationMutation } from '@/generated/graphql';

interface AutomaticDeploysFormValues {
  enabled: boolean;
}

// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
export default function AutomaticDeploysSettings() {
  const { project, refetch } = useProject();
  const [updateApp] = useUpdateApplicationMutation();

  const form = useForm<AutomaticDeploysFormValues>({
    reValidateMode: 'onSubmit',
    defaultValues: {
      enabled: project?.automaticDeploys ?? true,
    },
  });

  const { formState, reset } = form;

  useEffect(() => {
    if (project) {
      reset({ enabled: project.automaticDeploys ?? true });
    }
  }, [project?.automaticDeploys, reset, project]);

  const handleSubmit = async (values: AutomaticDeploysFormValues) => {
    const updateAppMutation = updateApp({
      variables: {
        appId: project?.id,
        app: {
          automaticDeploys: values.enabled,
        },
      },
    });

    await executeWithProjectToast(
      async () => {
        await updateAppMutation;
        form.reset(values);
        await refetch();
      },
      {
        loadingMessage: 'Updating automatic deploys setting...',
        successMessage: `Automatic deploys ${values.enabled ? 'enabled' : 'disabled'}.`,
        errorMessage:
          'An error occurred while updating the automatic deploys setting.',
      },
    );
  };

  return (
    <FormProvider {...form}>
      <Form onSubmit={handleSubmit}>
        <SettingsCard>
          <SettingsCardHeader
            title="Automatic Deploys"
            description="When enabled, commits pushed to the deployment branch will automatically trigger a deployment. When disabled, deployments must be triggered manually via the CLI or GitHub Actions."
            control={
              <FormField
                control={form.control}
                name="enabled"
                render={({ field }) => (
                  <Switch
                    checked={field.value}
                    onCheckedChange={field.onChange}
                    aria-label="Toggle Automatic Deploys"
                  />
                )}
              />
            }
            docsLink={{
              href: 'https://docs.nhost.io/platform/cloud/deployments',
              topic: 'Automatic Deploys',
            }}
          />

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

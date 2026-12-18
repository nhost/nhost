import { yupResolver } from '@hookform/resolvers/yup';
import { Plus, Trash } from 'lucide-react';
import { FormProvider, useFieldArray, useForm } from 'react-hook-form';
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
import { Button, ButtonWithLoading } from '@/components/ui/v3/button';
import { useIsPlatform } from '@/features/orgs/projects/common/hooks/useIsPlatform';
import { executeWithProjectToast } from '@/features/orgs/projects/common/utils/executeWithProjectToast';
import { useLocalMimirClient } from '@/features/orgs/projects/hooks/useLocalMimirClient';
import { useProject } from '@/features/orgs/projects/hooks/useProject';
import {
  useGetPostgresSettingsQuery,
  useUpdateConfigMutation,
} from '@/generated/graphql';

const MAX_CIDRS = 3;

const cidrRegex =
  /^((25[0-5]|2[0-4]\d|[01]?\d\d?)\.){3}(25[0-5]|2[0-4]\d|[01]?\d\d?)\/(3[0-2]|[12]?\d)$/;

const allowedCIDRsValidationSchema = Yup.object({
  cidrs: Yup.array()
    .of(
      Yup.object({
        value: Yup.string()
          .required('CIDR is required')
          .matches(cidrRegex, 'Must be a valid CIDR (e.g., 192.168.1.0/24)'),
      }),
    )
    .max(MAX_CIDRS, `Up to ${MAX_CIDRS} CIDRs are allowed`),
});

type AllowedCIDRsFormValues = Yup.InferType<
  typeof allowedCIDRsValidationSchema
>;

// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
export default function DatabaseAllowedCIDRs() {
  const { openDialog } = useDialog();
  const isPlatform = useIsPlatform();
  const localMimirClient = useLocalMimirClient();
  const { project } = useProject();

  const { data } = useGetPostgresSettingsQuery({
    variables: { appId: project?.id },
    fetchPolicy: 'cache-only',
  });

  const [updateConfig] = useUpdateConfigMutation({
    ...(!isPlatform ? { client: localMimirClient } : {}),
  });

  const enablePublicAccess =
    !!data?.config?.postgres?.resources?.enablePublicAccess;
  const allowedCIDRs = data?.config?.postgres?.resources?.allowedCIDRs ?? [];

  const form = useForm<AllowedCIDRsFormValues>({
    reValidateMode: 'onSubmit',
    defaultValues: {
      cidrs: allowedCIDRs.map((cidr) => ({ value: cidr })),
    },
    resolver: yupResolver(allowedCIDRsValidationSchema),
  });

  const { fields, append, remove } = useFieldArray({
    control: form.control,
    name: 'cidrs',
  });

  if (!enablePublicAccess) {
    return null;
  }

  async function handleSubmit(formValues: AllowedCIDRsFormValues) {
    const cidrValues =
      formValues.cidrs?.map((c) => c.value).filter(Boolean) ?? [];

    const updateConfigPromise = updateConfig({
      variables: {
        appId: project?.id,
        config: {
          postgres: {
            resources: {
              allowedCIDRs: cidrValues.length > 0 ? cidrValues : null,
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
        loadingMessage: 'Allowed CIDRs are being updated...',
        successMessage: 'Allowed CIDRs have been updated successfully.',
        errorMessage:
          'An error occurred while trying to update the allowed CIDRs.',
      },
    );
  }

  const { control, formState } = form;

  return (
    <FormProvider {...form}>
      <Form onSubmit={handleSubmit}>
        <SettingsCard>
          <SettingsCardHeader
            title="Allowed CIDRs"
            description="Restrict public access to your database to specific IP ranges. When no CIDRs are configured, all public IPs are allowed."
          />

          <SettingsCardContent>
            {fields.map((field, index) => (
              <div key={field.id} className="flex items-start gap-2">
                <FormInput
                  control={control}
                  name={`cidrs.${index}.value`}
                  placeholder="e.g., 192.168.1.0/24"
                  aria-label="Allowed CIDR"
                  containerClassName="flex-1"
                />
                <Button
                  type="button"
                  variant="subtle"
                  size="sm"
                  onClick={() => remove(index)}
                >
                  <Trash className="size-4" />
                </Button>
              </div>
            ))}
            {fields.length < MAX_CIDRS && (
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="justify-self-start"
                onClick={() => append({ value: '' })}
              >
                <Plus className="mr-1 size-4" />
                Add CIDR
              </Button>
            )}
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

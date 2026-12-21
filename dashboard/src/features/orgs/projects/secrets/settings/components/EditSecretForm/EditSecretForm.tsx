import { FormProvider, useForm } from 'react-hook-form';
import { useIsPlatform } from '@/features/orgs/projects/common/hooks/useIsPlatform';
import { executeWithProjectToast } from '@/features/orgs/projects/common/utils/executeWithProjectToast';
import { useLocalMimirClient } from '@/features/orgs/projects/hooks/useLocalMimirClient';
import { useProject } from '@/features/orgs/projects/hooks/useProject';
import type {
  BaseSecretFormProps,
  BaseSecretFormValues,
} from '@/features/orgs/projects/secrets/settings/components/BaseSecretForm';
import { BaseSecretForm } from '@/features/orgs/projects/secrets/settings/components/BaseSecretForm';
import {
  GetSecretsDocument,
  useUpdateSecretMutation,
} from '@/generated/graphql';
import type { Secret } from '@/types/application';
import type { MakeRequired } from '@/types/common';

export interface EditSecretFormProps
  extends Pick<BaseSecretFormProps, 'onCancel'> {
  /**
   * The secret to edit.
   */
  originalSecret: Secret;
  /**
   * Function to be called when the form is submitted.
   */
  onSubmit?: () => Promise<void>;
}

export default function EditSecretForm({
  originalSecret,
  onSubmit,
  ...props
}: EditSecretFormProps) {
  const isPlatform = useIsPlatform();
  const localMimirClient = useLocalMimirClient();

  const form = useForm<BaseSecretFormValues>({
    defaultValues: {
      name: originalSecret.name,
      value: '',
    },
  });

  const { project } = useProject();
  const [updateSecret] = useUpdateSecretMutation({
    refetchQueries: [GetSecretsDocument],
    ...(!isPlatform ? { client: localMimirClient } : {}),
  });

  async function handleSubmit({
    name,
    value,
  }: MakeRequired<BaseSecretFormValues, 'value'>) {
    const updateSecretPromise = updateSecret({
      variables: {
        appId: project?.id,
        secret: {
          name,
          value,
        },
      },
    });

    try {
      await executeWithProjectToast(
        async () => {
          await updateSecretPromise;
          onSubmit?.();
        },
        {
          loadingMessage: 'Updating secret...',
          successMessage: 'Secret has been updated successfully.',
          errorMessage: 'An error occurred while updating the secret.',
        },
      );
    } catch (error) {
      console.error(error);
    }
  }

  return (
    <FormProvider {...form}>
      <BaseSecretForm
        mode="edit"
        submitButtonText="Replace"
        onSubmit={handleSubmit}
        {...props}
      />
    </FormProvider>
  );
}

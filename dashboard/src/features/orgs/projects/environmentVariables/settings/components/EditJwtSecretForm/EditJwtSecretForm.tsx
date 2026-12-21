import { yupResolver } from '@hookform/resolvers/yup';
import { useEffect } from 'react';
import { FormProvider, useForm } from 'react-hook-form';
import * as Yup from 'yup';
import { useDialog } from '@/components/common/DialogProvider';
import { Form } from '@/components/form/Form';
import { Button, ButtonWithLoading } from '@/components/ui/v3/button';
import {
  FormControl,
  FormField,
  FormItem,
  FormMessage,
} from '@/components/ui/v3/form';
import { Textarea } from '@/components/ui/v3/textarea';
import { useIsPlatform } from '@/features/orgs/projects/common/hooks/useIsPlatform';
import { executeWithProjectToast } from '@/features/orgs/projects/common/utils/executeWithProjectToast';
import { useLocalMimirClient } from '@/features/orgs/projects/hooks/useLocalMimirClient';
import { useProject } from '@/features/orgs/projects/hooks/useProject';
import {
  GetEnvironmentVariablesDocument,
  useUpdateConfigMutation,
} from '@/generated/graphql';
import type { DialogFormProps } from '@/types/common';

export interface EditJwtSecretFormProps extends DialogFormProps {
  /**
   * Initial JWT secret.
   */
  jwtSecret: string;
  /**
   * Determines whether the form is disabled.
   */
  disabled?: boolean;
  /**
   * Submit button text.
   *
   * @default 'Save'
   */
  submitButtonText?: string;
  /**
   * Function to be called when the form is submitted.
   */
  onSubmit?: () => void;
  /**
   * Function to be called when the operation is cancelled.
   */
  onCancel?: VoidFunction;
}

const validationSchema = Yup.object({
  jwtSecret: Yup.string()
    .nullable()
    .required('This field is required.')
    .test('isJson', 'This is not a valid JSON.', (value) => {
      try {
        JSON.parse(value);
        return true;
      } catch {
        return false;
      }
    }),
});

export type EditJwtSecretFormValues = Yup.InferType<typeof validationSchema>;

// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
export default function EditJwtSecretForm({
  disabled,
  jwtSecret,
  onSubmit,
  onCancel,
  submitButtonText = 'Save',
  location,
}: EditJwtSecretFormProps) {
  const isPlatform = useIsPlatform();
  const localMimirClient = useLocalMimirClient();
  const { project } = useProject();
  const [updateConfig] = useUpdateConfigMutation({
    refetchQueries: [GetEnvironmentVariablesDocument],
    ...(!isPlatform ? { client: localMimirClient } : {}),
  });

  const { onDirtyStateChange } = useDialog();
  const form = useForm<EditJwtSecretFormValues>({
    defaultValues: {
      jwtSecret,
    },
    resolver: yupResolver(validationSchema),
  });

  const {
    control,
    formState: { dirtyFields, isSubmitting },
  } = form;
  const isDirty = Object.keys(dirtyFields).length > 0;

  useEffect(() => {
    onDirtyStateChange(isDirty, location);
  }, [isDirty, location, onDirtyStateChange]);

  async function handleSubmit(values: EditJwtSecretFormValues) {
    const parsedJwtSecret = JSON.parse(values.jwtSecret);
    const isArray = Array.isArray(parsedJwtSecret);

    const updateConfigPromise = updateConfig({
      variables: {
        appId: project?.id,
        config: {
          hasura: {
            jwtSecrets: isArray ? parsedJwtSecret : [parsedJwtSecret],
          },
        },
      },
    });

    await executeWithProjectToast(
      async () => {
        await updateConfigPromise;
        onSubmit?.();
      },
      {
        loadingMessage: 'Updating JWT secret...',
        successMessage: 'JWT secret has been updated successfully.',
        errorMessage: 'An error occurred while updating the JWT secret.',
      },
    );
  }

  return (
    <FormProvider {...form}>
      <Form
        onSubmit={handleSubmit}
        className="flex flex-auto flex-col content-between overflow-hidden pb-12"
      >
        <div className="flex-auto overflow-y-auto px-12">
          <FormField
            control={control}
            name="jwtSecret"
            render={({ field }) => (
              <FormItem>
                <FormControl>
                  <Textarea
                    {...field}
                    autoFocus={!disabled}
                    disabled={disabled}
                    aria-label="JWT Secret"
                    rows={4}
                    className="font-mono"
                  />
                </FormControl>
                <FormMessage />
              </FormItem>
            )}
          />
        </div>

        <div className="flex flex-shrink-0 flex-col-reverse gap-2 px-12 pt-12 sm:flex-row sm:justify-end">
          <Button
            type="button"
            variant="outline"
            onClick={onCancel}
            tabIndex={isDirty ? -1 : 0}
            autoFocus={disabled}
          >
            {disabled ? 'Close' : 'Cancel'}
          </Button>

          {!disabled && (
            <ButtonWithLoading
              loading={isSubmitting}
              disabled={isSubmitting}
              type="submit"
            >
              {submitButtonText}
            </ButtonWithLoading>
          )}
        </div>
      </Form>
    </FormProvider>
  );
}

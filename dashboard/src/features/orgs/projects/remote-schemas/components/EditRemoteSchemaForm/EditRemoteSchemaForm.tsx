import { zodResolver } from '@hookform/resolvers/zod';
import { useRouter } from 'next/router';
import { useForm } from 'react-hook-form';
import { Form } from '@/components/ui/v3/form';
import { useGetMetadataResourceVersion } from '@/features/orgs/projects/common/hooks/useGetMetadataResourceVersion';
import { executeWithProjectToast } from '@/features/orgs/projects/common/utils/executeWithProjectToast';
import BaseRemoteSchemaForm, {
  type BaseRemoteSchemaFormProps,
  type BaseRemoteSchemaFormValues,
  baseRemoteSchemaValidationSchema,
} from '@/features/orgs/projects/remote-schemas/components/BaseRemoteSchemaForm/BaseRemoteSchemaForm';
import { useUpdateRemoteSchemaMutation } from '@/features/orgs/projects/remote-schemas/hooks/useUpdateRemoteSchemaMutation';
import { DEFAULT_REMOTE_SCHEMA_TIMEOUT_SECONDS } from '@/features/orgs/projects/remote-schemas/utils/constants';
import { isRemoteSchemaFromUrlDefinition } from '@/features/orgs/projects/remote-schemas/utils/guards';
import type {
  Headers,
  RemoteSchemaInfo,
} from '@/utils/hasura-api/generated/schemas';
import EditGraphQLCustomizations from './sections/EditGraphQLCustomizations';

export interface EditRemoteSchemaFormProps
  extends Pick<BaseRemoteSchemaFormProps, 'onCancel' | 'location'> {
  /**
   * Remote schema to be edited.
   */
  originalSchema: RemoteSchemaInfo;
  /**
   * Function to be called when the form is submitted.
   */
  onSubmit?: () => Promise<unknown>;
}

// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
export default function EditRemoteSchemaForm({
  originalSchema,
  onSubmit,
  ...props
}: EditRemoteSchemaFormProps) {
  const router = useRouter();

  const { data: resourceVersion } = useGetMetadataResourceVersion();

  const { mutateAsync: updateRemoteSchema } = useUpdateRemoteSchemaMutation();

  const form = useForm<BaseRemoteSchemaFormValues>({
    defaultValues: {
      name: originalSchema.name,
      comment: originalSchema.comment,
      definition: {
        url: isRemoteSchemaFromUrlDefinition(originalSchema.definition)
          ? originalSchema.definition.url
          : originalSchema.definition.url_from_env,
        forward_client_headers:
          originalSchema.definition.forward_client_headers ?? false,
        headers: originalSchema.definition.headers ?? [],
        timeout_seconds:
          originalSchema.definition.timeout_seconds ??
          DEFAULT_REMOTE_SCHEMA_TIMEOUT_SECONDS,
        customization: originalSchema.definition?.customization ?? {
          root_fields_namespace: '',
          type_names: {},
          field_names: [],
        },
      },
    },
    shouldUnregister: true,
    reValidateMode: 'onSubmit',
    resolver: zodResolver(baseRemoteSchemaValidationSchema),
  });

  async function handleSubmit(values: BaseRemoteSchemaFormValues) {
    const headers: Headers = values.definition.headers
      ?.map((header) => {
        if (header.value_from_env) {
          return {
            name: header.name,
            value_from_env: header.value_from_env,
          };
        }
        if (header.value) {
          return {
            name: header.name,
            value: header.value,
          };
        }
        return null;
      })
      .filter(Boolean) as Headers;

    const remoteSchema: RemoteSchemaInfo = {
      ...originalSchema,
      name: values.name,
      comment: values.comment,
      definition: {
        ...values.definition,
        headers,
      },
    };

    await executeWithProjectToast(
      async () => {
        try {
          await updateRemoteSchema({
            originalRemoteSchema: originalSchema,
            updatedRemoteSchema: remoteSchema,
            resourceVersion,
          });

          await onSubmit?.();

          await router.push(
            `/orgs/${router.query.orgSlug}/projects/${router.query.appSubdomain}/graphql/remote-schemas/${values.name}`,
          );
        } catch (error) {
          if (
            typeof error === 'object' &&
            error !== null &&
            'code' in error &&
            error.code === 'invalid-configuration'
          ) {
            throw new Error('cannot continue due to new inconsistent metadata');
          }
          throw error;
        }
      },
      {
        loadingMessage: 'Updating remote schema...',
        successMessage: 'The remote schema has been updated successfully.',
        errorMessage: 'An error occurred while updating the remote schema.',
      },
    );
  }

  return (
    <Form {...form}>
      <BaseRemoteSchemaForm
        submitButtonText="Save"
        onSubmit={handleSubmit}
        nameInputDisabled
        graphQLCustomizationsSlot={
          <EditGraphQLCustomizations remoteSchemaName={originalSchema.name} />
        }
        {...props}
      />
    </Form>
  );
}

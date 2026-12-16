import { Pencil } from 'lucide-react';
import { useMemo, useState } from 'react';
import { Button } from '@/components/ui/v3/button';
import { useGetMetadataResourceVersion } from '@/features/orgs/projects/common/hooks/useGetMetadataResourceVersion';
import { executeWithProjectToast } from '@/features/orgs/projects/common/utils/executeWithProjectToast';
import { BaseRelationshipDialog } from '@/features/orgs/projects/database/dataGrid/components/BaseRelationshipDialog';
import type { BaseRelationshipFormValues } from '@/features/orgs/projects/database/dataGrid/components/BaseRelationshipDialog/BaseRelationshipFormTypes';
import { useCreateRemoteRelationshipMutation } from '@/features/orgs/projects/database/dataGrid/hooks/useCreateRemoteRelationshipMutation';
import { isTableRelationshipFormValues } from '@/features/orgs/projects/database/dataGrid/types/relationships/guards';
import parseRemoteRelationshipFormDefaultValues from '@/features/orgs/projects/database/dataGrid/utils/parseRemoteRelationshipFormDefaultValues/parseRemoteRelationshipFormDefaultValues';
import { prepareRemoteSchemaRelationshipDTO } from '@/features/orgs/projects/database/dataGrid/utils/prepareRemoteSchemaRelationshipDTO';
import { prepareRemoteSourceRelationshipDTO } from '@/features/orgs/projects/database/dataGrid/utils/prepareRemoteSourceRelationshipDTO';
import type { RemoteRelationshipDefinition } from '@/utils/hasura-api/generated/schemas';
import { triggerToast } from '@/utils/toast';

export interface EditRemoteRelationshipButtonProps {
  source: string;
  schema: string;
  tableName: string;
  relationshipName: string;
  relationshipDefinition: RemoteRelationshipDefinition;
}

// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
export default function EditRemoteRelationshipButton({
  source,
  schema,
  tableName,
  relationshipDefinition,
  relationshipName,
}: EditRemoteRelationshipButtonProps) {
  const [open, setOpen] = useState(false);

  const { data: resourceVersion } = useGetMetadataResourceVersion();
  const { mutateAsync: createRemoteRelationship } =
    useCreateRemoteRelationshipMutation();

  const initialValues = useMemo(
    () =>
      parseRemoteRelationshipFormDefaultValues({
        definition: relationshipDefinition,
        relationshipName,
        schema,
        tableName,
        source,
      }),
    [relationshipDefinition, relationshipName, schema, tableName, source],
  );

  const handleUpdateRemoteRelationship = async (
    values: BaseRelationshipFormValues,
  ) => {
    if (!resourceVersion) {
      triggerToast('Metadata is not ready yet. Please try again in a moment.');
      return;
    }

    const args = isTableRelationshipFormValues(values)
      ? prepareRemoteSourceRelationshipDTO(values)
      : prepareRemoteSchemaRelationshipDTO(values);

    await executeWithProjectToast(
      async () => {
        await createRemoteRelationship({
          resourceVersion,
          args,
        });
        setOpen(false);
      },
      {
        loadingMessage: 'Saving relationship...',
        successMessage: 'Relationship updated successfully.',
        errorMessage: 'Failed to update relationship.',
      },
    );
  };

  return (
    <>
      <Button
        type="button"
        variant="subtle"
        size="icon"
        onClick={() => setOpen(true)}
      >
        <Pencil className="size-4" />
      </Button>

      <BaseRelationshipDialog
        open={open}
        setOpen={setOpen}
        source={source}
        schema={schema}
        tableName={tableName}
        dialogTitle="Edit Relationship"
        dialogDescription="Update the selected remote relationship."
        submitButtonText="Save Changes"
        initialValues={initialValues}
        onSubmit={handleUpdateRemoteRelationship}
        isEditing
      />
    </>
  );
}

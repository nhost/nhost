import { zodResolver } from '@hookform/resolvers/zod';
import { useEffect, useMemo, useState } from 'react';
import { useForm } from 'react-hook-form';
import { z } from 'zod';
import { FormInput } from '@/components/form/FormInput';
import { Button, ButtonWithLoading } from '@/components/ui/v3/button';
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/v3/dialog';
import { Form } from '@/components/ui/v3/form';
import { useGetMetadataResourceVersion } from '@/features/orgs/projects/common/hooks/useGetMetadataResourceVersion';
import { executeWithProjectToast } from '@/features/orgs/projects/common/utils/executeWithProjectToast';
import { getGraphQLIdentifierSchema } from '@/features/orgs/projects/common/utils/getGraphQLIdentifierSchema';
import { useCreateRelationshipMutation } from '@/features/orgs/projects/database/dataGrid/hooks/useCreateRelationshipMutation';
import { normalizeColumns } from '@/features/orgs/projects/database/dataGrid/utils/normalizeColumns';
import { prepareSuggestedRelationshipDTO } from '@/features/orgs/projects/database/dataGrid/utils/prepareSuggestedRelationshipDTO';
import type {
  CreateLocalRelationshipArgs,
  SuggestedArrayRelationship,
  SuggestedObjectRelationship,
} from '@/utils/hasura-api/generated/schemas';

interface AddSuggestedRelationshipDialogProps {
  /**
   * Source where the relationship will be created.
   *
   * @default 'default'
   */
  source?: string;
  /**
   * Schema where the new relationship will be created.
   */
  schema: string;
  /**
   * Table where the new relationship will be created.
   */
  tableName: string;
  /**
   * Default name of the relationship.
   */
  defaultRelationshipName: string;
  /**
   * Suggested relationship to be transformed into a tracked relationship.
   */
  suggestion: SuggestedObjectRelationship | SuggestedArrayRelationship;
}

type AddSuggestedRelationshipFormValues = z.infer<typeof validationSchema>;

const validationSchema = z.object({
  relationshipName: getGraphQLIdentifierSchema('Relationship name'),
});

// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
export default function AddSuggestedRelationshipDialog({
  source = 'default',
  schema,
  tableName,
  suggestion,
  defaultRelationshipName,
}: AddSuggestedRelationshipDialogProps) {
  const [open, setOpen] = useState(false);
  const { data: resourceVersion } = useGetMetadataResourceVersion();

  const { mutateAsync: createRelationship, isPending: isCreatingRelationship } =
    useCreateRelationshipMutation();

  const relationshipForm = useForm<AddSuggestedRelationshipFormValues>({
    defaultValues: {
      relationshipName: defaultRelationshipName,
    },
    resolver: zodResolver(validationSchema),
  });

  const { control, handleSubmit, reset, setError, clearErrors, formState } =
    relationshipForm;

  const isSubmitting = isCreatingRelationship || formState.isSubmitting;

  const relationshipSummary = useMemo(() => {
    const fromTable = suggestion.from?.table;
    const toTable = suggestion.to?.table;

    if (!fromTable || !toTable) {
      return '';
    }

    const fromColumns = normalizeColumns(suggestion.from?.columns);
    const toColumns = normalizeColumns(suggestion.to?.columns);

    const fromColumnsStr =
      fromColumns.length > 0 ? ` / ${fromColumns.join(', ')}` : '';
    const toColumnsStr =
      toColumns.length > 0 ? ` / ${toColumns.join(', ')}` : '';

    return `${fromTable.schema}.${fromTable.name}${fromColumnsStr} → ${toTable.schema}.${toTable.name}${toColumnsStr}`;
  }, [suggestion]);

  useEffect(() => {
    if (!open) {
      return undefined;
    }

    reset({ relationshipName: defaultRelationshipName });
    clearErrors('relationshipName');
  }, [open, defaultRelationshipName, reset, clearErrors]);

  const handleClose = (nextOpen: boolean) => {
    if (!nextOpen) {
      clearErrors('relationshipName');
    }

    setOpen(nextOpen);
  };

  const handleCreateRelationship = async ({
    relationshipName,
  }: AddSuggestedRelationshipFormValues) => {
    if (!suggestion) {
      setError('relationshipName', {
        type: 'manual',
        message: 'No suggestion selected.',
      });
      return;
    }

    if (!resourceVersion) {
      setError('relationshipName', {
        type: 'manual',
        message: 'Metadata is not ready yet. Please try again in a moment.',
      });
      return;
    }

    const baseTable = suggestion.from?.table ?? {
      schema,
      name: tableName,
    };

    if (!baseTable.schema || !baseTable.name) {
      setError('relationshipName', {
        type: 'manual',
        message: 'Missing table information for the relationship.',
      });
      return;
    }

    let args: CreateLocalRelationshipArgs;
    const type =
      suggestion.type === 'array'
        ? 'pg_create_array_relationship'
        : 'pg_create_object_relationship';
    try {
      args = prepareSuggestedRelationshipDTO({
        baseTable,
        relationshipName,
        source,
        suggestion,
      });
    } catch (error) {
      setError('relationshipName', {
        type: 'manual',
        message:
          error instanceof Error
            ? error.message
            : 'An error occurred while preparing the relationship.',
      });
      return;
    }

    await executeWithProjectToast(
      async () => {
        await createRelationship({
          resourceVersion,
          args,
          type,
        });
      },
      {
        loadingMessage: 'Creating relationship...',
        successMessage: 'Relationship created successfully.',
        errorMessage: 'An error occurred while creating the relationship.',
      },
    );

    handleClose(false);
  };

  return (
    <>
      <Button size="sm" onClick={() => setOpen(true)}>
        Add
      </Button>
      <Dialog open={open} onOpenChange={handleClose}>
        <DialogContent
          className="p-12 sm:max-w-xl"
          hideCloseButton
          disableOutsideClick={isSubmitting}
          onEscapeKeyDown={(e) => e.stopPropagation()}
        >
          <DialogHeader>
            <DialogTitle className="text-foreground text-xl leading-7 tracking-normal">
              Add Suggested Relationship
            </DialogTitle>
            <DialogDescription>
              Review the relationship details and confirm to add it to your
              metadata.
            </DialogDescription>
          </DialogHeader>

          <p className="text-foreground text-sm">
            Type:{' '}
            <span className="font-normal text-foreground">
              {suggestion.type === 'array' ? 'Array' : 'Object'} Relationship
            </span>
          </p>

          <p className="rounded-md bg-muted px-3 py-2 text-muted-foreground text-sm">
            {relationshipSummary}
          </p>

          <Form {...relationshipForm}>
            <form
              onSubmit={handleSubmit(handleCreateRelationship)}
              className="flex flex-col gap-4 text-foreground"
            >
              <FormInput
                control={control}
                name="relationshipName"
                label="Relationship Name"
                containerClassName="mt-0"
                autoFocus
              />

              <DialogFooter className="mt-8">
                <DialogClose asChild>
                  <Button variant="outline" type="button">
                    Cancel
                  </Button>
                </DialogClose>

                <ButtonWithLoading
                  type="submit"
                  loading={isSubmitting}
                  disabled={isSubmitting}
                >
                  Create Relationship
                </ButtonWithLoading>
              </DialogFooter>
            </form>
          </Form>
        </DialogContent>
      </Dialog>
    </>
  );
}

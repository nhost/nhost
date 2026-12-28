// biome-ignore lint/style/noExcessiveLinesPerFile: existing violation; split this file when you change it. Never add new suppressions for this rule.
import { zodResolver } from '@hookform/resolvers/zod';
import { ArrowRight, Plus, Trash2 } from 'lucide-react';
import { type Ref, useImperativeHandle, useRef, useState } from 'react';
import { useFieldArray, useForm, useWatch } from 'react-hook-form';
import { z } from 'zod';
import { DiscardChangesDialog } from '@/components/common/DiscardChangesDialog';
import { FormInput } from '@/components/form/FormInput';
import { FormSelect } from '@/components/form/FormSelect';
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
import { SelectItem, SelectSeparator } from '@/components/ui/v3/select';
import { getGraphQLIdentifierSchema } from '@/features/orgs/projects/common/utils/getGraphQLIdentifierSchema';
import type { NativeQueryRelationshipKind } from '@/features/orgs/projects/database/native-queries/types';
import {
  columnMappingToFieldMappings,
  hasNativeQueryRelationshipName,
} from '@/features/orgs/projects/database/native-queries/utils/updateNativeQueryRelationship';
import type {
  LogicalModelItem,
  NativeQueryItem,
  NativeQueryRelationship,
  NativeQueryRelationshipUsingNativeQuery,
} from '@/utils/hasura-api/generated/schemas';

function createRelationshipSchema(
  query: NativeQueryItem,
  originalName?: string,
) {
  return z
    .object({
      name: getGraphQLIdentifierSchema(
        'Relationship name',
        'Relationship name is required.',
      ),
      kind: z.enum(['object', 'array']),
      remoteNativeQuery: z.string().min(1, 'Select a target native query.'),
      fieldMappings: z
        .array(
          z.object({
            sourceField: z.string().min(1, 'Select a source field.'),
            targetField: z.string().min(1, 'Select a target field.'),
          }),
        )
        .min(1, 'Add at least one field mapping.'),
      insertionOrder: z.enum(['before_parent', 'after_parent']).nullable(),
    })
    .superRefine((values, context) => {
      if (hasNativeQueryRelationshipName(query, values.name, originalName)) {
        context.addIssue({
          code: z.ZodIssueCode.custom,
          path: ['name'],
          message: 'A relationship with this name already exists.',
        });
      }

      const sourceFields = new Set<string>();
      values.fieldMappings.forEach((mapping, index) => {
        if (sourceFields.has(mapping.sourceField)) {
          context.addIssue({
            code: z.ZodIssueCode.custom,
            path: ['fieldMappings', index, 'sourceField'],
            message: 'Source fields must be unique.',
          });
        }
        sourceFields.add(mapping.sourceField);
      });
    });
}

export type RelationshipFormValues = z.infer<
  ReturnType<typeof createRelationshipSchema>
>;

interface EditableRelationshipWithKind {
  relationship: NativeQueryRelationship & {
    using: NativeQueryRelationshipUsingNativeQuery;
  };
  kind: NativeQueryRelationshipKind;
}

export interface RelationshipFormDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  query: NativeQueryItem;
  queries: NativeQueryItem[];
  models: LogicalModelItem[];
  relationship?: EditableRelationshipWithKind;
  onSubmit: (values: RelationshipFormValues) => Promise<void>;
}

const emptyValues: RelationshipFormValues = {
  name: '',
  kind: 'object',
  remoteNativeQuery: '',
  fieldMappings: [],
  insertionOrder: null,
};

interface RelationshipFormHandle {
  requestClose: () => void;
}

interface RelationshipFormProps {
  ref: Ref<RelationshipFormHandle>;
  query: NativeQueryItem;
  queries: NativeQueryItem[];
  models: LogicalModelItem[];
  relationship?: EditableRelationshipWithKind;
  onSubmit: (values: RelationshipFormValues) => Promise<void>;
  onClose: () => void;
}

// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
function RelationshipForm({
  ref,
  query,
  queries,
  models,
  relationship,
  onSubmit,
  onClose,
}: RelationshipFormProps) {
  const form = useForm<RelationshipFormValues>({
    resolver: zodResolver(
      createRelationshipSchema(query, relationship?.relationship.name),
    ),
    defaultValues: relationship
      ? {
          name: relationship.relationship.name,
          kind: relationship.kind,
          remoteNativeQuery:
            relationship.relationship.using.remote_native_query,
          fieldMappings: columnMappingToFieldMappings(
            relationship.relationship.using.column_mapping,
          ),
          insertionOrder:
            relationship.relationship.using.insertion_order ?? null,
        }
      : emptyValues,
  });
  const { control } = form;
  const { isSubmitting, isDirty, errors } = form.formState;
  const [showDiscardDialog, setShowDiscardDialog] = useState(false);

  const { fields, append, remove } = useFieldArray({
    control,
    name: 'fieldMappings',
  });
  const targetName = useWatch({ control, name: 'remoteNativeQuery' });
  const watchedMappings = useWatch({ control, name: 'fieldMappings' }) ?? [];

  const sourceModel = models.find((model) => model.name === query.returns);
  const sourceFieldNames = sourceModel?.fields.map((field) => field.name) ?? [];
  const targetQuery = queries.find(
    (item) => item.root_field_name === targetName,
  );
  const targetModel = models.find(
    (model) => model.name === targetQuery?.returns,
  );
  const targetFieldNames = targetModel?.fields.map((field) => field.name) ?? [];

  const selectedSourceFields = new Set(
    watchedMappings
      .map((mapping) => mapping?.sourceField)
      .filter(Boolean) as string[],
  );
  const firstUnusedSourceField =
    sourceFieldNames.find((name) => !selectedSourceFields.has(name)) ?? '';
  const allSourceFieldsSelected =
    sourceFieldNames.length > 0 &&
    sourceFieldNames.every((name) => selectedSourceFields.has(name));

  const fieldMappingsError =
    errors.fieldMappings?.root?.message ?? errors.fieldMappings?.message;

  useImperativeHandle(ref, () => ({
    requestClose: () => {
      if (isSubmitting) {
        return;
      }
      if (isDirty) {
        setShowDiscardDialog(true);
        return;
      }
      onClose();
    },
  }));

  return (
    <>
      <Form {...form}>
        <form
          className="flex flex-col gap-5"
          onSubmit={form.handleSubmit((values) => onSubmit(values))}
        >
          <FormInput
            control={control}
            name="name"
            label="Relationship Name"
            placeholder="Name..."
            autoFocus
            autoComplete="off"
          />

          <div className="grid gap-4 sm:grid-cols-2">
            <FormSelect
              control={control}
              name="remoteNativeQuery"
              label="Target Native Query"
              placeholder="Select a query"
              transform={{
                in: (storedValue: string) => storedValue,
                out: (selectedValue: string) => {
                  form.setValue('fieldMappings', [], { shouldDirty: true });
                  return selectedValue;
                },
              }}
            >
              {queries.map((item) => (
                <SelectItem
                  key={item.root_field_name}
                  value={item.root_field_name}
                >
                  {item.root_field_name}
                </SelectItem>
              ))}
            </FormSelect>

            <FormSelect control={control} name="kind" label="Relationship Type">
              <SelectItem value="object">Object Relationship</SelectItem>
              <SelectItem value="array">Array Relationship</SelectItem>
            </FormSelect>
          </div>

          <div className="space-y-2 rounded-md border p-4">
            <div className="grid grid-cols-12 items-center gap-2 font-semibold text-muted-foreground text-sm">
              <span className="col-span-5">Source fields</span>
              <div className="col-span-2 flex justify-center">
                <ArrowRight className="h-4 w-4" />
              </div>
              <span className="col-span-5 text-right">Target fields</span>
            </div>
            <SelectSeparator />
            <div className="space-y-3">
              {fields.map((mapping, index) => (
                <div
                  key={mapping.id}
                  className="grid grid-cols-12 items-center gap-2"
                >
                  <FormSelect
                    control={control}
                    name={`fieldMappings.${index}.sourceField`}
                    placeholder="Select source field"
                    label={
                      <span className="sr-only">Source field {index + 1}</span>
                    }
                    containerClassName="col-span-5"
                  >
                    {sourceFieldNames.map((fieldName) => (
                      <SelectItem
                        key={fieldName}
                        value={fieldName}
                        disabled={
                          selectedSourceFields.has(fieldName) &&
                          watchedMappings[index]?.sourceField !== fieldName
                        }
                      >
                        {fieldName}
                      </SelectItem>
                    ))}
                    {sourceFieldNames.length === 0 && (
                      <SelectItem disabled value="__no-source-fields">
                        No fields available
                      </SelectItem>
                    )}
                  </FormSelect>

                  <div className="col-span-2 flex justify-center">
                    <ArrowRight className="h-4 w-4 text-muted-foreground" />
                  </div>

                  <FormSelect
                    control={control}
                    name={`fieldMappings.${index}.targetField`}
                    placeholder="Select target field"
                    label={
                      <span className="sr-only">Target field {index + 1}</span>
                    }
                    containerClassName="col-span-4 col-start-8"
                    disabled={!targetModel}
                  >
                    {targetFieldNames.map((fieldName) => (
                      <SelectItem key={fieldName} value={fieldName}>
                        {fieldName}
                      </SelectItem>
                    ))}
                    {targetFieldNames.length === 0 && (
                      <SelectItem disabled value="__no-target-fields">
                        No fields available
                      </SelectItem>
                    )}
                  </FormSelect>

                  <Button
                    type="button"
                    variant="subtle"
                    size="icon"
                    className="col-span-1"
                    aria-label={`Remove mapping ${index + 1}`}
                    onClick={() => remove(index)}
                  >
                    <Trash2 className="h-4 w-4" />
                  </Button>
                </div>
              ))}

              <div className="flex justify-start">
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  className="flex items-center gap-2"
                  onClick={() =>
                    append({
                      sourceField: firstUnusedSourceField,
                      targetField: targetFieldNames[0] ?? '',
                    })
                  }
                  disabled={
                    sourceFieldNames.length === 0 ||
                    targetFieldNames.length === 0 ||
                    allSourceFieldsSelected
                  }
                >
                  <Plus className="h-4 w-4" /> Add New Mapping
                </Button>
              </div>

              {fieldMappingsError && (
                <p className="font-medium text-destructive text-sm">
                  {fieldMappingsError}
                </p>
              )}
            </div>
          </div>

          <DialogFooter className="mt-8">
            <DialogClose asChild>
              <Button variant="outline">Cancel</Button>
            </DialogClose>
            <ButtonWithLoading type="submit" loading={isSubmitting}>
              {relationship ? 'Save Changes' : 'Create Relationship'}
            </ButtonWithLoading>
          </DialogFooter>
        </form>
      </Form>

      <DiscardChangesDialog
        open={showDiscardDialog}
        onOpenChange={setShowDiscardDialog}
        onDiscardChanges={() => {
          setShowDiscardDialog(false);
          onClose();
        }}
      />
    </>
  );
}

export default function RelationshipFormDialog({
  open,
  onOpenChange,
  query,
  queries,
  models,
  relationship,
  onSubmit,
}: RelationshipFormDialogProps) {
  const formRef = useRef<RelationshipFormHandle>(null);

  const handleOpenChange = (nextOpen: boolean) => {
    if (nextOpen) {
      return;
    }
    formRef.current?.requestClose();
  };

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogContent
        className="max-h-[90vh] overflow-y-auto p-12 text-foreground sm:max-w-[720px]"
        hideCloseButton
        onEscapeKeyDown={(event) => event.stopPropagation()}
      >
        <DialogHeader>
          <DialogTitle className="text-xl leading-7 tracking-normal">
            {relationship ? 'Edit Relationship' : 'Create Relationship'}
          </DialogTitle>
          <DialogDescription>
            Map fields from this query to fields returned by a target query.
          </DialogDescription>
        </DialogHeader>
        <RelationshipForm
          ref={formRef}
          query={query}
          queries={queries}
          models={models}
          relationship={relationship}
          onSubmit={onSubmit}
          onClose={() => onOpenChange(false)}
        />
      </DialogContent>
    </Dialog>
  );
}

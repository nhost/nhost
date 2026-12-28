import { zodResolver } from '@hookform/resolvers/zod';
import { Anchor, InfoIcon } from 'lucide-react';
import { useForm } from 'react-hook-form';
import { z } from 'zod';
import { FormCombobox } from '@/components/form/FormCombobox';
import { Button } from '@/components/ui/v3/button';
import {
  Form,
  FormControl,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/v3/form';
import { Input } from '@/components/ui/v3/input';
import { Spinner } from '@/components/ui/v3/spinner';
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/v3/tooltip';
import { useGetRemoteSchemas } from '@/features/orgs/projects/remote-schemas/hooks/useGetRemoteSchemas';
import { useIntrospectRemoteSchemaQuery } from '@/features/orgs/projects/remote-schemas/hooks/useIntrospectRemoteSchemaQuery';
import getQueryTypeFields from '@/features/orgs/projects/remote-schemas/utils/getQueryTypeFields';
import getSourceTypes from '@/features/orgs/projects/remote-schemas/utils/getSourceTypes';
import { cn } from '@/lib/utils';
import SchemaToArgumentMapSelector from './SchemaToArgumentMapSelector';
import SourceTypeCombobox from './SourceTypeCombobox';
import TargetRemoteSchemaCombobox from './TargetRemoteSchemaCombobox';
import TargetRemoteSchemaFieldCombobox from './TargetRemoteSchemaFieldCombobox';

export interface RemoteSchemaRelationshipFormProps {
  sourceSchema: string;
  onSubmit: (values: RemoteSchemaRelationshipFormValues) => void;
  onCancel?: () => void;
  submitButtonText?: string;
  defaultValues?: RemoteSchemaRelationshipFormValues;
  /**
   * Whether the name input should be disabled.
   */
  nameInputDisabled?: boolean;
}

export type RemoteSchemaRelationshipFormValues = z.infer<typeof formSchema>;

const formSchema = z.object({
  name: z.string().min(1, { message: 'Relationship name is required' }),
  sourceRemoteSchema: z
    .string()
    .min(1, { message: 'Source remote schema is required' }),

  targetRemoteSchema: z
    .string()
    .min(1, { message: 'Target remote schema is required' }),
  targetField: z.string().min(1, { message: 'Target field is required' }),
  sourceType: z.string().min(1, { message: 'Source type is required' }),
  mappings: z.array(
    z.object({
      argument: z.string().min(1, { message: 'Argument is required' }),
      type: z.enum(['sourceTypeField', 'staticValue']),
      value: z.string().min(1, { message: 'Value is required' }),
    }),
  ),
});

// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
export default function RemoteSchemaRelationshipForm({
  sourceSchema,
  onSubmit,
  submitButtonText,
  onCancel,
  defaultValues,
  nameInputDisabled,
}: RemoteSchemaRelationshipFormProps) {
  const form = useForm<RemoteSchemaRelationshipFormValues>({
    resolver: zodResolver(formSchema),
    defaultValues: {
      name: defaultValues?.name || '',
      sourceRemoteSchema: defaultValues?.sourceRemoteSchema || sourceSchema,
      targetRemoteSchema: defaultValues?.targetRemoteSchema || '',
      sourceType: defaultValues?.sourceType || '',
      targetField: defaultValues?.targetField || '',
      mappings: defaultValues?.mappings || [],
    },
  });

  const { isSubmitting } = form.formState;

  const { data: remoteSchemas, status: remoteSchemasQueryStatus } =
    useGetRemoteSchemas();

  const { data: sourceIntrospectionData } = useIntrospectRemoteSchemaQuery(
    sourceSchema,
    {
      queryOptions: {
        enabled: !!sourceSchema,
      },
    },
  );

  const targetRemoteSchemaValue = form.watch('targetRemoteSchema');

  const { data: targetIntrospectionData } = useIntrospectRemoteSchemaQuery(
    targetRemoteSchemaValue,
    {
      queryOptions: {
        enabled: !!targetRemoteSchemaValue,
      },
    },
  );

  const sourceTypes = getSourceTypes(sourceIntrospectionData);

  const targetFields = getQueryTypeFields(targetIntrospectionData);

  function handleSubmit(values: z.infer<typeof formSchema>) {
    return onSubmit(values);
  }

  if (remoteSchemasQueryStatus === 'loading' || !remoteSchemas) {
    return (
      <Spinner size="xs" wrapperClassName="flex-row gap-1.5 justify-center">
        <span className="text-muted-foreground text-xs">
          Loading remote schemas...
        </span>
      </Spinner>
    );
  }

  return (
    <Form {...form}>
      <form
        onSubmit={form.handleSubmit(handleSubmit)}
        className="flex flex-1 flex-col gap-4"
      >
        <div className="flex flex-col gap-4 px-6">
          <h4 className="font-medium text-xl tracking-tight">Source</h4>
          <FormField
            control={form.control}
            name="name"
            render={({ field }) => (
              <FormItem>
                <FormLabel className="flex flex-row items-center gap-2">
                  Relationship name
                  <Tooltip>
                    <TooltipTrigger asChild>
                      <button
                        type="button"
                        aria-label="Info"
                        className="flex items-center"
                      >
                        <InfoIcon className="h-4 w-4 text-primary" />
                      </button>
                    </TooltipTrigger>
                    <TooltipContent className="max-w-xs">
                      This will be used as the field name in the source type.
                    </TooltipContent>
                  </Tooltip>
                </FormLabel>
                <FormControl>
                  <Input
                    placeholder="Relationship name"
                    className={cn({
                      'border-destructive': form.formState.errors.name,
                    })}
                    {...field}
                    disabled={nameInputDisabled}
                  />
                </FormControl>
                <FormMessage />
              </FormItem>
            )}
          />
          <div className="flex flex-row gap-4">
            <FormCombobox
              control={form.control}
              name="sourceRemoteSchema"
              label="Source Remote Schema"
              disabled
              options={[{ label: sourceSchema, value: sourceSchema }]}
            />
            <SourceTypeCombobox sourceTypes={sourceTypes} />
          </div>
        </div>
        <div className="flex flex-row items-center justify-center gap-2 border-muted-foreground/20 border-t-1 border-b-1 py-4">
          <Anchor className="h-4 w-4" />
          <h4 className="font-medium text-xl tracking-tight">Type Mapped To</h4>
        </div>
        <div className="flex flex-col gap-4 px-6">
          <div className="flex flex-row gap-4">
            <TargetRemoteSchemaCombobox remoteSchemas={remoteSchemas} />
            <TargetRemoteSchemaFieldCombobox targetFields={targetFields} />
          </div>
          <SchemaToArgumentMapSelector sourceSchema={sourceSchema} />
        </div>
        <div className="mt-auto flex justify-between gap-2 border-foreground/20 border-t-1 px-6 pt-4">
          <Button
            type="button"
            variant="outline"
            disabled={isSubmitting}
            onClick={onCancel}
          >
            Cancel
          </Button>
          <Button type="submit" disabled={isSubmitting}>
            {isSubmitting ? <Spinner /> : submitButtonText}
          </Button>
        </div>
      </form>
    </Form>
  );
}

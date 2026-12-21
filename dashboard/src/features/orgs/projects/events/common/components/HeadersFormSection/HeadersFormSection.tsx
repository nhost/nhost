import { Plus, Trash } from 'lucide-react';
import { useFieldArray, useFormContext } from 'react-hook-form';
import { FormInput } from '@/components/form/FormInput';
import { FormSelect } from '@/components/form/FormSelect';
import { Button } from '@/components/ui/v3/button';
import { SelectItem } from '@/components/ui/v3/select';
import { InfoTooltip } from '@/features/orgs/projects/common/components/InfoTooltip';
import { cn } from '@/lib/utils';

interface HeadersFormValues {
  headers: Array<{
    name: string;
    type: 'fromValue' | 'fromEnv';
    value: string;
  }>;
}

export const HEADER_TYPES = [
  { label: 'Value', value: 'fromValue' },
  { label: 'Env Var', value: 'fromEnv' },
] as const;

// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
export default function HeadersFormSection({
  className,
}: {
  className?: string;
}) {
  const form = useFormContext<HeadersFormValues>();
  const { watch } = form;
  const { fields, append, remove } = useFieldArray({
    control: form.control,
    name: 'headers',
  });

  const types = watch('headers').map((header) => header.type);

  return (
    <div className={cn('flex flex-col gap-6 pl-4', className)}>
      <div className="flex items-center justify-between">
        <div className="flex flex-row items-center gap-2">
          <h3 className="font-medium text-base text-foreground">
            Additional Headers{' '}
          </h3>
          <p className="text-muted-foreground text-sm">
            <InfoTooltip>
              Custom headers to be sent with the webhook request.
            </InfoTooltip>
          </p>
        </div>
        <Button
          type="button"
          variant="outline"
          size="xs"
          onClick={() => append({ name: '', type: 'fromValue', value: '' })}
          data-testid="add-header-button"
        >
          <Plus />
          Add header
        </Button>
      </div>
      <div className="flex flex-col gap-4">
        {fields.length > 0 && (
          <div className="grid grid-cols-9 gap-2 text-foreground text-sm+">
            <span className="col-span-3">Key</span>
            <span className="col-span-4 col-start-5">Value</span>
          </div>
        )}
        {fields.map((fieldItem, index) => (
          <div
            key={fieldItem.id}
            className="grid grid-cols-9 items-center gap-2"
          >
            <div className="col-span-3 self-start">
              <FormInput
                control={form.control}
                name={`headers.${index}.name`}
                label=""
                placeholder="Header name"
                className="text-foreground"
                autoComplete="off"
              />
            </div>
            <div className="flex h-10 items-center justify-center self-start">
              <span className="text-center text-foreground">:</span>
            </div>
            <div className="col-span-4 flex items-start self-start">
              <div className="self-start">
                <FormSelect
                  control={form.control}
                  name={`headers.${index}.type`}
                  label=""
                  placeholder="Select type"
                  className="relative min-w-[120px] max-w-60 rounded-r-none border-r-0 text-foreground focus:z-10"
                >
                  {HEADER_TYPES.map((type) => (
                    <SelectItem key={type.value} value={type.value}>
                      {type.label}
                    </SelectItem>
                  ))}
                </FormSelect>
              </div>
              <div className="flex-1">
                <FormInput
                  control={form.control}
                  name={`headers.${index}.value`}
                  label=""
                  placeholder={
                    types[index] === 'fromValue'
                      ? 'Header value'
                      : 'Env variable'
                  }
                  className="relative rounded-l-none text-foreground focus:z-10"
                  autoComplete="off"
                />
              </div>
            </div>
            <div className="flex h-10 items-center justify-end self-start">
              <Button
                type="button"
                variant="subtle"
                size="icon-sm"
                aria-label="Remove"
                className="hover:text-destructive dark:hover:text-destructive"
                onClick={() => remove(index)}
              >
                <Trash />
              </Button>
            </div>
          </div>
        ))}
      </div>
    </div>
  );
}

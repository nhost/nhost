import { useId } from 'react';
import { type Control, useWatch } from 'react-hook-form';
import {
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/v3/form';
import { RadioGroup, RadioGroupCard } from '@/components/ui/v3/radio-group';
import { OrganizationChoices } from '@/features/auth/OAuth2Consent/components/OrganizationChoices';
import type { ProjectChoice } from '@/features/auth/OAuth2Consent/utils/projectChoice';
import type { GetMcpAccessQuery } from '@/generated/graphql';

interface AccessOptionProps {
  value: ProjectChoice['access'];
  label: string;
  description: string;
}

function AccessOption({ value, label, description }: AccessOptionProps) {
  const descriptionId = useId();

  return (
    <RadioGroupCard
      value={value}
      aria-label={label}
      aria-describedby={descriptionId}
    >
      <span className="grid gap-1">
        <span className="font-semibold text-sm">{label}</span>
        <span id={descriptionId} className="text-muted-foreground text-xs">
          {description}
        </span>
      </span>
    </RadioGroupCard>
  );
}

interface ProjectChoiceFieldProps {
  control: Control<ProjectChoice>;
  options: GetMcpAccessQuery;
}

export default function ProjectChoiceField({
  control,
  options: { organizations, mcpSessions },
}: ProjectChoiceFieldProps) {
  const access = useWatch({ control, name: 'access' });

  return (
    <div className="grid gap-3">
      <FormField
        control={control}
        name="access"
        render={({ field: { value, onChange, ref } }) => (
          <FormItem>
            <FormLabel>Which projects can it read?</FormLabel>
            <FormControl>
              <RadioGroup
                ref={ref}
                aria-label="Which projects can it read?"
                value={value}
                onValueChange={onChange}
              >
                <AccessOption
                  value="all"
                  label="All organizations"
                  description="Every project that you can open, including new projects and organizations"
                />
                <AccessOption
                  value="selected"
                  label="Selected organizations"
                  description="Only the organizations and projects that you select"
                />
              </RadioGroup>
            </FormControl>
            {mcpSessions.length > 0 && (
              <FormDescription>
                This starts with what you chose for an earlier connection of
                this app. That connection does not change.
              </FormDescription>
            )}
            <FormMessage />
          </FormItem>
        )}
      />
      {access === 'selected' && (
        <FormField
          control={control}
          name="organizations"
          render={({ field: { value, onChange, ref } }) => (
            <FormItem>
              <FormControl>
                <OrganizationChoices
                  ref={ref}
                  organizations={organizations}
                  value={value}
                  onChange={onChange}
                />
              </FormControl>
              <FormDescription>
                All projects of an organization include new ones. A selected
                project includes its branch projects.
              </FormDescription>
              <FormMessage />
            </FormItem>
          )}
        />
      )}
    </div>
  );
}

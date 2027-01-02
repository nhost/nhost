import { type ComponentProps, useId } from 'react';
import { Checkbox } from '@/components/ui/v3/checkbox';
import { Label } from '@/components/ui/v3/label';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/v3/select';
import type { ProjectChoice } from '@/features/auth/OAuth2Consent/utils/projectChoice';
import type { GetMcpAccessQuery } from '@/generated/graphql';

type Organization = GetMcpAccessQuery['organizations'][number];
/** All projects of an organization, the selected ones, or no access. */
type OrganizationChoice = ProjectChoice['organizations'][string] | undefined;

type Access = 'none' | 'all' | 'selected';

const INITIAL_CHOICES: Record<Access, OrganizationChoice> = {
  none: undefined,
  all: 'all',
  selected: [],
};

function getAccess(value: OrganizationChoice): Access {
  if (value === undefined) {
    return 'none';
  }

  return value === 'all' ? 'all' : 'selected';
}

interface OrganizationFieldProps {
  organization: Organization;
  value: OrganizationChoice;
  onChange: (value: OrganizationChoice) => void;
}

function OrganizationField({
  organization: { name, apps },
  value,
  onChange,
}: OrganizationFieldProps) {
  const listId = useId();

  return (
    <div className="grid gap-1 p-3">
      <div className="flex items-center justify-between gap-3">
        <span className="min-w-0 break-words font-medium text-sm">{name}</span>
        <Select
          value={getAccess(value)}
          onValueChange={(access: Access) => onChange(INITIAL_CHOICES[access])}
        >
          <SelectTrigger
            aria-label={`Projects of ${name}`}
            className="w-44 shrink-0"
          >
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="none">No access</SelectItem>
            <SelectItem value="all">All projects</SelectItem>
            {apps.length > 0 && (
              <SelectItem value="selected">Selected projects</SelectItem>
            )}
          </SelectContent>
        </Select>
      </div>
      {Array.isArray(value) && (
        <fieldset className="-mx-1 max-h-60 min-w-0 overflow-y-auto px-1">
          <legend className="sr-only">Selected projects of {name}</legend>
          {apps.map((app) => (
            <div key={app.id} className="flex items-center gap-3">
              <Checkbox
                id={`${listId}-${app.id}`}
                checked={value.includes(app.id)}
                onCheckedChange={(checked) =>
                  onChange(
                    checked
                      ? [...value, app.id]
                      : value.filter((id) => id !== app.id),
                  )
                }
              />
              <Label
                htmlFor={`${listId}-${app.id}`}
                className="min-w-0 flex-1 cursor-pointer break-words py-2"
              >
                {app.name}
              </Label>
            </div>
          ))}
        </fieldset>
      )}
    </div>
  );
}

// `FormControl` passes the attributes that connect the list to its message.
interface OrganizationChoicesProps
  extends Pick<
    ComponentProps<'fieldset'>,
    'id' | 'ref' | 'aria-describedby' | 'aria-invalid'
  > {
  organizations: Organization[];
  value: ProjectChoice['organizations'];
  onChange: (value: ProjectChoice['organizations']) => void;
}

export default function OrganizationChoices({
  organizations,
  value,
  onChange,
  ...props
}: OrganizationChoicesProps) {
  return (
    // It gets the focus if nothing is selected.
    <fieldset
      {...props}
      tabIndex={-1}
      className="min-w-0 rounded-md border focus:outline-none"
    >
      <legend className="sr-only">Organizations</legend>
      {organizations.length === 0 && (
        <p className="p-3 text-muted-foreground text-sm">
          No organizations found.
        </p>
      )}
      <div className="divide-y">
        {organizations.map((organization) => (
          <OrganizationField
            key={organization.id}
            organization={organization}
            value={value[organization.id]}
            onChange={(choice) => {
              const { [organization.id]: _, ...others } = value;
              onChange(
                choice ? { ...others, [organization.id]: choice } : others,
              );
            }}
          />
        ))}
      </div>
    </fieldset>
  );
}

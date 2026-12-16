import { zodResolver } from '@hookform/resolvers/zod';
import { ArrowLeftRight, Plus } from 'lucide-react';
import { useRouter } from 'next/router';
import { useEffect } from 'react';
import { useForm } from 'react-hook-form';
import { z } from 'zod';
import OrganizationPlanBadge from '@/components/layout/Header/OrganizationPlanBadge';
import { ButtonWithLoading as Button } from '@/components/ui/v3/button';
import {
  Form,
  FormControl,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/v3/form';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/v3/select';
import { useAppState } from '@/features/orgs/projects/common/hooks/useAppState';
import { executeWithProjectToast } from '@/features/orgs/projects/common/utils/executeWithProjectToast';
import { type Org, useOrgs } from '@/features/orgs/projects/hooks/useOrgs';
import { useProject } from '@/features/orgs/projects/hooks/useProject';
import {
  Organization_Members_Role_Enum,
  useBillingTransferAppMutation,
} from '@/generated/graphql';
import { useTrackEvent } from '@/hooks/useTrackEvent';
import { useUserData } from '@/hooks/useUserData';
import { isNotEmptyValue } from '@/lib/utils';
import { ApplicationStatus } from '@/types/application';

const CREATE_NEW_ORG = 'createNewOrg';

const transferProjectFormSchema = z.object({
  organization: z.string(),
});

export interface TransferProjectFormProps {
  onCreateNewOrg: () => void;
  onCancel: () => void;
  selectedOrganizationId?: string;
  onOrganizationChange(value: string): void;
}

// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
function TransferProjectForm({
  onCreateNewOrg,
  selectedOrganizationId,
  onCancel,
  onOrganizationChange,
}: TransferProjectFormProps) {
  const { push } = useRouter();
  const { orgs, currentOrg } = useOrgs();
  const { project } = useProject();
  const { state } = useAppState();
  const user = useUserData();
  const track = useTrackEvent();
  const isProjectNotPaused = state !== ApplicationStatus.Paused;
  const [transferProject] = useBillingTransferAppMutation();

  const form = useForm<z.infer<typeof transferProjectFormSchema>>({
    resolver: zodResolver(transferProjectFormSchema),
    defaultValues: {
      organization: '',
    },
  });

  useEffect(() => {
    if (isNotEmptyValue(selectedOrganizationId)) {
      form.setValue('organization', selectedOrganizationId, {
        shouldDirty: true,
      });
    }
  }, [selectedOrganizationId, form]);

  const isUserAdminOfOrg = (org: Org, userId?: string) =>
    org.members.some(
      (member) =>
        member.role === Organization_Members_Role_Enum.Admin &&
        member.user.id === userId,
    );

  const createNewFormSelected = form.watch('organization') === CREATE_NEW_ORG;
  const submitButtonText = createNewFormSelected ? 'Continue' : 'Transfer';

  const onSubmit = async (
    values: z.infer<typeof transferProjectFormSchema>,
  ) => {
    const { organization } = values;

    if (organization === CREATE_NEW_ORG) {
      onCreateNewOrg();
    } else {
      await executeWithProjectToast(
        async () => {
          await transferProject({
            variables: {
              appID: project?.id,
              organizationID: organization,
            },
          });

          track('Project Transferred', {
            destination_org_id: organization,
          });

          const targetOrg = orgs.find((o) => o.id === organization);
          if (targetOrg) {
            await push(`/orgs/${targetOrg.slug}/projects`);
          }
        },
        {
          loadingMessage: 'Transferring project...',
          successMessage: 'Project transferred successfully!',
          errorMessage: 'Error transferring project. Please try again.',
        },
      );
    }
  };

  return (
    <Form {...form}>
      <form onSubmit={form.handleSubmit(onSubmit)} className="space-y-4">
        <FormField
          control={form.control}
          name="organization"
          render={({ field }) => (
            <FormItem>
              <FormLabel>Organization</FormLabel>
              <Select onValueChange={onOrganizationChange} value={field.value}>
                <FormControl>
                  <SelectTrigger>
                    <SelectValue
                      placeholder={
                        <span className="flex items-center">
                          {currentOrg?.name}
                          {currentOrg && (
                            <OrganizationPlanBadge
                              plan={currentOrg.plan.name}
                              status={currentOrg.status}
                            />
                          )}
                        </span>
                      }
                    />
                  </SelectTrigger>
                </FormControl>
                <SelectContent>
                  {orgs
                    .filter((org) => org.id !== currentOrg?.id)
                    .map((org) => (
                      <SelectItem
                        key={org.id}
                        value={org.id}
                        textContent={org.name}
                        disabled={
                          (org.plan.isFree && isProjectNotPaused) || // disable free orgs unless project is paused
                          !isUserAdminOfOrg(org, user?.id) // disable orgs that the current user is not admin of
                        }
                      >
                        <OrganizationPlanBadge
                          plan={org.plan.name}
                          status={org.status}
                        />
                      </SelectItem>
                    ))}
                  <SelectItem key={CREATE_NEW_ORG} value={CREATE_NEW_ORG}>
                    <div className="flex items-center justify-center gap-2">
                      <Plus className="h-4 w-4 font-bold" strokeWidth={3} />{' '}
                      <span>New Organization</span>
                    </div>
                  </SelectItem>
                </SelectContent>
              </Select>
              <FormMessage />
            </FormItem>
          )}
        />

        <div className="flex justify-end space-x-2 pt-8">
          <Button
            variant="outline"
            type="button"
            disabled={form.formState.isSubmitting}
            onClick={onCancel}
          >
            Cancel
          </Button>
          <Button
            type="submit"
            disabled={form.formState.isSubmitting || !form.formState.isDirty}
            loading={form.formState.isSubmitting}
            className="gap-2"
            loaderClassName="mr-0"
          >
            {!createNewFormSelected && !form.formState.isSubmitting && (
              <ArrowLeftRight />
            )}
            {submitButtonText}
          </Button>
        </div>
      </form>
    </Form>
  );
}

export default TransferProjectForm;

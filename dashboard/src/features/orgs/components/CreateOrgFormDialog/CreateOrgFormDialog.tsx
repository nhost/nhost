import { zodResolver } from '@hookform/resolvers/zod';
import { DialogDescription } from '@radix-ui/react-dialog';
import { Plus } from 'lucide-react';
import { useRouter } from 'next/router';
import { useState } from 'react';
import { useForm } from 'react-hook-form';
import { z } from 'zod';
import { Button, ButtonWithLoading } from '@/components/ui/v3/button';
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/v3/dialog';
import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/v3/form';
import { Input } from '@/components/ui/v3/input';
import { RadioGroup, RadioGroupItem } from '@/components/ui/v3/radio-group';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/v3/select';
import { Spinner } from '@/components/ui/v3/spinner';
import { TextLink } from '@/components/ui/v3/text-link';
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/v3/tooltip';
import { StripeEmbeddedForm } from '@/features/orgs/components/StripeEmbeddedForm';
import { useIsPlatform } from '@/features/orgs/projects/common/hooks/useIsPlatform';
import { planDescriptions } from '@/features/orgs/projects/common/utils/planDescriptions';
import { useOrgs } from '@/features/orgs/projects/hooks/useOrgs';
import { execPromiseWithErrorToast } from '@/features/orgs/utils/execPromiseWithErrorToast';
import {
  type PrefetchNewAppPlansFragment,
  useCreateOrganizationRequestMutation,
  usePrefetchNewAppQuery,
} from '@/generated/graphql';
import { useUserData } from '@/hooks/useUserData';
import { analytics } from '@/lib/segment';
import { cn } from '@/lib/utils';
import { ORGANIZATION_TYPES } from '@/utils/constants/organizationTypes';
import { errorMessageIncludes } from '@/utils/databaseErrors';

const createOrgFormSchema = z.object({
  name: z.string().min(2),
  organizationType: z.string().min(1, 'Please select an organization type'),
  plan: z.string(),
});

interface CreateOrgFormProps {
  plans: PrefetchNewAppPlansFragment[];
  onSubmit: ({
    name,
    plan,
  }: z.infer<typeof createOrgFormSchema>) => Promise<void>;
  onCancel: () => void;
  isStarterDisabled?: boolean;
}

// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
function CreateOrgForm({
  plans,
  onSubmit,
  onCancel,
  isStarterDisabled,
}: CreateOrgFormProps) {
  const { orgs } = useOrgs();
  const starterPlan = plans.find(({ name }) => name === 'Starter');
  const proPlan = plans.find(({ name }) => name === 'Pro')!;

  const hasStarterOrg = orgs.some(
    (org) => org.plan.name === 'Starter' || org.plan.isFree,
  );

  const defaultPlan =
    !hasStarterOrg && starterPlan && !isStarterDisabled
      ? starterPlan.id
      : proPlan?.id || '';

  const form = useForm<z.infer<typeof createOrgFormSchema>>({
    resolver: zodResolver(createOrgFormSchema),
    defaultValues: {
      name: '',
      plan: defaultPlan,
      organizationType: '',
    },
  });

  return (
    <Form {...form}>
      <form onSubmit={form.handleSubmit(onSubmit)} className="space-y-4">
        <FormField
          control={form.control}
          name="name"
          render={({ field }) => (
            <FormItem>
              <FormLabel>Organization Name</FormLabel>
              <FormControl>
                <Input placeholder="Acme Inc" autoFocus {...field} />
              </FormControl>
              <FormMessage />
            </FormItem>
          )}
        />

        <FormField
          control={form.control}
          name="organizationType"
          render={({ field }) => (
            <FormItem>
              <FormLabel>What would best describe your organization?</FormLabel>
              <Select onValueChange={field.onChange} value={field.value}>
                <FormControl>
                  <SelectTrigger>
                    <SelectValue placeholder="Select organization type" />
                  </SelectTrigger>
                </FormControl>
                <SelectContent>
                  {ORGANIZATION_TYPES.map((type) => (
                    <SelectItem key={type.value} value={type.value}>
                      {type.label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              <FormMessage />
            </FormItem>
          )}
        />

        <FormField
          control={form.control}
          name="plan"
          render={({ field }) => (
            <FormItem className="">
              <div>
                <FormLabel>Plan</FormLabel>
                <FormDescription className="text-xs">
                  You can change this later
                </FormDescription>
              </div>
              <FormControl>
                <RadioGroup
                  onValueChange={field.onChange}
                  defaultValue={field.value}
                  className="flex flex-col space-y-1"
                >
                  {plans.map((plan) => {
                    const isStarterPlan =
                      plan.name === 'Starter' || plan.isFree;
                    const isDisabled =
                      isStarterPlan && (hasStarterOrg || isStarterDisabled);

                    const labelContent = (
                      <FormLabel
                        className={cn(
                          'flex w-full cursor-pointer flex-row items-center justify-between space-y-0 rounded-md border p-3',
                          { 'cursor-not-allowed opacity-50': isDisabled },
                        )}
                      >
                        <div className="flex flex-row items-center space-x-3">
                          <FormControl>
                            <RadioGroupItem
                              value={plan.id}
                              disabled={isDisabled}
                            />
                          </FormControl>
                          <div className="flex flex-col space-y-2">
                            <div className="font-semibold text-md">
                              {plan.name}
                            </div>
                            <FormDescription className="w-2/3 text-xs">
                              {planDescriptions[plan.name]}
                            </FormDescription>
                          </div>
                        </div>

                        <div className="mt-0 flex h-full items-center font-semibold text-xl">
                          {plan.isFree ? 'Free' : `$${plan.price}/mo`}
                        </div>
                      </FormLabel>
                    );

                    return (
                      <FormItem key={plan.id}>
                        {isDisabled ? (
                          <Tooltip delayDuration={100}>
                            <TooltipTrigger asChild>
                              {labelContent}
                            </TooltipTrigger>
                            <TooltipContent>
                              You can only have one Starter organization
                            </TooltipContent>
                          </Tooltip>
                        ) : (
                          labelContent
                        )}
                      </FormItem>
                    );
                  })}
                  <div>
                    <div className="flex w-full cursor-pointer flex-row items-center justify-between space-y-0 rounded-md border p-3">
                      <div className="flex flex-row items-center space-x-3">
                        <div className="flex flex-col space-y-2">
                          <div className="font-semibold text-md">
                            Enterprise
                          </div>
                          <div className="w-2/3 text-xs">
                            {planDescriptions.Enterprise}
                          </div>
                        </div>
                      </div>

                      <TextLink
                        href="mailto:hello@nhost.io"
                        external
                        className="font-medium"
                      >
                        Contact us
                      </TextLink>
                    </div>
                  </div>
                </RadioGroup>
              </FormControl>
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
          <ButtonWithLoading
            type="submit"
            loading={form.formState.isSubmitting}
          >
            Create organization
          </ButtonWithLoading>
        </div>
      </form>
    </Form>
  );
}

interface CreateOrgDialogProps {
  hideNewOrgButton?: boolean;
  isOpen?: boolean;
  onOpenStateChange?: (newState: boolean) => void;
  redirectUrl?: string;
  isStarterDisabled?: boolean;
}

function isPropSet<T>(prop: T): prop is Exclude<T, undefined | null> {
  return prop !== undefined;
}

// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
export default function CreateOrgDialog({
  hideNewOrgButton,
  isOpen,
  onOpenStateChange,
  redirectUrl,
  isStarterDisabled = false,
}: CreateOrgDialogProps) {
  const router = useRouter();
  const currentUser = useUserData();
  const user = useUserData();
  const isPlatform = useIsPlatform();
  const [open, setOpen] = useState(false);
  const isDialogOpen = isOpen ?? open;
  // The header keeps this dialog mounted, so only fetch once it is opened.
  const { data, loading, error } = usePrefetchNewAppQuery({
    skip: !user || !isPlatform || !isDialogOpen,
  });
  const [createOrganizationRequest] = useCreateOrganizationRequestMutation({
    // Lets the inbox offer to continue the checkout if this dialog is closed
    // before paying.
    refetchQueries: ['organizationNewRequests'],
  });
  const [stripeClientSecret, setStripeClientSecret] = useState('');
  const { refetch: refetchOrgs } = useOrgs();

  // Reopening starts a new organization; an abandoned checkout is resumed from
  // the inbox instead. The secret is cleared on open rather than on close, so
  // the checkout stays visible while the dialog animates out. Controlled opens
  // bypass `handleOpenChange`, so this follows the open state itself.
  const [wasDialogOpen, setWasDialogOpen] = useState(isDialogOpen);
  if (isDialogOpen !== wasDialogOpen) {
    setWasDialogOpen(isDialogOpen);
    if (isDialogOpen) {
      setStripeClientSecret('');
    }
  }

  const handleOpenChange = (newOpenState: boolean) => {
    const controlledFromOutSide =
      isPropSet(isOpen) && isPropSet(onOpenStateChange);
    if (controlledFromOutSide) {
      onOpenStateChange(newOpenState);
    } else {
      setOpen(newOpenState);
    }
  };

  const createOrg = async ({
    name,
    organizationType,
    plan,
  }: {
    name: string;
    organizationType: string;
    plan: string;
  }) => {
    await execPromiseWithErrorToast(
      async () => {
        const defaultRedirectUrl = `${window.location.origin}/orgs/verify`;

        const response = await createOrganizationRequest({
          variables: {
            organizationName: name,
            planID: plan,
            redirectURL: redirectUrl ?? defaultRedirectUrl,
          },
        });

        if (response.data?.billingCreateOrganizationRequest) {
          setStripeClientSecret(
            response.data?.billingCreateOrganizationRequest,
          );
        } else {
          const {
            data: { organizations },
          } = await refetchOrgs();

          const newOrg = organizations.find((org) => org.plan.isFree);

          analytics.track('Organization Created', {
            organizationId: newOrg?.id,
            organizationSlug: newOrg?.slug,
            organizationName: name,
            organizationPlan: newOrg?.plan.name,
            organizationOwnerId: currentUser?.id,
            organizationOwnerEmail: currentUser?.email,
            organizationMetadata: {
              organizationType,
            },
            isOnboarding: false,
          });

          router.push(`/orgs/${newOrg?.slug}/projects`);
          handleOpenChange(false);
        }
      },
      {
        loadingMessage: 'Redirecting to checkout',
        successMessage: 'Success',
        errorMessage: (mutationError) =>
          errorMessageIncludes(
            mutationError,
            'User already has a free organization',
          )
            ? 'You already have a free organization. Upgrade it or delete it before creating another.'
            : 'An error occurred while creating the organization. Please try again.',
      },
    );
  };

  if (error) {
    throw error;
  }

  if (!isPlatform) {
    return null;
  }

  return (
    <Dialog open={isDialogOpen} onOpenChange={handleOpenChange}>
      {!hideNewOrgButton && (
        <DialogTrigger asChild>
          <Button
            variant="ghost"
            size="xs"
            className="flex w-full flex-row justify-start gap-3 text-foreground dark:hover:bg-muted"
          >
            <Plus className="h-4 w-4 font-bold" strokeWidth={3} />
            New Organization
          </Button>
        </DialogTrigger>
      )}
      <DialogContent
        className={cn(
          'text-foreground sm:max-w-xl',
          !loading && stripeClientSecret ? 'bg-white text-black' : 'p-12',
        )}
        onInteractOutside={(e) => e.preventDefault()}
        onEscapeKeyDown={(e) => e.preventDefault()}
      >
        <DialogHeader>
          <DialogTitle className="text-xl leading-7 tracking-normal">
            New Organization
          </DialogTitle>
          <DialogDescription />
        </DialogHeader>

        {loading && (
          <div className="flex h-52 items-center justify-center">
            <Spinner className="h-5 w-5" />
          </div>
        )}
        {data && !loading && !stripeClientSecret && (
          <CreateOrgForm
            plans={data.plans}
            onSubmit={createOrg}
            onCancel={() => handleOpenChange(false)}
            isStarterDisabled={isStarterDisabled}
          />
        )}
        {!loading && stripeClientSecret && (
          <StripeEmbeddedForm clientSecret={stripeClientSecret} />
        )}
      </DialogContent>
    </Dialog>
  );
}

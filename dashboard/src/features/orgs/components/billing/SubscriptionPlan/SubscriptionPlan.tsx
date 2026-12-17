import { zodResolver } from '@hookform/resolvers/zod';
import { Slash } from 'lucide-react';
import { useRouter } from 'next/router';
import { useEffect, useMemo, useState } from 'react';
import { useForm } from 'react-hook-form';
import { z } from 'zod';
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/v3/alert';
import { Button, ButtonWithLoading } from '@/components/ui/v3/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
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
import { RadioGroup, RadioGroupItem } from '@/components/ui/v3/radio-group';
import { TextLink } from '@/components/ui/v3/text-link';
import { FinishUpgradeOrganizationProcess } from '@/features/orgs/components/billing/FinishUpgradeOrganizationProcess';
import { useCustomerPortal } from '@/features/orgs/components/billing/hooks/useCustomerPortal';
import { StripeEmbeddedForm } from '@/features/orgs/components/StripeEmbeddedForm';
import { planDescriptions } from '@/features/orgs/projects/common/utils/planDescriptions';
import { useCurrentOrg } from '@/features/orgs/projects/hooks/useCurrentOrg';
import { execPromiseWithErrorToast } from '@/features/orgs/utils/execPromiseWithErrorToast';
import {
  Organization_Status_Enum,
  useBillingChangeOrganizationPlanMutation,
  useBillingUpgradeFreeOrganizationMutation,
  useGetOrganizationPlansQuery,
} from '@/generated/graphql';
import { useRemoveQueryParamsFromUrl } from '@/hooks/useRemoveQueryParamsFromUrl';
import { useTrackEvent } from '@/hooks/useTrackEvent';
import { cn } from '@/lib/utils';
import { SUPPORT_TICKET_URL } from '@/utils/constants/common';

const changeOrgPlanForm = z.object({
  plan: z.string(),
});

interface SubscriptionPlanProps {
  dialogOnly?: { orgSlug: string; onClose: VoidFunction };
}

// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
export default function SubscriptionPlan({
  dialogOnly,
}: SubscriptionPlanProps) {
  const {
    org,
    refetch: refetchOrg,
    error,
  } = useCurrentOrg(dialogOnly?.orgSlug);
  const track = useTrackEvent(dialogOnly?.orgSlug);
  const [open, setOpen] = useState(!!dialogOnly);
  const [stripeClientSecret, setStripeClientSecret] = useState('');
  const [changeOrgPlan] = useBillingChangeOrganizationPlanMutation();
  const [updateFreeOrg] = useBillingUpgradeFreeOrganizationMutation();
  const { data: { plans = [] } = {} } = useGetOrganizationPlansQuery();
  const { openCustomerPortal, loading } = useCustomerPortal();
  const { asPath, query, isReady } = useRouter();
  const { openUpgradeModal } = query;

  const isFreeOrg = org?.plan.isFree;
  // Only support can restore a cancelled subscription, so it can't upgrade.
  const isCancelled = org?.status === Organization_Status_Enum.Cancelled;
  const removeQueryParamsFromUrl = useRemoveQueryParamsFromUrl();

  const form = useForm<z.infer<typeof changeOrgPlanForm>>({
    resolver: zodResolver(changeOrgPlanForm),
    defaultValues: {
      plan: '',
    },
  });

  useEffect(() => {
    if (org) {
      form.setValue('plan', org?.plan.id, { shouldDirty: false });
    }
  }, [form, org]);

  useEffect(() => {
    if (!dialogOnly && isReady && openUpgradeModal) {
      setOpen(true);
      removeQueryParamsFromUrl('openUpgradeModal');
    }
  }, [dialogOnly, openUpgradeModal, isReady, removeQueryParamsFromUrl]);

  function changeOpen(nextOpen: boolean) {
    setOpen(nextOpen);
    if (!nextOpen) {
      dialogOnly?.onClose();
    }
  }

  const selectedPlan = form.watch('plan');

  const onSubmit = async (values: z.infer<typeof changeOrgPlanForm>) => {
    const { plan: planID } = values;
    const { id: organizationID, plan } = org;

    if (plan.isFree) {
      const path = dialogOnly
        ? `/orgs/${encodeURIComponent(dialogOnly.orgSlug)}/billing`
        : asPath.split('?')[0];
      const redirectURL =
        typeof window !== 'undefined' ? `${window.location.origin}${path}` : '';

      const result = await updateFreeOrg({
        variables: {
          organizationID,
          planID,
          redirectURL,
        },
      });
      const clientSecret = result!.data!.billingUpgradeFreeOrganization!;
      setStripeClientSecret(clientSecret);
    } else {
      await execPromiseWithErrorToast(
        async () => {
          await changeOrgPlan({
            variables: {
              organizationID,
              planID,
            },
          });

          const newPlan = plans.find((p) => p.id === planID);
          track('Plan Changed', {
            from_plan: plan.name,
            to_plan: newPlan?.name,
          });

          await refetchOrg();
          form.reset({ plan: planID });
          changeOpen(false);
        },
        {
          loadingMessage: 'Upgrading organization plan',
          successMessage: 'Organization plan was upgraded successfully',
          errorMessage:
            'An error occurred while upgrading the organization plan! Please try again',
        },
      );
    }
  };

  const planOptions = useMemo(
    () =>
      plans.map((plan) => {
        const disableOption = plan.isFree || plan.name === 'Starter';
        return (
          <FormItem key={plan.id}>
            <FormLabel className="flex w-full cursor-pointer flex-row items-center justify-between space-y-0 rounded-md border p-3">
              <div className="flex flex-row items-center space-x-3">
                <FormControl>
                  <RadioGroupItem value={plan.id} disabled={disableOption} />
                </FormControl>
                <div className="flex flex-col space-y-2">
                  <div className="font-semibold text-md">{plan.name}</div>
                  <FormDescription className="w-2/3 text-xs">
                    {planDescriptions[plan.name]}
                  </FormDescription>
                  {plan.isFree && !isFreeOrg && (
                    <FormDescription className="text-muted-foreground text-xs">
                      Downgrading is not available. To move to Starter, transfer
                      your projects to a Starter organization and cancel this
                      organization. See{' '}
                      <TextLink
                        href="https://docs.nhost.io/platform/cloud/billing#downgrading-to-starter"
                        external
                      >
                        documentation
                      </TextLink>{' '}
                      for details.
                    </FormDescription>
                  )}
                </div>
              </div>

              <div className="mt-0 flex h-full items-center font-semibold text-xl">
                {plan.isFree ? 'Free' : `${plan.price}/mo`}
              </div>
            </FormLabel>
          </FormItem>
        );
      }),
    [plans, isFreeOrg],
  );

  return (
    <>
      {!dialogOnly && (
        <div>
          <div className="flex w-full flex-col rounded-md border bg-background">
            <div className="flex w-full flex-col gap-1 border-b p-4">
              <h4 className="font-medium">Subscription plan</h4>
            </div>
            <div className="flex w-full flex-col justify-between gap-8 p-4 md:flex-row">
              <div className="flex basis-1/2 flex-col gap-4">
                <span className="font-medium">Organization name</span>
                <span className="font-medium">{org?.name}</span>
              </div>
              <div className="flex flex-1 flex-col gap-8 md:flex-row">
                <div className="flex flex-1 flex-col gap-2">
                  <span className="font-medium">Current plan</span>
                  {isCancelled ? (
                    <Alert variant="destructive" className="text-left">
                      <AlertTitle>This subscription is cancelled</AlertTitle>
                      <AlertDescription>
                        Several payments failed, so the subscription was
                        cancelled. To restore access to this organization,{' '}
                        <TextLink href={SUPPORT_TICKET_URL} external>
                          open a support ticket
                          <span className="sr-only">(opens in a new tab)</span>
                        </TextLink>
                        .
                      </AlertDescription>
                    </Alert>
                  ) : (
                    <span className="font-bold text-primary text-xl">
                      {org?.plan?.name}
                    </span>
                  )}
                </div>

                {!isCancelled && (
                  <div className="flex flex-1 items-start justify-start md:items-end md:justify-end">
                    <div className="flex items-center gap-2">
                      <span className="font-semibold text-xl">
                        ${org?.plan?.price}
                      </span>
                      <Slash
                        className="h-5 w-5 text-muted-foreground/40"
                        strokeWidth={2.5}
                      />
                      <span className="font-semibold text-xl">month</span>
                    </div>
                  </div>
                )}
              </div>
            </div>
            <div className="flex w-full flex-col-reverse items-end justify-between gap-2 border-t p-4 md:flex-row md:items-center md:gap-0">
              <div>
                <span>For a complete list of features, visit our </span>
                <TextLink href="https://nhost.io/pricing" external>
                  pricing
                </TextLink>
                <span> You can also visit our </span>
                <TextLink
                  href="https://docs.nhost.io/platform/cloud/billing"
                  external
                >
                  documentation
                </TextLink>
                <span> for billing information</span>
              </div>
              <div className="flex w-full flex-row items-center justify-end gap-2">
                <ButtonWithLoading
                  className="truncate"
                  variant="outline"
                  onClick={openCustomerPortal}
                  disabled={isFreeOrg}
                  loading={loading}
                >
                  <span className="truncate">Stripe Customer Portal</span>
                </ButtonWithLoading>
                {!isCancelled && (
                  <Button disabled={loading} onClick={() => setOpen(true)}>
                    Upgrade
                  </Button>
                )}
              </div>
            </div>
          </div>
        </div>
      )}

      <Dialog
        open={open && (!!dialogOnly || !isCancelled)}
        onOpenChange={changeOpen}
      >
        <DialogContent
          className={cn(
            'text-foreground sm:max-w-xl',
            !loading && stripeClientSecret ? 'bg-white text-black' : '',
          )}
        >
          <DialogHeader>
            <DialogTitle className="pr-3">
              Upgrade Organization {org?.name}
            </DialogTitle>
            <DialogDescription />
          </DialogHeader>

          {dialogOnly && (!org || isCancelled) && (
            <p className="text-muted-foreground text-sm">
              {error || isCancelled
                ? 'Plan upgrades are unavailable for this organization.'
                : 'Loading organization…'}
            </p>
          )}
          {org && !isCancelled && !stripeClientSecret && (
            <Form {...form}>
              <form
                onSubmit={form.handleSubmit(onSubmit)}
                className="space-y-4"
              >
                <FormField
                  control={form.control}
                  name="plan"
                  render={({ field }) => (
                    <FormItem className="">
                      <div>
                        <FormLabel>Plan</FormLabel>
                      </div>
                      <FormControl>
                        <RadioGroup
                          onValueChange={field.onChange}
                          value={field.value}
                          className="flex flex-col space-y-1"
                        >
                          {planOptions}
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

                              <TextLink href="mailto:hello@nhost.io" external>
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
                <DialogFooter>
                  <Button
                    variant="outline"
                    type="button"
                    disabled={form.formState.isSubmitting}
                    onClick={() => changeOpen(false)}
                  >
                    Cancel
                  </Button>
                  <ButtonWithLoading
                    data-testid="upgradeOrgSubmitButton"
                    type="submit"
                    disabled={selectedPlan === org?.plan?.id}
                    loading={form.formState.isSubmitting}
                  >
                    Upgrade
                  </ButtonWithLoading>
                </DialogFooter>
              </form>
            </Form>
          )}
          {stripeClientSecret && (
            <StripeEmbeddedForm clientSecret={stripeClientSecret} />
          )}
        </DialogContent>
      </Dialog>
      {!dialogOnly && <FinishUpgradeOrganizationProcess />}
    </>
  );
}

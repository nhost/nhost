import { Slash } from 'lucide-react';
import { useRouter } from 'next/router';
import { useEffect, useState } from 'react';
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/v3/alert';
import { Button, ButtonWithLoading } from '@/components/ui/v3/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/v3/dialog';
import { TextLink } from '@/components/ui/v3/text-link';
import { FinishUpgradeOrganizationProcess } from '@/features/orgs/components/billing/FinishUpgradeOrganizationProcess';
import { useCustomerPortal } from '@/features/orgs/components/billing/hooks/useCustomerPortal';
import { StripeEmbeddedForm } from '@/features/orgs/components/StripeEmbeddedForm';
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
import UpgradePlanForm, { type UpgradePlan } from './UpgradePlanForm';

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

  const onSubmit = async (selectedPlan: UpgradePlan) => {
    const { id: planID } = selectedPlan;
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

          track('Plan Changed', {
            from_plan: plan.name,
            to_plan: selectedPlan.name,
          });

          await refetchOrg();
          changeOpen(false);
        },
        {
          loadingMessage: 'Changing organization plan',
          successMessage: 'Organization plan changed successfully',
          errorMessage:
            'Failed to change the organization plan. Please try again.',
        },
      );
    }
  };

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
            'max-h-[90vh] w-[calc(100vw-2rem)] max-w-6xl overflow-y-auto p-8 text-foreground sm:max-w-6xl lg:p-12',
            !loading && stripeClientSecret ? 'bg-white text-black' : '',
          )}
        >
          <DialogHeader className="mb-4">
            <DialogTitle className="pr-3 text-xl">
              Upgrade your plan
            </DialogTitle>
            <DialogDescription>
              Unlock more resources, backups, and support as you grow.
            </DialogDescription>
          </DialogHeader>

          {dialogOnly && (!org || isCancelled) && (
            <p className="text-muted-foreground text-sm">
              {error || isCancelled
                ? 'Plan upgrades are unavailable for this organization.'
                : 'Loading organization…'}
            </p>
          )}
          {org && !isCancelled && !stripeClientSecret && (
            <UpgradePlanForm
              key={org.id}
              plans={plans}
              currentPlan={org.plan}
              onSubmit={onSubmit}
              onCancel={() => changeOpen(false)}
            />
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

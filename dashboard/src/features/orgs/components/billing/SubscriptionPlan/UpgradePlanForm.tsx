import { zodResolver } from '@hookform/resolvers/zod';
import { ArrowUpRight } from 'lucide-react';
import { useForm } from 'react-hook-form';
import { z } from 'zod';
import { Button, ButtonWithLoading } from '@/components/ui/v3/button';
import { DialogFooter } from '@/components/ui/v3/dialog';
import {
  Form,
  FormControl,
  FormField,
  FormItem,
  FormMessage,
} from '@/components/ui/v3/form';
import { RadioGroup } from '@/components/ui/v3/radio-group';
import { TextLink } from '@/components/ui/v3/text-link';
import { PlanCard } from '@/features/orgs/components/PlanCard';
import { planDescriptions } from '@/features/orgs/projects/common/utils/planDescriptions';
import type { Org } from '@/features/orgs/projects/hooks/useCurrentOrg';
import type { GetOrganizationPlansQuery } from '@/generated/graphql';

const PLAN_HIGHLIGHTS: Record<string, string[]> = {
  Starter: [
    '1 GB database, 1 GB storage',
    '5 GB egress',
    'Functions, realtime APIs',
    'Community support',
  ],
  Pro: [
    '10 GB database, 50 GB storage',
    'Automated backups',
    'Point-in-time recovery (add-on)',
    'Email support',
  ],
  Team: [
    'SOC 2 Type II',
    'Email support SLA',
    'Advanced GraphQL features',
    'HIPAA (coming soon)',
  ],
  Enterprise: [
    'Everything in Team plus:',
    'SLAs, dedicated technical account manager',
    'Dedicated clusters (add-on)',
  ],
};

const changeOrgPlanForm = z.object({
  plan: z.string().min(1),
});

export type UpgradePlan = GetOrganizationPlansQuery['plans'][number];

interface UpgradePlanFormProps {
  plans: UpgradePlan[];
  currentPlan: Org['plan'];
  onSubmit: (plan: UpgradePlan) => Promise<void>;
  onCancel: VoidFunction;
}

function PlanOption({
  plan,
  currentPlan,
  isSelected,
}: {
  plan: UpgradePlan;
  currentPlan: Org['plan'];
  isSelected: boolean;
}) {
  const isCurrent = currentPlan.id === plan.id;

  return (
    <FormItem>
      <PlanCard
        value={plan.id}
        name={plan.name}
        price={plan.isFree ? 'Free' : `$${plan.price}`}
        isMonthly={!plan.isFree}
        description={planDescriptions[plan.name]}
        highlights={PLAN_HIGHLIGHTS[plan.name]}
        isSelected={isSelected}
        isCurrent={isCurrent}
        disabled={plan.isFree || plan.name === 'Starter' || isCurrent}
      >
        {plan.isFree && !currentPlan.isFree && (
          <p className="mt-4 text-muted-foreground text-xs">
            Downgrading is not available. To move to Starter, transfer your
            projects to a Starter organization and cancel this organization. See{' '}
            <TextLink
              href="https://docs.nhost.io/platform/cloud/billing#downgrading-to-starter"
              external
            >
              documentation
            </TextLink>{' '}
            for details.
          </p>
        )}
      </PlanCard>
    </FormItem>
  );
}

export default function UpgradePlanForm({
  plans,
  currentPlan,
  onSubmit,
  onCancel,
}: UpgradePlanFormProps) {
  const form = useForm<z.infer<typeof changeOrgPlanForm>>({
    resolver: zodResolver(changeOrgPlanForm),
    defaultValues: { plan: '' },
  });
  const selectedPlanId = form.watch('plan');
  const selectedPlan = plans.find(
    (plan) => plan.id === selectedPlanId && plan.id !== currentPlan.id,
  );

  const handleSubmit = form.handleSubmit(({ plan }) => {
    if (selectedPlan && selectedPlan.id === plan) {
      return onSubmit(selectedPlan);
    }
  });

  return (
    <Form {...form}>
      <form onSubmit={handleSubmit}>
        <FormField
          control={form.control}
          name="plan"
          render={({ field }) => (
            <FormItem>
              <FormControl>
                <RadioGroup
                  onValueChange={field.onChange}
                  value={field.value}
                  className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-4"
                >
                  {plans.map((plan) => (
                    <PlanOption
                      key={plan.id}
                      plan={plan}
                      currentPlan={currentPlan}
                      isSelected={field.value === plan.id}
                    />
                  ))}

                  <PlanCard
                    name="Enterprise"
                    price="Custom"
                    description={planDescriptions.Enterprise}
                    highlights={PLAN_HIGHLIGHTS.Enterprise}
                  >
                    <div className="mt-4">
                      <TextLink href="mailto:hello@nhost.io" external>
                        Contact us
                      </TextLink>
                    </div>
                  </PlanCard>
                </RadioGroup>
              </FormControl>
              <FormMessage />
            </FormItem>
          )}
        />

        <div className="mt-8 flex flex-wrap items-center justify-between gap-4">
          <div className="text-muted-foreground text-xs">
            Cancel anytime, prorated billing.{' '}
            <TextLink href="https://nhost.io/pricing" external>
              See full pricing and feature comparison
            </TextLink>
          </div>
          <DialogFooter className="mt-0">
            <Button
              variant="outline"
              type="button"
              disabled={form.formState.isSubmitting}
              onClick={onCancel}
            >
              Cancel
            </Button>
            <ButtonWithLoading
              data-testid="upgradeOrgSubmitButton"
              type="submit"
              disabled={!selectedPlan}
              loading={form.formState.isSubmitting}
            >
              {selectedPlan ? (
                <>
                  {selectedPlan.price < currentPlan.price
                    ? 'Downgrade'
                    : 'Upgrade'}{' '}
                  to {selectedPlan.name}, ${selectedPlan.price}/mo
                </>
              ) : (
                'Upgrade'
              )}
              <ArrowUpRight className="ml-1 h-4 w-4" />
            </ButtonWithLoading>
          </DialogFooter>
        </div>
      </form>
    </Form>
  );
}

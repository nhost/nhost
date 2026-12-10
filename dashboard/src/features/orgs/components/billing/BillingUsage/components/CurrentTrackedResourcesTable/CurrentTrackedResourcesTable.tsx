import { BillingProjectLabel } from '@/features/orgs/components/billing/BillingUsage/components/BillingProjectLabel';
import { BillingSectionCard } from '@/features/orgs/components/billing/BillingUsage/components/BillingSectionCard';
import type { BillingTrackedResource } from '@/features/orgs/components/billing/BillingUsage/types';
import { InfoTooltip } from '@/features/orgs/projects/common/components/InfoTooltip';
import { MetricTable } from '@/features/orgs/projects/common/metrics/components/MetricTable';
import { formatInteger } from '@/features/orgs/projects/common/metrics/utils/formatters';

export interface CurrentTrackedResourcesTableProps {
  trackedResources: BillingTrackedResource[];
  showPricing: boolean;
}

const PRO_TEAM_RESOURCE_PRICING = {
  compute:
    'Includes $15 in compute credits. Shared compute costs $15 per vCPU per month ($0.00034 per vCPU-minute); dedicated compute costs $50 per vCPU per month ($0.0012 per vCPU-minute). Each vCPU includes 2 GB of memory.',
  functions: '50 functions included, then $5 per additional 50 functions.',
  customDomains: '$10 per project per month.',
  persistentVolume:
    '10 GB included, then $0.20 per additional GB. Includes persistent storage used by Database and Nhost Run services.',
  pitr: 'Starts at $100 per project with 7 days of retention.',
} as const;

function enabledLabel(value: number): string {
  return value > 0 ? 'Enabled' : 'Not enabled';
}

interface PricingColumnLabelProps {
  label: string;
  pricing?: string;
}

function PricingColumnLabel({ label, pricing }: PricingColumnLabelProps) {
  if (!pricing) {
    return label;
  }

  return (
    <span className="inline-flex items-center gap-1">
      {label}
      <InfoTooltip>
        <p className="max-w-xs">Pro/Team pricing: {pricing}</p>
      </InfoTooltip>
    </span>
  );
}

// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
export default function CurrentTrackedResourcesTable({
  trackedResources,
  showPricing,
}: CurrentTrackedResourcesTableProps) {
  const pricing = showPricing ? PRO_TEAM_RESOURCE_PRICING : undefined;

  return (
    <BillingSectionCard
      title="Current tracked resources"
      description="Current billable resources by project."
    >
      <MetricTable<BillingTrackedResource>
        rows={trackedResources}
        rowKey={(resource) => resource.projectID}
        emptyLabel="No tracked resources are reported for this organization yet."
        columns={[
          {
            key: 'project',
            label: 'Project',
            render: (resource) => (
              <BillingProjectLabel
                projectID={resource.projectID}
                projectName={resource.projectName}
                isDeleted={resource.isDeleted}
              />
            ),
          },
          {
            key: 'compute',
            label: (
              <PricingColumnLabel label="Compute" pricing={pricing?.compute} />
            ),
            alignRight: true,
            render: (resource) =>
              `${formatInteger(resource.dedicatedComputeMillicores)} millicores`,
          },
          {
            key: 'functions',
            label: (
              <PricingColumnLabel
                label="Deployed functions"
                pricing={pricing?.functions}
              />
            ),
            alignRight: true,
            render: (resource) => formatInteger(resource.functionsAmount),
          },
          {
            key: 'domains',
            label: (
              <PricingColumnLabel
                label="Custom domains"
                pricing={pricing?.customDomains}
              />
            ),
            render: (resource) => enabledLabel(resource.customDomains),
          },
          {
            key: 'volume',
            label: (
              <PricingColumnLabel
                label="Persistent volume"
                pricing={pricing?.persistentVolume}
              />
            ),
            alignRight: true,
            render: (resource) =>
              `${formatInteger(resource.persistentVolumeGB)} GB`,
          },
          {
            key: 'pitr',
            label: <PricingColumnLabel label="PITR" pricing={pricing?.pitr} />,
            render: (resource) => enabledLabel(resource.pitr),
          },
        ]}
      />
    </BillingSectionCard>
  );
}

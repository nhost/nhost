import { useRouter } from 'next/router';
import type { ReactElement } from 'react';
import { AppLayout } from '@/components/layout/AppLayout';
import { RetryableErrorBoundary } from '@/components/presentational/RetryableErrorBoundary';
import { ProjectScope } from '@/features/orgs/guards/ProjectScope';
import { ProjectStateGate } from '@/features/orgs/guards/ProjectStateGate';
import { useProjectLogs } from '@/features/orgs/projects/hooks/useProjectLogs';
import { LogsBody } from '@/features/orgs/projects/logs/components/LogsBody';
import { LogsHeader } from '@/features/orgs/projects/logs/components/LogsHeader';
import { useLogsFilters } from '@/features/orgs/projects/logs/hooks/useLogsFilters';

export default function LogsPage() {
  const router = useRouter();
  return router.isReady ? <ProjectLogs /> : null;
}

function ProjectLogs() {
  const { filters, onSubmitFilterValues } = useLogsFilters();
  const { data, error, loading, refetch } = useProjectLogs(filters);

  return (
    <div className="flex h-full w-full flex-col">
      <RetryableErrorBoundary>
        <LogsHeader
          filters={filters}
          loading={loading}
          onSubmitFilterValues={onSubmitFilterValues}
          onRefetch={refetch}
        />
        <LogsBody
          filters={filters}
          error={error}
          loading={loading}
          logsData={data}
        />
      </RetryableErrorBoundary>
    </div>
  );
}

LogsPage.getLayout = function getLayout(page: ReactElement) {
  return (
    <AppLayout>
      <ProjectScope>
        <ProjectStateGate>{page}</ProjectStateGate>
      </ProjectScope>
    </AppLayout>
  );
};

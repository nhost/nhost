import { Code } from 'lucide-react';
import dynamic from 'next/dynamic';
import type { ReactElement } from 'react';
import { EmptyState } from '@/components/common/EmptyState';
import { AppLayout } from '@/components/layout/AppLayout';
import { Spinner } from '@/components/ui/v3/spinner';
import { ProjectScope } from '@/features/orgs/guards/ProjectScope';
import { FunctionsBrowserSidebar } from '@/features/orgs/projects/serverless-functions/components/FunctionsBrowserSidebar';
import { useGetNhostFunctions } from '@/features/orgs/projects/serverless-functions/hooks/useGetNhostFunctions';
import { FunctionsArea } from '@/features/orgs/projects/serverless-functions/layout';

function LoadingFunctions() {
  return (
    <div className="flex h-full items-center justify-center">
      <Spinner />
    </div>
  );
}

const FunctionsQuickstart = dynamic(
  () =>
    import(
      '@/features/orgs/projects/serverless-functions/components/FunctionsQuickstart'
    ),
  { loading: LoadingFunctions },
);

export default function FunctionsPage() {
  const { data: functions, loading, error } = useGetNhostFunctions();

  if (loading) {
    return <LoadingFunctions />;
  }

  if (error) {
    return (
      <EmptyState
        icon={Code}
        title="Functions"
        description="An error occurred while fetching functions."
      />
    );
  }

  if (functions.length === 0) {
    return <FunctionsQuickstart />;
  }

  return (
    <EmptyState
      icon={Code}
      title="Functions"
      description="Select a function from the sidebar to get started."
    />
  );
}

FunctionsPage.getLayout = function getLayout(page: ReactElement) {
  return (
    <AppLayout>
      <ProjectScope>
        <FunctionsArea>
          <div className="flex h-full">
            <FunctionsBrowserSidebar />
            <div className="box flex w-full flex-auto flex-col overflow-x-hidden">
              {page}
            </div>
          </div>
        </FunctionsArea>
      </ProjectScope>
    </AppLayout>
  );
};

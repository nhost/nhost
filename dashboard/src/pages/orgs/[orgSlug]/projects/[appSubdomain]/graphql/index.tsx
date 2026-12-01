import dynamic, { type DynamicOptionsLoadingProps } from 'next/dynamic';
import type { ReactElement } from 'react';
import { AppLayout } from '@/components/layout/AppLayout';
import { ErrorMessage } from '@/components/presentational/ErrorMessage';
import { LoadingScreen } from '@/components/presentational/LoadingScreen';
import { RetryableErrorBoundary } from '@/components/presentational/RetryableErrorBoundary';
import { ProjectScope } from '@/features/orgs/guards/ProjectScope';
import { GraphQLArea } from '@/features/orgs/projects/graphql/layout';

// The download can fail, for example when a deploy removed the files an open
// tab still asks for. Next then keeps rendering this with the error instead
// of throwing, so the error boundary below never sees it. A reload fetches
// the new build's files; retrying the old ones would fail again.
function PlaygroundLoading({ error }: DynamicOptionsLoadingProps) {
  if (!error) {
    return <LoadingScreen />;
  }

  return (
    <ErrorMessage
      className="mx-auto w-full max-w-7xl px-10 pt-4"
      buttonText="Reload"
      onReset={() => window.location.reload()}
    >
      The GraphQL playground failed to load. Reload the page to try again.
    </ErrorMessage>
  );
}

// Monaco needs the browser. The playground's code is a separate download, so
// the page shows it loading meanwhile.
const GraphQLPlayground = dynamic(
  () =>
    import(
      '@/features/orgs/projects/graphql/common/components/GraphQLPlayground'
    ).then((mod) => mod.GraphQLPlayground),
  { ssr: false, loading: PlaygroundLoading },
);

export default function GraphQLPage() {
  return (
    <RetryableErrorBoundary>
      <GraphQLPlayground />
    </RetryableErrorBoundary>
  );
}

GraphQLPage.getLayout = function getLayout(page: ReactElement) {
  return (
    <AppLayout>
      <ProjectScope>
        <GraphQLArea>
          <div className="graphiql-themed flex h-full flex-col">{page}</div>
        </GraphQLArea>
      </ProjectScope>
    </AppLayout>
  );
};

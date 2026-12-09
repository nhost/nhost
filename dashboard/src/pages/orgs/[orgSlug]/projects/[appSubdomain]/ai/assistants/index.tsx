import { PlusIcon } from 'lucide-react';
import Link from 'next/link';
import { type ReactElement, useMemo } from 'react';
import { useDialog } from '@/components/common/DialogProvider';
import { UpgradeToProBanner } from '@/components/common/UpgradeToProBanner';
import { AppLayout } from '@/components/layout/AppLayout';
import { Container } from '@/components/layout/Container';
import { Alert } from '@/components/ui/v3/alert';
import { Button } from '@/components/ui/v3/button';
import { Spinner } from '@/components/ui/v3/spinner';
import { ProjectScope } from '@/features/orgs/guards/ProjectScope';
import { useRemoteApplicationGQLClient } from '@/features/orgs/hooks/useRemoteApplicationGQLClient';
import { AssistantForm } from '@/features/orgs/projects/ai/AssistantForm';
import { AssistantsList } from '@/features/orgs/projects/ai/AssistantsList';
import type { Assistant } from '@/features/orgs/projects/ai/assistants/types';
import type { GraphiteFileStore } from '@/features/orgs/projects/ai/file-stores/types';
import { AIArea } from '@/features/orgs/projects/ai/layout';
import { useIsFileStoreSupported } from '@/features/orgs/projects/common/hooks/useIsFileStoreSupported';
import { useIsGraphiteEnabled } from '@/features/orgs/projects/common/hooks/useIsGraphiteEnabled';
import { useIsPlatform } from '@/features/orgs/projects/common/hooks/useIsPlatform';
import { useCurrentOrg } from '@/features/orgs/projects/hooks/useCurrentOrg';
import { useProject } from '@/features/orgs/projects/hooks/useProject';
import {
  useGetAssistantsQuery,
  useGetGraphiteFileStoresQuery,
} from '@/generated/graphite';

// biome-ignore lint/complexity/noExcessiveCognitiveComplexity: existing violation; split this function when you change it. Never add new suppressions for this rule.
// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
export default function AssistantsPage() {
  const { openDrawer } = useDialog();
  const isPlatform = useIsPlatform();

  const { org, loading: loadingOrg } = useCurrentOrg();
  const { project, loading: loadingProject } = useProject();

  const remoteProjectGQLClient = useRemoteApplicationGQLClient();
  const { isGraphiteEnabled, loading: loadingGraphite } =
    useIsGraphiteEnabled();

  const { isFileStoreSupported, loading: fileStoreLoading } =
    useIsFileStoreSupported();

  const isProjectReady = !isPlatform || !!project;

  const {
    data: assistantsData,
    loading: assistantsLoading,
    error: assistantsError,
    refetch: assistantsRefetch,
  } = useGetAssistantsQuery({
    client: remoteProjectGQLClient,
    variables: {
      isFileStoresSupported: isFileStoreSupported ?? false,
    },
    skip: !isProjectReady || isFileStoreSupported === null || fileStoreLoading,
  });
  const {
    data: fileStoresData,
    loading: fileStoresLoading,
    error: fileStoresError,
  } = useGetGraphiteFileStoresQuery({
    client: remoteProjectGQLClient,
    skip: !isProjectReady || !isFileStoreSupported,
  });

  const assistants = useMemo<Assistant[]>(
    () => assistantsData?.graphite?.assistants || [],
    [assistantsData],
  );
  const fileStores = useMemo<GraphiteFileStore[]>(
    () => fileStoresData?.graphite?.fileStores || [],
    [fileStoresData],
  );

  const openCreateAssistantForm = () => {
    openDrawer({
      title: 'Create a new Assistant',
      component: (
        <AssistantForm
          onSubmit={assistantsRefetch}
          fileStores={isFileStoreSupported ? fileStores : undefined}
        />
      ),
    });
  };

  const isPageDataLoading =
    loadingOrg ||
    loadingProject ||
    loadingGraphite ||
    fileStoreLoading ||
    assistantsLoading ||
    fileStoresLoading;
  const shouldShowLoadingState = isPageDataLoading || !isProjectReady;

  if (shouldShowLoadingState) {
    return (
      <div className="flex h-full w-full items-center justify-center">
        <Spinner size="medium" wrapperClassName="gap-2">
          Loading Assistants...
        </Spinner>
      </div>
    );
  }

  if (isPlatform && org?.plan?.isFree) {
    return (
      <Container
        className="grid max-w-5xl grid-flow-row gap-6 bg-transparent pt-8 pb-8"
        rootClassName="bg-transparent"
      >
        <UpgradeToProBanner
          section="ai-assistants"
          title="To unlock Nhost Assistants, transfer this project to a Pro or Team organization."
          description=""
        />
      </Container>
    );
  }
  const slug = isPlatform ? org?.slug : 'local';
  const aiServiceUnavailable =
    isPlatform && !org?.plan?.isFree && !project?.config?.ai;

  if (aiServiceUnavailable || !isGraphiteEnabled) {
    return (
      <div className="w-full px-4 pt-8 pb-8">
        <Alert className="grid w-full grid-flow-col place-content-between items-center gap-2">
          <p>
            To enable graphite, configure the service first in{' '}
            <Link
              href={`/orgs/${slug}/projects/${project?.subdomain}/ai/settings`}
              rel="noopener noreferrer"
              className="text-primary hover:underline"
            >
              AI Settings
            </Link>
            .
          </p>
        </Alert>
      </div>
    );
  }

  if (assistantsError || fileStoresError) {
    throw assistantsError || fileStoresError;
  }

  if (assistants.length === 0 && !assistantsLoading) {
    return (
      <div className="w-full px-6 pt-8 pb-8">
        <div className="flex flex-col items-center justify-center space-y-5 rounded-lg border px-48 py-12 shadow-raised">
          <span className="text-6xl">🤖</span>
          <div className="flex flex-col space-y-1">
            <h2 className="text-center font-medium text-lg">
              No Assistants are configured
            </h2>
            <p className="text-center text-muted-foreground text-sm">
              All your assistants will be listed here.
            </p>
          </div>
          <div className="flex flex-row place-content-between rounded-lg">
            <Button className="w-full" onClick={openCreateAssistantForm}>
              <PlusIcon className="mr-2 h-4 w-4" />
              Create a new assistant
            </Button>
          </div>
        </div>
      </div>
    );
  }

  return (
    <div className="flex w-full flex-col overflow-x-hidden">
      <div className="flex flex-row place-content-end border-b-1 p-4">
        <Button onClick={openCreateAssistantForm}>
          <PlusIcon className="mr-2 h-4 w-4" />
          New
        </Button>
      </div>
      <div>
        <AssistantsList
          assistants={assistants}
          fileStores={isFileStoreSupported ? fileStores : undefined}
          onDelete={() => assistantsRefetch()}
          onCreateOrUpdate={() => assistantsRefetch()}
        />
      </div>
    </div>
  );
}

AssistantsPage.getLayout = function getLayout(page: ReactElement) {
  return (
    <AppLayout>
      <ProjectScope>
        <AIArea>{page}</AIArea>
      </ProjectScope>
    </AppLayout>
  );
};

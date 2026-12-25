import { SiDocker as ServicesIcon } from '@icons-pack/react-simple-icons';
import { Box, PlusIcon } from 'lucide-react';
import { useRouter } from 'next/router';
import { type ReactElement, useCallback, useEffect } from 'react';
import { useDialog } from '@/components/common/DialogProvider';
import { EmptyState } from '@/components/common/EmptyState';
import { Pagination } from '@/components/common/Pagination';
import { AppLayout } from '@/components/layout/AppLayout';
import { Button } from '@/components/ui/v3/button';
import { Spinner } from '@/components/ui/v3/spinner';
import { UpgradeBanner } from '@/features/orgs/components/UpgradeBanner';
import { ProjectScope } from '@/features/orgs/guards/ProjectScope';
import { useIsPlatform } from '@/features/orgs/projects/common/hooks/useIsPlatform';
import { useRunServices } from '@/features/orgs/projects/common/hooks/useRunServices';
import { useCurrentOrg } from '@/features/orgs/projects/hooks/useCurrentOrg';
import { RunArea } from '@/features/orgs/projects/run/layout';
import {
  RunQuickstart,
  TemplateGalleryDialog,
} from '@/features/orgs/projects/services/components/RunQuickstart';
import { ServiceDrawerTitle } from '@/features/orgs/projects/services/components/ServiceDrawerTitle';
import { ServiceForm } from '@/features/orgs/projects/services/components/ServiceForm';
import type { ServiceFormInitialData } from '@/features/orgs/projects/services/components/ServiceForm/ServiceFormTypes';
import { ServicesList } from '@/features/orgs/projects/services/components/ServicesList';
import { parseConfigFromInstallLink } from '@/features/orgs/projects/services/utils/parseConfigFromInstallLink';

export default function RunPage() {
  const isPlatform = useIsPlatform();
  const { org } = useCurrentOrg();

  if (isPlatform && !org) {
    return <Spinner wrapperClassName="py-8" />;
  }
  if (isPlatform && org.plan?.isFree) {
    return (
      <RunQuickstart
        banner={<UpgradeBanner section="run" icon={ServicesIcon} />}
      />
    );
  }

  return <RunServices />;
}

function useCreateService(refetch: () => Promise<unknown>) {
  const isPlatform = useIsPlatform();
  const {
    query: { config },
  } = useRouter();
  const { openDrawer, openAlertDialog } = useDialog();
  const openCreateServiceDialog = useCallback(
    (initialData?: ServiceFormInitialData) => {
      if (!isPlatform) {
        return;
      }
      openDrawer({
        title: <ServiceDrawerTitle>Create a new service</ServiceDrawerTitle>,
        component: <ServiceForm initialData={initialData} onSubmit={refetch} />,
      });
    },
    [isPlatform, openDrawer, refetch],
  );

  useEffect(() => {
    if (!isPlatform || typeof config !== 'string' || !config) {
      return;
    }
    try {
      openCreateServiceDialog(parseConfigFromInstallLink(config));
    } catch {
      openAlertDialog({
        title: 'Configuration not set properly',
        payload: 'The service configuration was not properly encoded',
        props: {
          primaryButtonText: 'Ok',
          hideSecondaryAction: true,
        },
      });
    }
  }, [config, isPlatform, openCreateServiceDialog, openAlertDialog]);

  return openCreateServiceDialog;
}

interface ServicesToolbarProps {
  count: number;
  onCreate?: (initialData?: ServiceFormInitialData) => void;
}

function ServicesToolbar({ count, onCreate }: ServicesToolbarProps) {
  return (
    <div className="flex flex-wrap items-center justify-between gap-3">
      <h1 className="flex items-center gap-2 font-semibold text-xl tracking-tight">
        Services
        <span className="rounded-full border bg-muted/50 px-2 py-0.5 font-medium text-muted-foreground text-xs tabular-nums">
          {count}
        </span>
      </h1>
      <div className="flex items-center gap-2 max-xs:w-full max-xs:[&>button]:flex-1">
        <TemplateGalleryDialog onCreate={onCreate} />
        {onCreate && (
          <Button onClick={() => onCreate()}>
            <PlusIcon aria-hidden className="mr-2 size-4" />
            Add service
          </Button>
        )}
      </div>
    </div>
  );
}

function RunServices() {
  const isPlatform = useIsPlatform();
  const result = useRunServices();
  const { services, loading, error, totalServicesCount, refetch } = result;
  const openCreateServiceDialog = useCreateService(refetch);

  if (services.length === 0) {
    if (loading) {
      return <Spinner wrapperClassName="py-8" />;
    }
    if (error) {
      return (
        <EmptyState
          icon={Box}
          title="Could not load services"
          action={
            <Button variant="outline" onClick={() => refetch()}>
              Try again
            </Button>
          }
        />
      );
    }
    if (totalServicesCount === 0) {
      return (
        <RunQuickstart
          onCreate={isPlatform ? openCreateServiceDialog : undefined}
        />
      );
    }
  }

  return (
    <div className="mx-auto w-full max-w-[1400px] space-y-5 px-4 pt-5 pb-20 md:px-6 lg:pt-7 xl:px-8">
      <ServicesToolbar
        count={isPlatform ? totalServicesCount : services.length}
        onCreate={isPlatform ? openCreateServiceDialog : undefined}
      />
      <ServicesList services={services} onChange={refetch} />
      {isPlatform && result.nrOfPages > 1 && (
        <Pagination
          totalNrOfPages={result.nrOfPages}
          currentPageNumber={result.currentPage}
          totalNrOfElements={totalServicesCount}
          itemsLabel="services"
          elementsPerPage={result.limit}
          onPrevPageClick={result.goToPreviousPage}
          onNextPageClick={result.goToNextPage}
          onPageChange={result.goToPage}
        />
      )}
    </div>
  );
}

RunPage.getLayout = function getLayout(page: ReactElement) {
  return (
    <AppLayout>
      <ProjectScope>
        <RunArea>{page}</RunArea>
      </ProjectScope>
    </AppLayout>
  );
};

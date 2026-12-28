import { SiHasura as HasuraIcon } from '@icons-pack/react-simple-icons';
import {
  Sparkles as AIIcon,
  DatabaseIcon,
  HardDrive as StorageIcon,
  UserIcon,
} from 'lucide-react';
import { useDialog } from '@/components/common/DialogProvider';
import { ServicesOutlinedIcon } from '@/components/ui/v3/icons/ServicesOutlinedIcon';
import { useServiceStatus } from '@/features/orgs/projects/common/hooks/useServiceStatus';
import { useSoftwareVersionsInfo } from '@/features/orgs/projects/common/hooks/useSoftwareVersionsInfo';
import { useProject } from '@/features/orgs/projects/hooks/useProject';
import { OverviewProjectHealthModal } from '@/features/orgs/projects/overview/components/OverviewProjectHealthModal';
import { ProjectHealthCard } from '@/features/orgs/projects/overview/components/ProjectHealthCard';
import { RunStatusTooltip } from '@/features/orgs/projects/overview/components/RunStatusTooltip';
import { ServiceVersionTooltip } from '@/features/orgs/projects/overview/components/ServiceVersionTooltip';
import {
  baseServices,
  findHighestImportanceState,
  type ServiceHealthInfo,
} from '@/features/orgs/projects/overview/health';
import { isNotEmptyValue } from '@/lib/utils';

const HEALTH_ICON_CLASSNAME = 'm-1 h-6 w-6';

// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
export default function OverviewProjectHealth() {
  const { project } = useProject();

  const { openDialog, closeDialog } = useDialog();

  const {
    loading: loadingVersions,
    auth: authVersionInfo,
    storage: storageVersionInfo,
    postgres: postgresVersionInfo,
    hasura: hasuraVersionInfo,
    ai: aiVersionInfo,
    isAIEnabled,
  } = useSoftwareVersionsInfo();

  const {
    loading: loadingProjectServicesHealth,
    auth: authStatus,
    storage: storageStatus,
    postgres: postgresStatus,
    hasura: hasuraStatus,
    ai: aiStatus,
    run: runStatus,
  } = useServiceStatus({
    shouldPoll: true,
  });

  if (loadingVersions || loadingProjectServicesHealth) {
    return (
      <div className="grid grid-flow-row content-start gap-6">
        <h2 className="font-semibold text-lg">Project Health</h2>
        <div className="flex flex-row flex-wrap items-center justify-start gap-2 lg:gap-2">
          <ProjectHealthCard
            isLoading
            icon={<UserIcon className={HEALTH_ICON_CLASSNAME} />}
          />
          <ProjectHealthCard
            isLoading
            icon={<DatabaseIcon className={HEALTH_ICON_CLASSNAME} />}
          />
          <ProjectHealthCard
            isLoading
            icon={<StorageIcon className={HEALTH_ICON_CLASSNAME} />}
          />
          <ProjectHealthCard
            isLoading
            icon={<HasuraIcon className={HEALTH_ICON_CLASSNAME} />}
          />
        </div>
      </div>
    );
  }

  const openHealthModal = (
    defaultExpanded?: keyof typeof baseServices | 'run',
  ) => {
    openDialog({
      component: (
        <OverviewProjectHealthModal defaultExpanded={defaultExpanded} />
      ),
      props: {
        PaperProps: { className: 'p-0 max-w-2xl w-full' },
        titleProps: {
          onClose: closeDialog,
        },
      },
      title: 'Service State',
    });
  };

  const authTooltipElem = (
    <ServiceVersionTooltip
      serviceName={baseServices['hasura-auth'].displayName}
      serviceKey="hasura-auth"
      usedVersion={authVersionInfo?.configuredVersion ?? ''}
      recommendedVersionMismatch={authVersionInfo?.isVersionMismatch}
      recommendedVersions={authVersionInfo?.recommendedVersions}
      openHealthModal={openHealthModal}
      state={authStatus?.state}
    />
  );

  const hasuraTooltipElem = (
    <ServiceVersionTooltip
      serviceName={baseServices.hasura.displayName}
      serviceKey="hasura"
      usedVersion={hasuraVersionInfo?.configuredVersion ?? ''}
      recommendedVersionMismatch={hasuraVersionInfo?.isVersionMismatch}
      recommendedVersions={hasuraVersionInfo?.recommendedVersions}
      openHealthModal={openHealthModal}
      state={hasuraStatus?.state}
    />
  );

  const postgresTooltipElem = (
    <ServiceVersionTooltip
      serviceName={baseServices.postgres.displayName}
      serviceKey="postgres"
      usedVersion={postgresVersionInfo?.configuredVersion ?? ''}
      recommendedVersionMismatch={postgresVersionInfo?.isVersionMismatch}
      recommendedVersions={postgresVersionInfo?.recommendedVersions}
      openHealthModal={openHealthModal}
      state={postgresStatus?.state}
    />
  );

  const storageTooltipElem = (
    <ServiceVersionTooltip
      serviceName={baseServices['hasura-storage'].displayName}
      serviceKey="hasura-storage"
      usedVersion={storageVersionInfo?.configuredVersion ?? ''}
      recommendedVersionMismatch={storageVersionInfo?.isVersionMismatch}
      recommendedVersions={storageVersionInfo?.recommendedVersions}
      openHealthModal={openHealthModal}
      state={storageStatus?.state}
    />
  );

  const aiTooltipElem = (
    <ServiceVersionTooltip
      serviceName={baseServices.ai.displayName}
      serviceKey="ai"
      usedVersion={aiVersionInfo?.configuredVersion ?? ''}
      recommendedVersionMismatch={aiVersionInfo?.isVersionMismatch}
      recommendedVersions={aiVersionInfo?.recommendedVersions}
      openHealthModal={openHealthModal}
      state={aiStatus?.state}
    />
  );

  const runServices = Object.values(runStatus).filter(
    (service): service is ServiceHealthInfo =>
      isNotEmptyValue(service) && service.name.startsWith('run-'),
  );

  const runServicesStates = runServices
    .map((service) => service?.state)
    .filter((service) => isNotEmptyValue(service));

  const runServicesState = findHighestImportanceState(runServicesStates);

  return (
    <div className="grid grid-flow-row content-start gap-6">
      <h2 className="font-semibold text-lg">Project Health</h2>

      {project && (
        <div className="flex flex-row flex-wrap items-center justify-start gap-2 lg:gap-2">
          <ProjectHealthCard
            icon={<UserIcon className={HEALTH_ICON_CLASSNAME} />}
            serviceName={baseServices['hasura-auth'].displayName}
            tooltip={authTooltipElem}
            isVersionMismatch={authVersionInfo?.isVersionMismatch}
            state={authStatus?.state}
          />
          <ProjectHealthCard
            icon={<DatabaseIcon className={HEALTH_ICON_CLASSNAME} />}
            serviceName={baseServices.postgres.displayName}
            tooltip={postgresTooltipElem}
            isVersionMismatch={postgresVersionInfo?.isVersionMismatch}
            state={postgresStatus?.state}
          />
          <ProjectHealthCard
            icon={<StorageIcon className={HEALTH_ICON_CLASSNAME} />}
            serviceName={baseServices['hasura-storage'].displayName}
            tooltip={storageTooltipElem}
            isVersionMismatch={storageVersionInfo?.isVersionMismatch}
            state={storageStatus?.state}
          />
          <ProjectHealthCard
            icon={<HasuraIcon className={HEALTH_ICON_CLASSNAME} />}
            serviceName={baseServices.hasura.displayName}
            tooltip={hasuraTooltipElem}
            isVersionMismatch={hasuraVersionInfo?.isVersionMismatch}
            state={hasuraStatus?.state}
          />
          {isAIEnabled && (
            <ProjectHealthCard
              icon={<AIIcon className={HEALTH_ICON_CLASSNAME} />}
              serviceName={baseServices.ai.displayName}
              tooltip={aiTooltipElem}
              isVersionMismatch={aiVersionInfo?.isVersionMismatch}
              state={aiStatus?.state}
            />
          )}
          {runServices.length > 0 && (
            <ProjectHealthCard
              icon={<ServicesOutlinedIcon className={HEALTH_ICON_CLASSNAME} />}
              serviceName="Run services"
              tooltip={
                <RunStatusTooltip
                  servicesStatusInfo={Object.values(runServices)}
                  openHealthModal={openHealthModal}
                />
              }
              state={runServicesState}
            />
          )}
        </div>
      )}
    </div>
  );
}

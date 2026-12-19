import { CircleOff, Plus, Settings, TriangleAlert } from 'lucide-react';

import { FeatureSidebar } from '@/components/layout/FeatureSidebar';
import SidebarNoticeRow from '@/components/layout/SidebarNoticeRow/SidebarNoticeRow';

import { Button } from '@/components/ui/v3/button';
import {
  Tabs,
  TabsContent,
  TabsList,
  TabsTrigger,
} from '@/components/ui/v3/tabs';
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/v3/tooltip';

import { describeCronSchedule } from '@/features/orgs/projects/events/common/components/CronScheduleInput/cron-schedule';
import CronJobListItem from '@/features/orgs/projects/events/cron-jobs/components/CronJobListItem';
import {
  CronJobsSidebarError,
  CronJobsSidebarLoading,
} from '@/features/orgs/projects/events/cron-jobs/components/CronJobsSidebarStatus';

import { CreateCronTriggerForm } from '@/features/orgs/projects/events/cron-triggers/components/CreateCronTriggerForm';
import CronTriggerListItem from '@/features/orgs/projects/events/cron-triggers/components/CronTriggersBrowserSidebar/CronTriggerListItem';

import { cn } from '@/lib/utils';

import type { SqlJobsModel } from './useSqlJobsModel';

interface SidebarProps {
  model: SqlJobsModel;
  collapse: () => void;
}
export default function SqlJobsSidebar(model: SqlJobsModel) {
  const { router, basePath, kind } = model;
  return (
    <FeatureSidebar className="w-60 shrink-0 pt-0 sm:pt-0">
      {(collapse) => (
        <Tabs
          value={kind}
          onValueChange={(value) => {
            router.push(
              value === 'sql' ? `${basePath}?tab=sql` : basePath,
              undefined,
              { scroll: false },
            );
          }}
        >
          <div className="sticky top-0 z-10 bg-background px-2 pt-2.5 pb-2">
            <TabsList aria-label="Job type" className="h-9 w-full">
              <TabsTrigger value="webhook" className="flex-1 gap-1.5 py-1">
                Webhook
                {Boolean(model.webhook.data?.length) && (
                  <span className="font-normal text-muted-foreground text-xs">
                    {model.webhook.data?.length}
                  </span>
                )}
              </TabsTrigger>
              <TabsTrigger value="sql" className="flex-1 gap-1.5 py-1">
                SQL
                {model.installed &&
                  !model.wrongDatabase &&
                  Boolean(model.jobs.data?.length) && (
                    <span className="font-normal text-muted-foreground text-xs">
                      {model.jobs.data?.length}
                    </span>
                  )}
              </TabsTrigger>
            </TabsList>
            <SidebarActions model={model} collapse={collapse} />{' '}
          </div>
          <WebhookList model={model} collapse={collapse} />
          <SqlList model={model} collapse={collapse} />{' '}
        </Tabs>
      )}
    </FeatureSidebar>
  );
}
function SidebarActions({ model, collapse }: SidebarProps) {
  const {
    router,
    basePath,
    settingsSelected,
    extension,
    installed,
    setForm,
    kind,
    sqlError,
    sqlLoading,
    wrongDatabase,
    canCreateJob,
  } = model;
  return (
    <div className="flex items-center gap-1 pt-1 empty:hidden">
      {kind === 'webhook' ? (
        <CreateCronTriggerForm />
      ) : (
        extension &&
        (installed || wrongDatabase) &&
        !sqlLoading &&
        !sqlError && (
          <>
            <Button
              variant="link"
              className="!text-sm+ flex min-w-0 flex-1 justify-between px-[0.625rem] text-primary hover:bg-accent hover:no-underline disabled:text-disabled"
              disabled={!canCreateJob}
              onClick={() => {
                collapse();
                setForm({});
              }}
            >
              New SQL Job <Plus className="h-4 w-4" />
            </Button>
            {installed && !wrongDatabase && (
              <Tooltip>
                <TooltipTrigger asChild>
                  <Button
                    variant="subtle"
                    size="icon-sm"
                    aria-label="SQL scheduler settings"
                    aria-current={settingsSelected ? 'page' : undefined}
                    className={cn(settingsSelected && 'text-primary')}
                    onClick={() => {
                      collapse();
                      router.push(`${basePath}/settings`);
                    }}
                  >
                    <Settings />
                  </Button>
                </TooltipTrigger>
                <TooltipContent>SQL scheduler settings</TooltipContent>
              </Tooltip>
            )}
          </>
        )
      )}
    </div>
  );
}
function WebhookList({ model, collapse }: SidebarProps) {
  const { webhook } = model;
  return (
    <TabsContent value="webhook" className="mt-0 px-2 pb-4">
      {webhook.isLoading ? (
        <CronJobsSidebarLoading />
      ) : webhook.isError ? (
        <CronJobsSidebarError
          message="Webhook jobs could not be loaded."
          onRetry={() => webhook.refetch()}
        />
      ) : webhook.data?.length ? (
        webhook.data.map((job) => (
          <CronTriggerListItem
            key={job.name}
            cronTrigger={job}
            onNavigate={collapse}
          />
        ))
      ) : (
        <p className="p-2.5 text-muted-foreground text-sm">
          No webhook jobs yet
        </p>
      )}
    </TabsContent>
  );
}
function SqlList({ model, collapse }: SidebarProps) {
  const {
    extension,
    installed,
    sqlError,
    sqlLoading,
    wrongDatabase,
    retrySqlJobs,
  } = model;
  return (
    <TabsContent value="sql" className="mt-0 px-2 pb-4">
      {sqlLoading ? (
        <CronJobsSidebarLoading />
      ) : sqlError ? (
        <CronJobsSidebarError
          message="SQL jobs could not be loaded."
          onRetry={retrySqlJobs}
        />
      ) : !extension || wrongDatabase ? (
        <UnavailableNotice model={model} collapse={collapse} />
      ) : (
        installed && <InstalledJobRows model={model} collapse={collapse} />
      )}
    </TabsContent>
  );
}
function InstalledJobRows({ model, collapse }: SidebarProps) {
  const { jobId, basePath, jobs, setExtensionDialog, notPreloaded } = model;
  return (
    <>
      {notPreloaded && (
        <SidebarNoticeRow
          icon={<TriangleAlert />}
          tone="warning"
          onClick={() => {
            collapse();
            setExtensionDialog('preload');
          }}
        >
          Configure preload
        </SidebarNoticeRow>
      )}
      {jobs.data?.map((job) => (
        <CronJobListItem
          key={job.jobid}
          href={`${basePath}/sql/${job.jobid}`}
          name={job.jobname ?? `Job ${job.jobid}`}
          selected={job.jobid === jobId}
          schedule={describeCronSchedule(job.schedule)}
          paused={!job.active}
          onNavigate={collapse}
        />
      ))}
      {!jobs.data?.length && (
        <p className="p-2.5 text-muted-foreground text-sm">No SQL jobs yet</p>
      )}
    </>
  );
}

function UnavailableNotice({ model, collapse }: SidebarProps) {
  const { router, basePath, notice, wrongDatabase } = model;
  return (
    <SidebarNoticeRow
      icon={wrongDatabase ? <TriangleAlert /> : <CircleOff />}
      tone={wrongDatabase ? 'warning' : 'muted'}
      selected={notice === 'sql'}
      onClick={() => {
        collapse();
        router.push(`${basePath}?notice=sql`);
      }}
    >
      {wrongDatabase ? 'Different database' : 'pg_cron not available'}
    </SidebarNoticeRow>
  );
}

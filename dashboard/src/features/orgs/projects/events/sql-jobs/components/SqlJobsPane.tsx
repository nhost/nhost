import {
  CircleOff,
  SquareTerminal,
  TriangleAlert,
  Webhook,
} from 'lucide-react';

import { EmptyState } from '@/components/common/EmptyState';

import { RetryableErrorBoundary } from '@/components/presentational/RetryableErrorBoundary';
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/v3/alert';

import { Button } from '@/components/ui/v3/button';

import { CronJobsSidebarLoading } from '@/features/orgs/projects/events/cron-jobs/components/CronJobsSidebarStatus';

import { CreateCronTriggerForm } from '@/features/orgs/projects/events/cron-triggers/components/CreateCronTriggerForm';

import { CronTriggerView } from '@/features/orgs/projects/events/cron-triggers/components/CronTriggerView';

import CronSettings from './CronSettings';
import SqlJobDetails from './SqlJobDetails';

import type { SqlJobsModel } from './useSqlJobsModel';

function renderDetails(model: SqlJobsModel) {
  const {
    selectedJob,
    jobActionsDisabled,
    jobId,
    timezone,
    setForm,
    confirmDelete,
    toggleJob,
    notPreloaded,
    setExtensionDialog,
  } = model;
  if (selectedJob) {
    return (
      <SqlJobDetails
        key={selectedJob.jobid}
        job={selectedJob}
        timezone={timezone}
        disabled={jobActionsDisabled}
        onEdit={() => setForm({ job: selectedJob })}
        onDelete={() => confirmDelete(selectedJob)}
        onToggle={() => toggleJob(selectedJob)}
        onConfigurePreload={
          notPreloaded ? () => setExtensionDialog('preload') : undefined
        }
      />
    );
  }
  if (jobId) {
    return (
      <EmptyState
        icon={SquareTerminal}
        title="SQL job not found"
        description="Select another job from the sidebar."
      />
    );
  }
  return null;
}
function renderStatus(model: SqlJobsModel) {
  const {
    state,
    extension,
    sqlError,
    sqlLoading,
    database,
    wrongDatabase,
    retrySqlJobs,
  } = model;
  if (sqlLoading) {
    return (
      <div className="p-6">
        <CronJobsSidebarLoading />
      </div>
    );
  }
  if (sqlError) {
    return (
      <div className="p-6">
        <Alert variant="destructive">
          <AlertTitle>SQL jobs could not be loaded</AlertTitle>
          <AlertDescription>
            <Button variant="link" size="inline" onClick={retrySqlJobs}>
              Try again
            </Button>
          </AlertDescription>
        </Alert>
      </div>
    );
  }
  if (!extension || wrongDatabase) {
    return (
      <div className="p-6">
        {wrongDatabase ? (
          <Alert variant="warning">
            <TriangleAlert />
            <AlertTitle>Different scheduler database</AlertTitle>
            <AlertDescription>
              pg_cron is configured in {state.data?.schedulerDatabase}, but the
              default data source connects to {database}. The extension can only
              be installed in the scheduler database. Update your Postgres
              configuration or data source before enabling it here.
            </AlertDescription>
          </Alert>
        ) : (
          <Alert>
            <CircleOff />
            <AlertTitle>pg_cron not available</AlertTitle>
            <AlertDescription>
              The default database does not offer the pg_cron extension. Use a
              Postgres image that includes it.
            </AlertDescription>
          </Alert>
        )}
      </div>
    );
  }
  return null;
}
function renderLanding(model: SqlJobsModel) {
  const {
    webhook,
    installed,
    jobs,
    setForm,
    kind,
    wrongDatabase,
    canCreateJob,
  } = model;
  const webhookLanding = kind === 'webhook' && webhook.isSuccess;
  const hasWebhooks = Boolean(webhook.data?.length);
  const sqlLanding =
    kind === 'sql' && installed && !wrongDatabase && jobs.isSuccess;
  const hasSqlJobs = Boolean(jobs.data?.length);
  if (webhookLanding || sqlLanding) {
    return (
      <JobLanding
        webhookLanding={webhookLanding}
        hasJobs={webhookLanding ? hasWebhooks : hasSqlJobs}
        canCreateJob={canCreateJob}
        onCreate={() => setForm({})}
      />
    );
  }
  return (
    <EmptyState
      icon={kind === 'sql' ? SquareTerminal : Webhook}
      title="Cron jobs"
      description="Select a job from the sidebar to get started."
    />
  );
}
export default function SqlJobsPane(model: SqlJobsModel) {
  const {
    cronTriggerSlug,
    jobId,
    notice,
    settingsSelected,
    extension,
    installed,
    setExtensionDialog,
    kind,
    sqlError,
    sqlLoading,
    wrongDatabase,
  } = model;
  if (typeof cronTriggerSlug === 'string') {
    return (
      <RetryableErrorBoundary key={cronTriggerSlug}>
        <CronTriggerView />
      </RetryableErrorBoundary>
    );
  }
  if (
    kind === 'sql' &&
    !sqlLoading &&
    !sqlError &&
    extension &&
    !installed &&
    !wrongDatabase
  ) {
    return (
      <section className="grid min-h-full place-content-center justify-items-center gap-3 p-6 text-center">
        <SquareTerminal aria-hidden className="size-12 text-muted-foreground" />
        <h2 className="font-medium text-2xl tracking-tight">Turn on pg_cron</h2>
        <p className="max-w-sm text-muted-foreground">
          SQL jobs run inside your database with the pg_cron extension. Turn it
          on to start scheduling SQL.
        </p>
        <Button className="mt-3" onClick={() => setExtensionDialog('install')}>
          Enable pg_cron
        </Button>
      </section>
    );
  }
  if (settingsSelected || jobId || notice) {
    const content =
      renderStatus(model) ?? renderSettings(model) ?? renderDetails(model);
    if (content) {
      return content;
    }
  }
  return renderLanding(model);
}

function renderSettings(model: SqlJobsModel) {
  const {
    settingsSelected,
    installed,
    state,
    jobs,
    mutation,
    canCreateJob,
    confirmDisable,
    retentionJob,
    basePath,
    setForm,
  } = model;
  if (settingsSelected && installed && state.data) {
    return (
      <CronSettings
        state={state.data}
        canCreateJob={canCreateJob}
        canDisable={Boolean(jobs.data) && !mutation.isPending}
        onDisable={confirmDisable}
        retentionJob={retentionJob}
        retentionJobHref={
          retentionJob ? `${basePath}/sql/${retentionJob.jobid}` : undefined
        }
        onCreateRetentionJob={() =>
          setForm({
            initialValues: {
              jobname: 'cleanup-cron-run-history',
              schedule: '0 5 * * *',
              command:
                "DELETE FROM cron.job_run_details\nWHERE end_time < now() - interval '7 days';",
            },
          })
        }
      />
    );
  }
  return null;
}

function JobLanding({
  webhookLanding,
  hasJobs,
  canCreateJob,
  onCreate,
}: {
  webhookLanding: boolean;
  hasJobs: boolean;
  canCreateJob: boolean;
  onCreate: () => void;
}) {
  const Icon = webhookLanding ? Webhook : SquareTerminal;
  const noun = webhookLanding ? 'webhook' : 'SQL';
  return (
    <section className="grid min-h-full place-content-center justify-items-center gap-3 p-6 text-center">
      <Icon aria-hidden className="size-12 text-muted-foreground" />
      <h2 className="font-medium text-2xl tracking-tight">
        {hasJobs
          ? `${noun === 'SQL' ? 'SQL' : 'Webhook'} jobs`
          : `No ${noun} jobs yet`}
      </h2>
      <p className="max-w-sm text-muted-foreground">
        {hasJobs
          ? `Select a ${noun} job from the sidebar or create a new one.`
          : webhookLanding
            ? 'Create your first job to call a webhook URL on a schedule.'
            : 'Create your first job to run a SQL command on a schedule.'}
      </p>
      {webhookLanding ? (
        <CreateCronTriggerForm emptyState />
      ) : (
        <Button className="mt-3" disabled={!canCreateJob} onClick={onCreate}>
          Create SQL job
        </Button>
      )}
    </section>
  );
}

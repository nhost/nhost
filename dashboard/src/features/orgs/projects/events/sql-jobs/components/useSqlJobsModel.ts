import { useRouter } from 'next/router';
import { useEffect, useState } from 'react';

import { usePostgresExtensionsQuery } from '@/features/orgs/projects/common/extensions/hooks/usePostgresExtensionsQuery';
import { usePreloadedLibrariesQuery } from '@/features/orgs/projects/common/extensions/hooks/usePreloadedLibrariesQuery';

import { cronJobsPath } from '@/features/orgs/projects/events/cron-jobs/cron-jobs-path';

import { useGetCronTriggers } from '@/features/orgs/projects/events/cron-triggers/hooks/useGetCronTriggers';
import { SQL_JOBS_DATA_SOURCE } from '@/features/orgs/projects/events/sql-jobs/api';

import {
  deleteSqlJobChange,
  disableCronChange,
  setSqlJobActiveChange,
} from '@/features/orgs/projects/events/sql-jobs/sql';
import type {
  SqlJob,
  SqlJobChange,
  SqlJobValues,
} from '@/features/orgs/projects/events/sql-jobs/types';
import {
  useCronState,
  useSqlJobMutation,
  useSqlJobs,
} from '@/features/orgs/projects/events/sql-jobs/use-sql-jobs';
import { execPromiseWithErrorToast } from '@/features/orgs/utils/execPromiseWithErrorToast';

interface Confirmation {
  title: string;
  description: string;
  label: string;
  change: SqlJobChange;
  returnToList: boolean;
}

function useJobRoute() {
  const router = useRouter();
  const { orgSlug, appSubdomain, cronTriggerSlug, jobId, notice } =
    router.query;
  const basePath = cronJobsPath(orgSlug, appSubdomain);
  const settingsSelected = router.pathname.endsWith('/cron-jobs/settings');
  const kind =
    jobId ||
    settingsSelected ||
    notice === 'sql' ||
    (!cronTriggerSlug && router.query.tab === 'sql')
      ? 'sql'
      : 'webhook';
  return {
    router,
    basePath,
    cronTriggerSlug,
    jobId,
    notice,
    kind,
    settingsSelected,
  };
}
function useJobDialogs(path: string) {
  const [extensionDialog, setExtensionDialog] = useState<
    'install' | 'preload' | null
  >(null);
  const [paneScrolled, setPaneScrolled] = useState(false);
  // A new job opens at the top, so its header starts flat again.
  // biome-ignore lint/correctness/useExhaustiveDependencies: reset on navigation
  useEffect(() => {
    setPaneScrolled(false);
  }, [path]);
  const [form, setForm] = useState<{
    job?: SqlJob;
    initialValues?: Partial<SqlJobValues>;
  } | null>(null);
  const [confirmation, setConfirmation] = useState<Confirmation | null>(null);
  return {
    extensionDialog,
    setExtensionDialog,
    paneScrolled,
    setPaneScrolled,
    form,
    setForm,
    confirmation,
    setConfirmation,
  };
}
function useSchedulerQueries() {
  const webhook = useGetCronTriggers();
  const catalog = usePostgresExtensionsQuery(SQL_JOBS_DATA_SOURCE);
  const running = usePreloadedLibrariesQuery(SQL_JOBS_DATA_SOURCE);
  const state = useCronState();
  const extension = catalog.data?.find(({ name }) => name === 'pg_cron');
  const installed = Boolean(extension?.installed_version);
  const preloaded = running.data?.includes('pg_cron') ?? false;
  const jobs = useSqlJobs(installed);
  const mutation = useSqlJobMutation();
  return {
    state,
    webhook,
    extension,
    installed,
    jobs,
    mutation,
    catalog,
    running,
    preloaded,
  };
}
function useSchedulerData() {
  const queries = useSchedulerQueries();
  const { state, installed, jobs, mutation, catalog, running, preloaded } =
    queries;
  const timezone =
    state.data?.settings.find(({ name }) => name === 'cron.timezone')
      ?.setting ?? 'GMT';
  const sqlError =
    catalog.error ??
    state.error ??
    running.error ??
    (installed ? jobs.error : null);
  const sqlLoading =
    catalog.isLoading ||
    state.isLoading ||
    running.isLoading ||
    (installed && jobs.isLoading);
  const database = state.data?.database;
  const wrongDatabase = Boolean(
    state.data?.schedulerDatabase && state.data.schedulerDatabase !== database,
  );
  const canCreateJob = Boolean(
    database &&
      installed &&
      preloaded &&
      !wrongDatabase &&
      !sqlError &&
      !sqlLoading,
  );
  const notPreloaded = installed && !preloaded && !wrongDatabase;
  const jobActionsDisabled = !canCreateJob || mutation.isPending;

  const retentionJob = jobs.data?.find((job) =>
    /delete\s+from\s+cron\.job_run_details/i.test(job.command),
  );

  return {
    ...queries,
    timezone,
    sqlError,
    sqlLoading,
    database,
    wrongDatabase,
    canCreateJob,
    notPreloaded,
    jobActionsDisabled,
    retentionJob,
  };
}
function useSqlJobsData() {
  const route = useJobRoute();
  const dialogs = useJobDialogs(route.router.asPath);
  const data = useSchedulerData();
  const selectedJob = data.jobs.data?.find((job) => job.jobid === route.jobId);
  return { ...route, ...dialogs, ...data, selectedJob };
}
type ActionInputs = Pick<
  ReturnType<typeof useSqlJobsData>,
  | 'database'
  | 'jobs'
  | 'jobId'
  | 'mutation'
  | 'setConfirmation'
  | 'catalog'
  | 'running'
  | 'state'
  | 'installed'
>;
function jobActions({
  database,
  jobs,
  jobId,
  mutation,
  setConfirmation,
  catalog,
  running,
  state,
  installed,
}: ActionInputs) {
  function confirmDelete(job: SqlJob) {
    if (!database) {
      return;
    }
    mutation.reset();
    setConfirmation({
      title: `Delete ${job.jobname ?? `Job ${job.jobid}`}?`,
      label: 'Delete job',
      description:
        'This removes the job from the scheduler. Recorded run history is kept in Postgres. A currently running command is not cancelled.',
      change: deleteSqlJobChange(job, database),
      returnToList: job.jobid === jobId,
    });
  }

  function confirmDisable() {
    if (!database || !jobs.data) {
      return;
    }
    mutation.reset();
    setConfirmation({
      title: 'Disable pg_cron?',
      label: 'Disable pg_cron',
      description:
        'This uninstalls pg_cron and permanently deletes all SQL jobs and their run history. It does not affect webhook jobs. A local down migration can recreate job definitions, but cannot restore run history. The library stays preloaded.',
      change: disableCronChange(jobs.data, database),
      returnToList: true,
    });
  }

  function toggleJob(job: SqlJob) {
    if (database) {
      changeJob(setSqlJobActiveChange(job, database));
    }
  }

  function retrySqlJobs() {
    catalog.refetch();
    running.refetch();
    state.refetch();
    if (installed) {
      jobs.refetch();
    }
  }

  async function changeJob(change: SqlJobChange, onSuccess?: () => void) {
    await execPromiseWithErrorToast(
      async () => {
        await mutation.mutateAsync(change);
        onSuccess?.();
      },
      {
        loadingMessage: 'Updating SQL jobs...',
        successMessage: 'SQL jobs updated.',
        errorMessage: 'Could not update SQL jobs.',
      },
    );
  }

  return { confirmDelete, confirmDisable, toggleJob, retrySqlJobs, changeJob };
}
export function useSqlJobsModel() {
  const data = useSqlJobsData();
  return { ...data, ...jobActions(data) };
}
export type SqlJobsModel = ReturnType<typeof useSqlJobsModel>;

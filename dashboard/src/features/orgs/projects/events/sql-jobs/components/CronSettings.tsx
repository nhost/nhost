import { zodResolver } from '@hookform/resolvers/zod';
import { useEffect, useMemo } from 'react';
import { useController, useForm } from 'react-hook-form';
import { z } from 'zod';
import { FormCombobox } from '@/components/form/FormCombobox';
import { FormInput } from '@/components/form/FormInput';
import {
  SettingsCard,
  SettingsCardContent,
  SettingsCardFooter,
  SettingsCardHeader,
} from '@/components/layout/SettingsCard';
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/v3/alert';
import { Button, ButtonWithLoading } from '@/components/ui/v3/button';
import { Form } from '@/components/ui/v3/form';
import { Spinner } from '@/components/ui/v3/spinner';
import { Switch } from '@/components/ui/v3/switch';
import { GitHubConnectedNotice } from '@/features/orgs/projects/common/components/settings/GitHubConnectedNotice';
import { useIsPlatform } from '@/features/orgs/projects/common/hooks/useIsPlatform';
import type {
  CronState,
  SqlJob,
} from '@/features/orgs/projects/events/sql-jobs/types';
import { useLocalMimirClient } from '@/features/orgs/projects/hooks/useLocalMimirClient';
import { useProject } from '@/features/orgs/projects/hooks/useProject';
import { execPromiseWithErrorToast } from '@/features/orgs/utils/execPromiseWithErrorToast';
import {
  useGetCronSettingsQuery,
  useUpdateCronSettingsMutation,
} from '@/generated/graphql';
import { useSettingsDisabled } from '@/hooks/useSettingsDisabled';
import HistoryIndexNotice from './HistoryIndexNotice';
import RetentionSettings from './RetentionSettings';
import { timezoneOptions } from './timezone-options';

export const cronSettingsSchema = z.object({
  timezone: z
    .string()
    .trim()
    .refine((value) => {
      try {
        new Intl.DateTimeFormat('en', { timeZone: value });
        return true;
      } catch {
        return false;
      }
    }, 'Select a time zone.'),
  maxRunningJobs: z
    .number({ error: 'Enter a number.' })
    .int()
    .min(0)
    .max(2147483647),
  logRun: z.boolean(),
});

type CronSettingsValues = z.infer<typeof cronSettingsSchema>;

interface CronSettingsProps {
  state: CronState;
  canCreateJob: boolean;
  onCreateRetentionJob: VoidFunction;
  canDisable: boolean;
  onDisable: VoidFunction;
  retentionJob?: SqlJob;
  retentionJobHref?: string;
}

type CronFormProps = Pick<
  CronSettingsProps,
  | 'state'
  | 'canCreateJob'
  | 'onCreateRetentionJob'
  | 'retentionJob'
  | 'retentionJobHref'
>;
function CronConfigForm({ state, ...retention }: CronFormProps) {
  const config = useCronConfig(state);
  const { configured, form, saving, logRun, values } = config;
  const submit = createSubmit(config);
  const status = renderConfigStatus(configured);
  if (status) {
    return status;
  }
  const zones = timezoneOptions(form.getValues('timezone') || values.timezone);

  return (
    <Form {...form}>
      <form onSubmit={form.handleSubmit(submit)}>
        <SettingsCard>
          <SettingsCardHeader
            title="Scheduler"
            description={
              config.isPlatform
                ? 'Applies to every SQL job. Saving restarts Postgres and causes a short downtime.'
                : 'Applies to every SQL job. Saved to nhost.toml. Run nhost up to apply.'
            }
          />
          <SettingsCardContent className="mt-4">
            <fieldset className="grid gap-6" disabled={saving}>
              <div className="grid gap-6 sm:grid-cols-2">
                <FormCombobox
                  control={form.control}
                  name="timezone"
                  label="Time zone"
                  placeholder="Select a time zone"
                  searchPlaceholder="Search time zones"
                  emptyText="No time zone found."
                  options={zones}
                  className="w-full"
                  disabled={saving}
                />
                <FormInput
                  control={form.control}
                  name="maxRunningJobs"
                  label={`Maximum concurrent jobs (${config.minJobs} to ${config.maxJobs})`}
                  type="number"
                  transform={{
                    in: (value) => (Number.isNaN(value) ? '' : value),
                    out: (event) => event.target.valueAsNumber,
                  }}
                />
              </div>
              <div className="mt-4 flex items-start justify-between gap-4">
                <div>
                  <p className="font-medium text-sm">Record job runs</p>
                  <p className="text-muted-foreground text-sm">
                    Keeps a run history for every SQL job.
                  </p>
                </div>
                <Switch
                  type="button"
                  aria-label="Record job runs"
                  checked={logRun.value}
                  onCheckedChange={logRun.onChange}
                  onBlur={logRun.onBlur}
                  ref={logRun.ref}
                  disabled={saving}
                />
              </div>
              {logRun.value && (
                <RetentionSettings {...retention} saving={saving} />
              )}
            </fieldset>
          </SettingsCardContent>
          <SettingsCardFooter>
            <ButtonWithLoading
              type="submit"
              loading={saving}
              disabled={!form.formState.isDirty}
            >
              {config.isPlatform
                ? 'Save and restart Postgres'
                : 'Save settings'}
            </ButtonWithLoading>
          </SettingsCardFooter>
        </SettingsCard>
      </form>
    </Form>
  );
}

export default function CronSettings({
  canDisable,
  onDisable,
  state,
  canCreateJob,
  onCreateRetentionJob,
  retentionJob,
  retentionJobHref,
}: CronSettingsProps) {
  const settingsDisabled = useSettingsDisabled();
  return (
    <div className="mx-auto flex max-w-3xl flex-col gap-6 p-6">
      <h1 className="font-semibold text-xl">SQL scheduler settings</h1>
      <GitHubConnectedNotice />
      <HistoryIndexNotice disabled={!canDisable} />
      {settingsDisabled ? (
        <Alert>
          <AlertTitle>Project configuration is unavailable</AlertTitle>
          <AlertDescription>
            Configure pg_cron in your PostgreSQL server configuration.
          </AlertDescription>
        </Alert>
      ) : (
        <CronConfigForm
          state={state}
          canCreateJob={canCreateJob}
          onCreateRetentionJob={onCreateRetentionJob}
          retentionJob={retentionJob}
          retentionJobHref={retentionJobHref}
        />
      )}
      <SettingsCard>
        <SettingsCardHeader
          title="Disable pg_cron"
          description="Deletes every SQL job and its run history. Webhook jobs are not affected."
          actions={
            <Button
              variant="destructive"
              disabled={!canDisable}
              onClick={onDisable}
            >
              Disable pg_cron
            </Button>
          }
        />
      </SettingsCard>
    </div>
  );
}

function useCronConfig(state: CronState) {
  const concurrencySetting = state.settings.find(
    ({ name }) => name === 'cron.max_running_jobs',
  );
  const minJobs = Number(concurrencySetting?.min_val ?? 0);
  const maxJobs = Number(concurrencySetting?.max_val ?? 2147483647);
  const isPlatform = useIsPlatform();
  const localClient = useLocalMimirClient();
  const { project } = useProject();
  const options = isPlatform ? {} : { client: localClient };
  const configured = useGetCronSettingsQuery({
    variables: { appId: project?.id },
    skip: !project?.id,
    ...options,
  });
  const [update, { loading: saving }] = useUpdateCronSettingsMutation(options);
  const cron = configured.data?.config?.postgres.settings?.extensions?.cron;
  const values = useMemo(
    () => ({
      timezone: cron?.timezone ?? 'GMT',
      maxRunningJobs: cron?.maxRunningJobs ?? 32,
      logRun: cron?.logRun !== 'off',
    }),
    [cron?.timezone, cron?.maxRunningJobs, cron?.logRun],
  );
  const form = useForm<CronSettingsValues>({
    defaultValues: values,
    resolver: zodResolver(cronSettingsSchema),
  });
  const { field: logRun } = useController({
    control: form.control,
    name: 'logRun',
  });
  useEffect(() => {
    form.reset(values);
  }, [form, values]);

  return {
    minJobs,
    maxJobs,
    isPlatform,
    configured,
    form,
    saving,
    logRun,
    values,
    project,
    update,
  };
}
function createSubmit({
  minJobs,
  maxJobs,
  isPlatform,
  project,
  configured,
  update,
  form,
}: ReturnType<typeof useCronConfig>) {
  async function submit(next: CronSettingsValues) {
    if (next.maxRunningJobs < minJobs || next.maxRunningJobs > maxJobs) {
      form.setError('maxRunningJobs', {
        message: `This server accepts between ${minJobs} and ${maxJobs} concurrent jobs.`,
      });
      return;
    }
    await execPromiseWithErrorToast(
      async () => {
        await update({
          variables: {
            appId: project!.id,
            timezone: next.timezone,
            maxRunningJobs: next.maxRunningJobs,
            logRun: next.logRun ? 'on' : 'off',
          },
        });
        form.reset(next);
        await configured.refetch();
      },
      {
        loadingMessage: 'Saving pg_cron settings...',
        successMessage: isPlatform
          ? 'Settings saved. Postgres will restart to apply them.'
          : 'Settings saved. Run nhost up to apply them.',
        errorMessage: 'Could not save pg_cron settings.',
      },
    );
  }

  return submit;
}

function renderConfigStatus(
  configured: ReturnType<typeof useCronConfig>['configured'],
) {
  if (configured.loading) {
    return <Spinner />;
  }
  if (configured.error || !configured.data?.config) {
    return (
      <Alert variant="destructive">
        <AlertDescription>
          {configured.error?.message ?? 'The project settings are unavailable.'}
        </AlertDescription>
      </Alert>
    );
  }

  return null;
}

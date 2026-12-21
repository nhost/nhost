import { zodResolver } from '@hookform/resolvers/zod';
import { useState } from 'react';
import { useForm } from 'react-hook-form';
import { z } from 'zod';
import { DiscardChangesDialog } from '@/components/common/DiscardChangesDialog';
import { FormCodeEditor } from '@/components/form/FormCodeEditor';
import { FormInput } from '@/components/form/FormInput';
import { Alert, AlertDescription } from '@/components/ui/v3/alert';
import { Button, ButtonWithLoading } from '@/components/ui/v3/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/v3/dialog';
import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormMessage,
} from '@/components/ui/v3/form';
import { Switch } from '@/components/ui/v3/switch';
import { CronScheduleInput } from '@/features/orgs/projects/events/common/components/CronScheduleInput';
import {
  createSqlJobChange,
  editSqlJobChange,
} from '@/features/orgs/projects/events/sql-jobs/sql';
import {
  SQL_EDITOR_EXTENSIONS,
  SQL_EDITOR_SETUP,
} from '@/features/orgs/projects/events/sql-jobs/sql-editor';
import type {
  SqlJob,
  SqlJobValues,
} from '@/features/orgs/projects/events/sql-jobs/types';
import { useSqlJobMutation } from '@/features/orgs/projects/events/sql-jobs/use-sql-jobs';
import { execPromiseWithErrorToast } from '@/features/orgs/utils/execPromiseWithErrorToast';

const validationSchema = z.object({
  jobname: z.string().trim(),
  schedule: z.string().trim().min(1, 'A schedule is required.'),
  command: z
    .string()
    .refine((value) => Boolean(value.trim()), 'SQL is required.'),
  database: z.string().trim().min(1, 'A database is required.'),
  username: z.string().trim().min(1, 'A database role is required.'),
  active: z.boolean(),
});

interface SqlJobFormProps {
  job?: SqlJob;
  initialValues?: Partial<SqlJobValues>;
  database: string;
  timezone: string;
  onClose: () => void;
}

export default function SqlJobForm({
  job,
  initialValues,
  database,
  timezone,
  onClose,
}: SqlJobFormProps) {
  const { form, mutation, discardOpen, setDiscardOpen, close, submit } =
    useJobForm({ job, initialValues, database, onClose });
  return (
    <>
      <Dialog open onOpenChange={(open) => !open && close()}>
        <DialogContent
          disableOutsideClick
          className="flex h-[85vh] max-h-[56rem] max-w-3xl flex-col gap-6 overflow-hidden p-6 text-left text-foreground sm:p-12"
        >
          <Form {...form}>
            <form
              id="sql-job-form"
              onSubmit={form.handleSubmit(submit)}
              className="flex min-h-0 flex-1 flex-col"
            >
              <DialogHeader className="pb-6">
                <DialogTitle className="text-xl">
                  {job ? 'Edit SQL job' : 'Create SQL job'}
                </DialogTitle>
                <DialogDescription>
                  Runs a SQL command in your database on a schedule, with the
                  permissions of the database role.
                </DialogDescription>
              </DialogHeader>
              <div className="-mx-1 min-h-0 flex-1 overflow-y-auto px-1 py-1">
                <JobFields
                  form={form}
                  editing={Boolean(job)}
                  pending={mutation.isPending}
                  timezone={timezone}
                />
                {mutation.error && (
                  <Alert variant="destructive" className="mt-6">
                    <AlertDescription className="whitespace-pre-wrap">
                      {mutation.error.message}
                    </AlertDescription>
                  </Alert>
                )}
              </div>
              <DialogFooter className="mt-6 shrink-0 gap-2">
                <Button
                  type="button"
                  variant="outline"
                  onClick={close}
                  disabled={mutation.isPending}
                >
                  Cancel
                </Button>
                <ButtonWithLoading type="submit" loading={mutation.isPending}>
                  {job ? 'Save changes' : 'Create job'}
                </ButtonWithLoading>
              </DialogFooter>
            </form>
          </Form>
        </DialogContent>
      </Dialog>
      <DiscardChangesDialog
        open={discardOpen}
        onOpenChange={setDiscardOpen}
        onDiscardChanges={onClose}
      />
    </>
  );
}

function useJobForm({
  job,
  initialValues,
  database,
  onClose,
}: Omit<SqlJobFormProps, 'timezone'>) {
  const mutation = useSqlJobMutation();
  const [discardOpen, setDiscardOpen] = useState(false);
  const form = useForm<SqlJobValues>({
    resolver: zodResolver(validationSchema),
    defaultValues: job
      ? { ...job, jobname: job.jobname ?? '' }
      : {
          jobname: '',
          schedule: '0 * * * *',
          command: '',
          username: 'postgres',
          active: true,
          ...initialValues,
          database,
        },
  });

  return {
    form,
    mutation,
    discardOpen,
    setDiscardOpen,
    ...jobFormActions({
      form,
      mutation,
      setDiscardOpen,
      job,
      database,
      onClose,
    }),
  };
}
function jobFormActions({
  form,
  mutation,
  setDiscardOpen,
  job,
  database,
  onClose,
}: {
  form: ReturnType<typeof useForm<SqlJobValues>>;
  mutation: ReturnType<typeof useSqlJobMutation>;
  setDiscardOpen: (open: boolean) => void;
  job?: SqlJob;
  database: string;
  onClose: VoidFunction;
}) {
  function close() {
    if (mutation.isPending) {
      return;
    }
    if (form.formState.isDirty) {
      setDiscardOpen(true);
      return;
    }
    onClose();
  }

  async function submit(values: SqlJobValues) {
    if (!job && !values.jobname) {
      form.setError('jobname', { message: 'A job name is required.' });
      return;
    }
    await execPromiseWithErrorToast(
      async () => {
        await mutation.mutateAsync(
          job
            ? editSqlJobChange(
                job,
                { ...values, database: job.database },
                database,
              )
            : createSqlJobChange({ ...values, database }, database),
        );
        onClose();
      },
      {
        loadingMessage: 'Saving SQL job...',
        successMessage: 'SQL job saved.',
        errorMessage: 'Could not save the SQL job.',
      },
    );
  }

  return { close, submit };
}

function JobFields({
  form,
  editing,
  pending,
  timezone,
}: {
  form: ReturnType<typeof useForm<SqlJobValues>>;
  editing: boolean;
  pending: boolean;
  timezone: string;
}) {
  return (
    <fieldset disabled={pending} className="space-y-6">
      <div className="grid gap-6 sm:grid-cols-2">
        <FormInput
          control={form.control}
          name="jobname"
          label="Job name"
          placeholder="refresh-materialized-view"
          disabled={editing}
          helperText={editing ? 'A job cannot be renamed.' : undefined}
          autoFocus
        />
        <FormInput
          control={form.control}
          name="username"
          label="Database role"
        />
      </div>
      <FormField
        control={form.control}
        name="schedule"
        render={({ field }) => (
          <FormItem>
            <FormControl>
              <CronScheduleInput
                scheduler="pg_cron"
                {...field}
                timezone={timezone}
                disabled={pending}
              />
            </FormControl>
            <FormMessage />
          </FormItem>
        )}
      />
      <FormCodeEditor
        control={form.control}
        name="command"
        label="SQL command"
        aria-label="SQL command"
        extensions={SQL_EDITOR_EXTENSIONS}
        basicSetup={SQL_EDITOR_SETUP}
        indentWithTab={false}
        readOnly={pending}
        className="[&_.cm-content]:min-h-40 [&_.cm-scroller]:max-h-72"
      >
        <FormDescription>
          Saving schedules this SQL. It does not run it right away.
        </FormDescription>
      </FormCodeEditor>
      <FormField
        control={form.control}
        name="active"
        render={({ field }) => (
          <div className="flex items-start justify-between gap-4 rounded-lg border p-6">
            <div className="space-y-1">
              <p className="font-medium text-base">Enabled</p>
              <p className="text-muted-foreground text-sm">
                Paused jobs keep their settings but don&apos;t run on schedule.
              </p>
            </div>
            <Switch
              type="button"
              aria-label="Enabled"
              checked={field.value}
              onCheckedChange={field.onChange}
            />
          </div>
        )}
      />
    </fieldset>
  );
}

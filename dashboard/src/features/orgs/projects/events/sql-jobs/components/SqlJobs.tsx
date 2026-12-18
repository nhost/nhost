import { Alert, AlertDescription } from '@/components/ui/v3/alert';
import {
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/v3/alert-dialog';
import { ButtonWithLoading } from '@/components/ui/v3/button';

import { InstallExtensionDialog } from '@/features/orgs/projects/common/extensions/components/InstallExtensionDialog';
import { PreloadExtensionDialog } from '@/features/orgs/projects/common/extensions/components/PreloadExtensionDialog';

import { SQL_JOBS_DATA_SOURCE } from '@/features/orgs/projects/events/sql-jobs/api';

import SqlJobForm from './SqlJobForm';
import SqlJobsPane from './SqlJobsPane';
import SqlJobsSidebar from './SqlJobsSidebar';
import { useSqlJobsModel } from './useSqlJobsModel';
export default function SqlJobs() {
  const model = useSqlJobsModel();
  const {
    router,
    state,
    extension,
    extensionDialog,
    setExtensionDialog,
    paneScrolled,
    setPaneScrolled,
    form,
    setForm,
    timezone,
    catalog,
  } = model;
  return (
    <div className="relative flex h-full min-h-0">
      <SqlJobsSidebar {...model} />
      {/* `data-scrolled` lifts the job header (shadow and glowing edge)
          once the pane scrolls under it. */}
      <div
        className="group/pane min-w-0 flex-1 overflow-auto"
        key={router.asPath}
        data-scrolled={paneScrolled}
        onScroll={(event) => setPaneScrolled(event.currentTarget.scrollTop > 8)}
      >
        <SqlJobsPane {...model} />
      </div>
      {extensionDialog === 'install' && extension && (
        <InstallExtensionDialog
          extension={extension}
          catalog={catalog.data ?? []}
          dataSource={SQL_JOBS_DATA_SOURCE}
          open
          onOpenChange={(open) => !open && setExtensionDialog(null)}
        />
      )}
      {extensionDialog === 'preload' && extension && (
        <PreloadExtensionDialog
          extension={extension}
          dataSource={SQL_JOBS_DATA_SOURCE}
          open
          onOpenChange={(open) => !open && setExtensionDialog(null)}
        />
      )}
      {form && state.data && (
        <SqlJobForm
          job={form.job}
          initialValues={form.initialValues}
          database={state.data.database}
          timezone={timezone}
          onClose={() => setForm(null)}
        />
      )}
      <JobConfirmation {...model} />
    </div>
  );
}

function JobConfirmation({
  confirmation,
  mutation,
  setConfirmation,
  changeJob,
  basePath,
  router,
}: ReturnType<typeof useSqlJobsModel>) {
  if (!confirmation) {
    return null;
  }
  return (
    <AlertDialog
      open
      onOpenChange={(open) =>
        !open && !mutation.isPending && setConfirmation(null)
      }
    >
      <AlertDialogContent className="gap-6 p-12">
        <AlertDialogHeader>
          <AlertDialogTitle className="text-xl">
            {confirmation.title}
          </AlertDialogTitle>
          <AlertDialogDescription>
            {confirmation.description}
          </AlertDialogDescription>
        </AlertDialogHeader>
        {mutation.error && (
          <Alert variant="destructive">
            <AlertDescription>{mutation.error.message}</AlertDescription>
          </Alert>
        )}
        <AlertDialogFooter className="mt-6">
          <AlertDialogCancel disabled={mutation.isPending}>
            Cancel
          </AlertDialogCancel>
          <ButtonWithLoading
            variant="destructive"
            loading={mutation.isPending}
            onClick={() =>
              changeJob(confirmation.change, () => {
                setConfirmation(null);
                if (confirmation.returnToList) {
                  router.push(`${basePath}?tab=sql`);
                }
              })
            }
          >
            {confirmation.label}
          </ButtonWithLoading>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}

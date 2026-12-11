import { useApolloClient } from '@apollo/client';
import { formatDistanceToNow } from 'date-fns';
import { LogOut, Monitor, Trash2 } from 'lucide-react';
import { useState } from 'react';
import { Pagination } from '@/components/common/Pagination';
import {
  SettingsCardContent,
  SettingsCardHeader,
} from '@/components/layout/SettingsCard';
import {
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/v3/alert-dialog';
import { Badge } from '@/components/ui/v3/badge';
import { Button, ButtonWithLoading } from '@/components/ui/v3/button';
import { Spinner } from '@/components/ui/v3/spinner';
import { TableCell, TableRow } from '@/components/ui/v3/table';
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/v3/tooltip';
import { AccountSettingsCard } from '@/features/account/settings/components/AccountSettingsCard';
import { VariableGroup } from '@/features/orgs/projects/environmentVariables/settings/components/VariableGroup';
import { execPromiseWithErrorToast } from '@/features/orgs/utils/execPromiseWithErrorToast';
import {
  GetUserSessionsDocument,
  useDeleteOtherUserSessionsMutation,
  useDeleteUserSessionMutation,
  useGetUserSessionsQuery,
} from '@/generated/graphql';
import { useAuth } from '@/providers/Auth';

const SESSIONS_PER_PAGE = 20;

function formatDateTime(value: string) {
  return new Date(value).toLocaleString(undefined, {
    dateStyle: 'medium',
    timeStyle: 'short',
  });
}

interface RelativeTimeProps {
  label: string;
  value: string;
}

function RelativeTime({ label, value }: RelativeTimeProps) {
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <span>
          {label} {formatDistanceToNow(new Date(value), { addSuffix: true })}
        </span>
      </TooltipTrigger>
      <TooltipContent>{formatDateTime(value)}</TooltipContent>
    </Tooltip>
  );
}

export default function SessionsSettings() {
  const apolloClient = useApolloClient();
  const { session, signout } = useAuth();
  const [page, setPage] = useState(1);
  const [deletingId, setDeletingId] = useState<string | null>(null);
  const [confirmDeleteOthers, setConfirmDeleteOthers] = useState(false);
  const [isDeletingOthers, setIsDeletingOthers] = useState(false);
  const { data, loading, error } = useGetUserSessionsQuery({
    fetchPolicy: 'cache-and-network',
  });

  if (error) {
    throw error;
  }

  const [deleteSession] = useDeleteUserSessionMutation({
    refetchQueries: [GetUserSessionsDocument],
    awaitRefetchQueries: true,
  });
  const [deleteOtherSessions] = useDeleteOtherUserSessionsMutation({
    refetchQueries: [GetUserSessionsDocument],
    awaitRefetchQueries: true,
  });

  const currentSessionId = session?.refreshTokenId;
  const now = new Date();
  // This browser first, then the most recent sign in.
  const sessions = [...(data?.sessions ?? [])]
    .filter(({ expiresAt }) => new Date(expiresAt) > now)
    .sort((a, b) => {
      if (a.id === currentSessionId) {
        return -1;
      }
      if (b.id === currentSessionId) {
        return 1;
      }
      return 0;
    });

  const otherSessionCount = sessions.filter(
    ({ id }) => id !== currentSessionId,
  ).length;

  async function handleSignOut() {
    await apolloClient.clearStore();
    await signout();
  }

  async function handleDeleteSession(id: string) {
    setDeletingId(id);
    try {
      await execPromiseWithErrorToast(
        () => deleteSession({ variables: { id } }),
        {
          loadingMessage: 'Deleting session...',
          successMessage: 'Session deleted.',
          errorMessage: 'An error occurred while deleting the session.',
        },
      );
    } finally {
      setDeletingId(null);
    }
  }

  async function handleDeleteOtherSessions() {
    if (!currentSessionId) {
      return;
    }
    setIsDeletingOthers(true);
    try {
      const result = await execPromiseWithErrorToast(
        () => deleteOtherSessions({ variables: { currentSessionId } }),
        {
          loadingMessage: 'Deleting other sessions...',
          successMessage: 'Other sessions deleted.',
          errorMessage: 'An error occurred while deleting other sessions.',
        },
      );
      if (result) {
        setConfirmDeleteOthers(false);
      }
    } finally {
      setIsDeletingOthers(false);
    }
  }

  const totalPages = Math.max(
    1,
    Math.ceil(sessions.length / SESSIONS_PER_PAGE),
  );
  // A session that ends can empty the last page, so stay within range.
  const currentPage = Math.min(page, totalPages);
  const pageSessions = sessions.slice(
    (currentPage - 1) * SESSIONS_PER_PAGE,
    currentPage * SESSIONS_PER_PAGE,
  );

  return (
    <AccountSettingsCard>
      <SettingsCardHeader
        className="sm:items-start"
        title={null}
        description="Every browser or device where you are signed in to Nhost. A session ends when you sign out there or when it expires."
        control={
          otherSessionCount > 0 && (
            <Button
              type="button"
              variant="outline"
              onClick={() => setConfirmDeleteOthers(true)}
            >
              <Trash2 className="mr-2 h-4 w-4" />
              Delete other sessions
            </Button>
          )
        }
      />

      {!data && loading ? (
        <SettingsCardContent className="mt-2">
          <Spinner />
        </SettingsCardContent>
      ) : (
        sessions.length > 0 && (
          <SettingsCardContent className="mt-2">
            <VariableGroup>
              {pageSessions.map(({ id, createdAt, expiresAt }) => {
                const isCurrent = id === currentSessionId;

                return (
                  <TableRow key={id}>
                    <TableCell>
                      <span className="flex min-w-0 items-center gap-3">
                        <Monitor className="h-4 w-4 shrink-0 text-muted-foreground" />
                        <span className="truncate font-medium">
                          {isCurrent ? 'This browser' : 'Other session'}
                        </span>
                        {isCurrent && (
                          <Badge
                            variant="outline"
                            className="border-success/40 text-success"
                          >
                            Current
                          </Badge>
                        )}
                      </span>
                    </TableCell>
                    <TableCell className="truncate text-muted-foreground">
                      <RelativeTime label="Signed in" value={createdAt} />
                    </TableCell>
                    <TableCell className="hidden truncate text-muted-foreground sm:table-cell">
                      <RelativeTime label="Expires" value={expiresAt} />
                    </TableCell>
                    <TableCell className="w-16">
                      <div className="flex justify-end">
                        {isCurrent ? (
                          <Tooltip>
                            <TooltipTrigger asChild>
                              <Button
                                type="button"
                                variant="subtle"
                                aria-label="Sign out"
                                onClick={handleSignOut}
                                className="hover:text-destructive dark:hover:text-destructive"
                              >
                                <LogOut className="h-4 w-4" />
                              </Button>
                            </TooltipTrigger>
                            <TooltipContent>Sign out</TooltipContent>
                          </Tooltip>
                        ) : (
                          <Tooltip>
                            <TooltipTrigger asChild>
                              <ButtonWithLoading
                                type="button"
                                variant="subtle"
                                aria-label="Delete session"
                                loading={deletingId === id}
                                disabled={deletingId !== null}
                                onClick={() => handleDeleteSession(id)}
                                loaderClassName="mr-0 h-4 w-4"
                                className="hover:text-destructive dark:hover:text-destructive"
                              >
                                {deletingId !== id && (
                                  <Trash2 className="h-4 w-4" />
                                )}
                              </ButtonWithLoading>
                            </TooltipTrigger>
                            <TooltipContent>Delete</TooltipContent>
                          </Tooltip>
                        )}
                      </div>
                    </TableCell>
                  </TableRow>
                );
              })}
            </VariableGroup>

            {totalPages > 1 && (
              <Pagination
                className="mt-4"
                totalNrOfPages={totalPages}
                currentPageNumber={currentPage}
                elementsPerPage={SESSIONS_PER_PAGE}
                totalNrOfElements={sessions.length}
                itemsLabel="sessions"
                onPrevPageClick={() => setPage(currentPage - 1)}
                onNextPageClick={() => setPage(currentPage + 1)}
                onPageChange={setPage}
              />
            )}
          </SettingsCardContent>
        )
      )}

      <AlertDialog
        open={confirmDeleteOthers}
        onOpenChange={(open) => {
          if (!isDeletingOthers) {
            setConfirmDeleteOthers(open);
          }
        }}
      >
        <AlertDialogContent className="p-12">
          <AlertDialogHeader>
            <AlertDialogTitle className="text-xl">
              Delete other sessions
            </AlertDialogTitle>
            <AlertDialogDescription>
              {otherSessionCount === 1
                ? 'The session of the other browser or device where you are signed in will be deleted.'
                : `The sessions of the ${otherSessionCount} other browsers and devices where you are signed in will be deleted.`}{' '}
              You stay signed in here.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter className="mt-6">
            <AlertDialogCancel disabled={isDeletingOthers}>
              Cancel
            </AlertDialogCancel>
            <ButtonWithLoading
              type="button"
              variant="destructive"
              loading={isDeletingOthers}
              onClick={handleDeleteOtherSessions}
            >
              Delete
            </ButtonWithLoading>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </AccountSettingsCard>
  );
}

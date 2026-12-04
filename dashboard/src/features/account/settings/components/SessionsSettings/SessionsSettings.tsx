import { formatDistanceToNow } from 'date-fns';
import { LogOut, Monitor } from 'lucide-react';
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

// "Signed in 13 hours ago", with the exact date and time on hover.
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

/**
 * Every place the user is signed in. Each sign in creates a session (a
 * regular refresh token, the same table as personal access tokens), so the
 * list shows when each one started and when it ends. The session of this
 * browser is matched by its refresh token id and tagged. Any other session
 * can be signed out on its own, or all of them at once; this browser's never,
 * so nobody signs themselves out from here.
 */
export default function SessionsSettings() {
  const { session } = useAuth();
  const [page, setPage] = useState(1);
  const [signingOutId, setSigningOutId] = useState<string | null>(null);
  const [confirmSignOutAll, setConfirmSignOutAll] = useState(false);
  const [isSigningOutAll, setIsSigningOutAll] = useState(false);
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

  async function handleSignOut(id: string) {
    setSigningOutId(id);
    try {
      await execPromiseWithErrorToast(
        () => deleteSession({ variables: { id } }),
        {
          loadingMessage: 'Signing out session...',
          successMessage: 'Session signed out.',
          errorMessage: 'An error occurred while signing out the session.',
        },
      );
    } finally {
      setSigningOutId(null);
    }
  }

  async function handleSignOutAll() {
    if (!currentSessionId) {
      return;
    }
    setIsSigningOutAll(true);
    try {
      const result = await execPromiseWithErrorToast(
        () => deleteOtherSessions({ variables: { currentSessionId } }),
        {
          loadingMessage: 'Signing out other sessions...',
          successMessage: 'Other sessions signed out.',
          errorMessage: 'An error occurred while signing out other sessions.',
        },
      );
      if (result) {
        setConfirmSignOutAll(false);
      }
    } finally {
      setIsSigningOutAll(false);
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
              onClick={() => setConfirmSignOutAll(true)}
            >
              <LogOut className="mr-2 h-4 w-4" />
              Sign out other sessions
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
          // Same box as the environment variables and secrets lists.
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
                    {/* On phones only the sign in date fits next to the
                        name. */}
                    <TableCell className="hidden truncate text-muted-foreground sm:table-cell">
                      <RelativeTime label="Expires" value={expiresAt} />
                    </TableCell>
                    <TableCell className="w-16">
                      {!isCurrent && (
                        <div className="flex justify-end">
                          <Tooltip>
                            <TooltipTrigger asChild>
                              <ButtonWithLoading
                                type="button"
                                variant="subtle"
                                aria-label="Sign out this session"
                                loading={signingOutId === id}
                                disabled={signingOutId !== null}
                                onClick={() => handleSignOut(id)}
                                loaderClassName="mr-0 h-4 w-4"
                                className="hover:text-destructive dark:hover:text-destructive"
                              >
                                {signingOutId !== id && (
                                  <LogOut className="h-4 w-4" />
                                )}
                              </ButtonWithLoading>
                            </TooltipTrigger>
                            <TooltipContent>Sign out</TooltipContent>
                          </Tooltip>
                        </div>
                      )}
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
        open={confirmSignOutAll}
        onOpenChange={(open) => {
          if (!isSigningOutAll) {
            setConfirmSignOutAll(open);
          }
        }}
      >
        <AlertDialogContent className="p-12">
          <AlertDialogHeader>
            <AlertDialogTitle className="text-xl">
              Sign out other sessions
            </AlertDialogTitle>
            <AlertDialogDescription>
              {otherSessionCount === 1
                ? 'The other browser or device where you are signed in will be signed out.'
                : `The ${otherSessionCount} other browsers and devices where you are signed in will be signed out.`}{' '}
              You stay signed in here.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter className="mt-6">
            <AlertDialogCancel disabled={isSigningOutAll}>
              Cancel
            </AlertDialogCancel>
            <ButtonWithLoading
              type="button"
              variant="destructive"
              loading={isSigningOutAll}
              onClick={handleSignOutAll}
            >
              Sign out
            </ButtonWithLoading>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </AccountSettingsCard>
  );
}

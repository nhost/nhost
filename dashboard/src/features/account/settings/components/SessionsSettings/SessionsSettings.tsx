import { useApolloClient } from '@apollo/client';
import { Trash2 } from 'lucide-react';
import { useState } from 'react';
import { Pagination } from '@/components/common/Pagination';
import { VariableGroup } from '@/components/common/VariableGroup';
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
import { Button, ButtonWithLoading } from '@/components/ui/v3/button';
import { Spinner } from '@/components/ui/v3/spinner';
import { AccountSettingsCard } from '@/features/account/settings/components/AccountSettingsCard';
import { execPromiseWithErrorToast } from '@/features/orgs/utils/execPromiseWithErrorToast';
import {
  GetUserSessionsDocument,
  type GetUserSessionsQuery,
  useDeleteOtherUserSessionsMutation,
  useDeleteUserSessionMutation,
  useGetUserSessionsQuery,
} from '@/generated/graphql';
import { useAuth } from '@/providers/Auth';
import SessionRow from './SessionRow';

const SESSIONS_PER_PAGE = 20;

function useSessionActions() {
  const apolloClient = useApolloClient();
  const { session, signout } = useAuth();

  const [deletingId, setDeletingId] = useState<string | null>(null);
  const [confirmDeleteOthers, setConfirmDeleteOthers] = useState(false);
  const [isDeletingOthers, setIsDeletingOthers] = useState(false);

  const [deleteSession] = useDeleteUserSessionMutation({
    refetchQueries: [GetUserSessionsDocument],
    awaitRefetchQueries: true,
  });
  const [deleteOtherSessions] = useDeleteOtherUserSessionsMutation({
    refetchQueries: [GetUserSessionsDocument],
    awaitRefetchQueries: true,
  });

  const currentSessionId = session?.refreshTokenId;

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

  return {
    currentSessionId,
    handleSignOut,
    handleDeleteSession,
    deletingId,
    handleDeleteOtherSessions,
    confirmDeleteOthers,
    setConfirmDeleteOthers,
    isDeletingOthers,
  };
}

interface SessionsTableProps {
  sessions: GetUserSessionsQuery['sessions'];
  actions: ReturnType<typeof useSessionActions>;
}

function SessionsTable({ sessions, actions }: SessionsTableProps) {
  const [page, setPage] = useState(1);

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
    <SettingsCardContent className="mt-2">
      <VariableGroup>
        {pageSessions.map(({ id, createdAt, expiresAt }) => {
          const isCurrent = id === actions.currentSessionId;
          return (
            <SessionRow
              key={id}
              createdAt={createdAt}
              expiresAt={expiresAt}
              isCurrent={isCurrent}
              loading={actions.deletingId === id}
              disabled={actions.deletingId !== null}
              onAction={
                isCurrent
                  ? actions.handleSignOut
                  : () => actions.handleDeleteSession(id)
              }
            />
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
  );
}

interface DeleteOtherSessionsProps {
  otherSessionCount: number;
  actions: ReturnType<typeof useSessionActions>;
}

function DeleteOtherSessionsDialog({
  otherSessionCount,
  actions,
}: DeleteOtherSessionsProps) {
  const {
    confirmDeleteOthers,
    setConfirmDeleteOthers,
    isDeletingOthers,
    handleDeleteOtherSessions,
  } = actions;
  return (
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
  );
}

function useActiveSessions(currentSessionId?: string | null) {
  const { data, loading, error } = useGetUserSessionsQuery({
    fetchPolicy: 'cache-and-network',
  });

  if (error) {
    throw error;
  }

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

  return { sessions, otherSessionCount, loading: !data && loading };
}

export default function SessionsSettings() {
  const actions = useSessionActions();
  const { sessions, otherSessionCount, loading } = useActiveSessions(
    actions.currentSessionId,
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
              onClick={() => actions.setConfirmDeleteOthers(true)}
            >
              <Trash2 className="mr-2 h-4 w-4" />
              Delete other sessions
            </Button>
          )
        }
      />

      {loading ? (
        <SettingsCardContent className="mt-2">
          <Spinner />
        </SettingsCardContent>
      ) : (
        sessions.length > 0 && (
          <SessionsTable sessions={sessions} actions={actions} />
        )
      )}

      <DeleteOtherSessionsDialog
        otherSessionCount={otherSessionCount}
        actions={actions}
      />
    </AccountSettingsCard>
  );
}

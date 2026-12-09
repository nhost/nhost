import { PlusIcon, Trash2, TriangleAlert as WarningIcon } from 'lucide-react';
import { useState } from 'react';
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
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/v3/dialog';
import { TableCell, TableRow } from '@/components/ui/v3/table';
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/v3/tooltip';
import { AccountSettingsCard } from '@/features/account/settings/components/AccountSettingsCard';
import { CreatePATForm } from '@/features/account/settings/components/CreatePATForm';
import { execPromiseWithErrorToast } from '@/features/orgs/utils/execPromiseWithErrorToast';
import {
  GetPersonalAccessTokensDocument,
  useDeletePersonalAccessTokenMutation,
  useGetPersonalAccessTokensQuery,
} from '@/generated/graphql';
import { cn } from '@/lib/utils';

interface PersonalAccessToken {
  id: string;
  name: string;
  expiresAt: string;
  createdAt: string;
}

// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
export default function PATSettings() {
  const [createDialogOpen, setCreateDialogOpen] = useState(false);
  const [tokenCreated, setTokenCreated] = useState(false);
  const [tokenPendingDeletion, setTokenPendingDeletion] =
    useState<PersonalAccessToken | null>(null);
  const [isDeletingToken, setIsDeletingToken] = useState(false);

  const { data, error } = useGetPersonalAccessTokensQuery();

  const [deletePAT] = useDeletePersonalAccessTokenMutation({
    refetchQueries: [GetPersonalAccessTokensDocument],
  });

  const availablePersonalAccessTokens =
    data?.personalAccessTokens.map((pat) => ({
      id: pat.id,
      name: pat.metadata?.name || 'n/a',
      expiresAt: pat.expiresAt,
      createdAt: pat.createdAt,
    })) || [];

  async function handleDeletePAT({ id }: PersonalAccessToken) {
    setIsDeletingToken(true);

    try {
      const result = await execPromiseWithErrorToast(
        () => deletePAT({ variables: { patId: id } }),
        {
          loadingMessage: 'Deleting personal access token...',
          successMessage:
            'Personal access token has been deleted successfully.',
          errorMessage:
            'An error occurred while deleting the personal access token.',
        },
      );

      if (result) {
        setTokenPendingDeletion(null);
      }
    } finally {
      setIsDeletingToken(false);
    }
  }

  if (error) {
    throw error;
  }

  return (
    <AccountSettingsCard>
      <SettingsCardHeader
        className="sm:items-start"
        title={null}
        description="Personal access tokens are unique authorization keys that grant individuals access to specific resources and services within a system or platform."
        control={
          <Dialog open={createDialogOpen} onOpenChange={setCreateDialogOpen}>
            <DialogTrigger asChild>
              <Button
                type="button"
                variant="outline"
                // Reset on open, not on close, so the title doesn't flip
                // while the dialog fades out.
                onClick={() => setTokenCreated(false)}
              >
                <PlusIcon className="mr-2 h-4 w-4" />
                Create personal access token
              </Button>
            </DialogTrigger>
            <DialogContent className="z-[9999] p-12 text-foreground sm:max-w-xl">
              <DialogHeader>
                <DialogTitle className="text-xl leading-7 tracking-normal">
                  {tokenCreated
                    ? 'Token created'
                    : 'Create personal access token'}
                </DialogTitle>
                <DialogDescription>
                  {tokenCreated
                    ? 'Use it to sign in to the Nhost CLI or from your CI.'
                    : 'Create a token to authenticate with Nhost services.'}
                </DialogDescription>
              </DialogHeader>
              <CreatePATForm
                onCancel={() => setCreateDialogOpen(false)}
                onCreated={() => setTokenCreated(true)}
              />
            </DialogContent>
          </Dialog>
        }
      />

      {availablePersonalAccessTokens.length > 0 && (
        <SettingsCardContent className="mt-2">
          <VariableGroup>
            {availablePersonalAccessTokens.map((pat) => {
              const tokenHasExpired = new Date(pat.expiresAt) < new Date();

              return (
                <TableRow key={pat.id} className="group">
                  <TableCell
                    className={cn(
                      'truncate font-medium',
                      tokenHasExpired && 'text-warning',
                    )}
                  >
                    <span className="mr-2">{pat.name}</span>
                    {tokenHasExpired && (
                      <Tooltip>
                        <TooltipTrigger asChild>
                          <WarningIcon className="inline h-4 w-4" />
                        </TooltipTrigger>
                        <TooltipContent>
                          This personal access token is expired.
                        </TooltipContent>
                      </Tooltip>
                    )}
                  </TableCell>
                  <TableCell className="hidden truncate text-muted-foreground sm:table-cell">
                    Created {new Date(pat.createdAt).toLocaleDateString()}
                  </TableCell>
                  <TableCell
                    className={cn(
                      'truncate text-muted-foreground',
                      tokenHasExpired && 'text-warning',
                    )}
                  >
                    {tokenHasExpired ? 'Expired' : 'Expires'}{' '}
                    {new Date(pat.expiresAt).toLocaleDateString()}
                  </TableCell>
                  <TableCell className="w-24">
                    <div className="flex justify-end">
                      <Tooltip>
                        <TooltipTrigger asChild>
                          <Button
                            type="button"
                            variant="subtle"
                            aria-label={`Delete ${pat.name}`}
                            onClick={() => setTokenPendingDeletion(pat)}
                            className="hover:text-destructive dark:hover:text-destructive"
                          >
                            <Trash2 className="h-4 w-4" />
                          </Button>
                        </TooltipTrigger>
                        <TooltipContent>Delete</TooltipContent>
                      </Tooltip>
                    </div>
                  </TableCell>
                </TableRow>
              );
            })}
          </VariableGroup>
        </SettingsCardContent>
      )}

      <AlertDialog
        open={!!tokenPendingDeletion}
        onOpenChange={(open) => {
          if (!open) {
            setTokenPendingDeletion(null);
          }
        }}
      >
        <AlertDialogContent className="p-12">
          <AlertDialogHeader>
            <AlertDialogTitle className="text-xl">
              Delete personal access token
            </AlertDialogTitle>
            <AlertDialogDescription>
              Are you sure you want to delete this personal access token? Any
              applications or scripts using this token will no longer be able to
              access the API. You cannot undo this action.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter className="mt-8">
            <AlertDialogCancel disabled={isDeletingToken}>
              Cancel
            </AlertDialogCancel>
            <ButtonWithLoading
              type="button"
              variant="destructive"
              loading={isDeletingToken}
              onClick={() => {
                if (tokenPendingDeletion) {
                  handleDeletePAT(tokenPendingDeletion);
                }
              }}
            >
              Delete
            </ButtonWithLoading>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </AccountSettingsCard>
  );
}

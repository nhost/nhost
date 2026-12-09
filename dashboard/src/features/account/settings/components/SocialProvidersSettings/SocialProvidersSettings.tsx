import { SiGithub as GitHubIcon } from '@icons-pack/react-simple-icons';
import { Unlink } from 'lucide-react';
import { useState } from 'react';
import { Button, ButtonWithLoading } from '@/components/ui/v3/button';
import { Checkbox } from '@/components/ui/v3/checkbox';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/v3/dialog';
import { Label } from '@/components/ui/v3/label';
import { AccountSettingsTile } from '@/features/account/settings/components/AccountSettingsTile';
import { execPromiseWithErrorToast } from '@/features/orgs/utils/execPromiseWithErrorToast';
import {
  useDeleteAuthUserProviderMutation,
  useGetAuthUserProvidersQuery,
} from '@/generated/graphql';
import { useAccessToken } from '@/hooks/useAccessToken';
import { appendPkceId, generateAndStorePKCE } from '@/lib/pkce';
import { isEmptyValue, isNotEmptyValue } from '@/lib/utils';
import { useNhostClient } from '@/providers/nhost';

function ConfirmUnlinkGithubModal({
  close,
  onUnlink,
}: {
  close: () => void;
  onUnlink: () => Promise<unknown>;
}) {
  const [confirm, setConfirm] = useState(false);
  const [loading, setLoading] = useState(false);

  async function onClickConfirm() {
    setLoading(true);

    await execPromiseWithErrorToast(
      async () => {
        await onUnlink();
        close();
      },
      {
        loadingMessage: 'Unlinking GitHub account...',
        successMessage: 'GitHub account unlinked.',
        errorMessage:
          'An error occurred while unlinking your GitHub account. Please try again.',
      },
    );

    setLoading(false);
  }

  return (
    <div className="text-foreground">
      <DialogHeader>
        <DialogTitle className="text-xl leading-7 tracking-normal">
          Unlink GitHub
        </DialogTitle>
      </DialogHeader>
      <DialogDescription className="mt-2 text-muted-foreground text-sm">
        You can link a different GitHub account afterwards. If you use GitHub to
        sign in, make sure you still have another way to access your account.
      </DialogDescription>

      <div className="mt-4 flex items-center gap-2">
        <Checkbox
          id="confirm-unlink-github"
          checked={confirm}
          onCheckedChange={(checked) => setConfirm(checked === true)}
          aria-label="Confirm unlink GitHub"
        />
        <Label htmlFor="confirm-unlink-github">
          I&apos;m sure I want to unlink GitHub from my account
        </Label>
      </div>

      <div className="mt-12 flex items-center justify-end gap-2">
        <Button variant="outline" onClick={close}>
          Cancel
        </Button>
        <ButtonWithLoading
          variant="destructive"
          onClick={onClickConfirm}
          loading={loading}
          disabled={!confirm}
        >
          Unlink
        </ButtonWithLoading>
      </div>
    </div>
  );
}

// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
export default function SocialProvidersSettings() {
  const nhost = useNhostClient();
  const token = useAccessToken();
  const {
    data,
    error,
    refetch: refetchAuthUserProviders,
  } = useGetAuthUserProvidersQuery();
  const githubUserProvider = data?.authUserProviders?.find(
    (item) => item.providerId === 'github',
  );
  const isGithubConnected = isNotEmptyValue(githubUserProvider);
  const [unlinkDialogOpen, setUnlinkDialogOpen] = useState(false);

  const [deleteGitHubUserProvider, { loading: deletingGitHubUserProvider }] =
    useDeleteAuthUserProviderMutation();

  async function handleUnlinkGithub() {
    const githubUserProviderId = githubUserProvider?.id;

    if (isEmptyValue(githubUserProviderId)) {
      throw new Error('GitHub provider id not found');
    }

    await deleteGitHubUserProvider({
      variables: { id: githubUserProviderId },
    });
    await refetchAuthUserProviders();
  }

  async function handleConnectGithub() {
    const { challenge, id } = await generateAndStorePKCE();
    const url = nhost.auth.signInProviderURL('github', {
      connect: token,
      redirectTo: appendPkceId(
        `${window.location.origin}/account?tab=authentication&signinProvider=github`,
        id,
      ),
      codeChallenge: challenge,
    });
    window.location.href = url;
  }

  if (error) {
    throw error;
  }

  return (
    <AccountSettingsTile
      icon={<GitHubIcon className="h-5 w-5" aria-hidden="true" />}
      title="GitHub"
      active={isGithubConnected}
      status={isGithubConnected ? 'Linked' : 'Not linked'}
      description="Sign in with GitHub and connect repositories to your projects."
      action={
        isGithubConnected ? (
          <Dialog open={unlinkDialogOpen} onOpenChange={setUnlinkDialogOpen}>
            <DialogTrigger asChild>
              <Button variant="outline" disabled={deletingGitHubUserProvider}>
                <Unlink className="mr-2 h-4 w-4" />
                Unlink
              </Button>
            </DialogTrigger>
            <DialogContent className="z-[9999] p-12 text-foreground">
              <ConfirmUnlinkGithubModal
                close={() => setUnlinkDialogOpen(false)}
                onUnlink={handleUnlinkGithub}
              />
            </DialogContent>
          </Dialog>
        ) : (
          <Button variant="outline" onClick={handleConnectGithub}>
            <GitHubIcon className="mr-2 h-4 w-4" aria-hidden="true" />
            Link GitHub
          </Button>
        )
      }
    />
  );
}

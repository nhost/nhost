import { useState } from 'react';
import { ApplyLocalSettingsDialog } from '@/components/common/ApplyLocalSettingsDialog';
import { useDialog } from '@/components/common/DialogProvider';
import { Button, ButtonWithLoading } from '@/components/ui/v3/button';
import { useIsPlatform } from '@/features/orgs/projects/common/hooks/useIsPlatform';
import { executeWithProjectToast } from '@/features/orgs/projects/common/utils/executeWithProjectToast';
import { useLocalMimirClient } from '@/features/orgs/projects/hooks/useLocalMimirClient';
import { useProject } from '@/features/orgs/projects/hooks/useProject';
import { useUpdateConfigMutation } from '@/generated/graphql';
import { cn } from '@/lib/utils';

export interface DisableAIServiceConfirmationDialogProps {
  /**
   * Function to be called when the user clicks the cancel button.
   */
  onCancel: () => void;
  /**
   * Function to be called when the user clicks the confirm button.
   */
  onServiceDisabled: () => void;
}

export default function DisableAIServiceConfirmationDialog({
  onCancel,
  onServiceDisabled,
}: DisableAIServiceConfirmationDialogProps) {
  const { project } = useProject();
  const isPlatform = useIsPlatform();
  const { openDialog, closeDialog } = useDialog();
  const localMimirClient = useLocalMimirClient();
  const [loading, setLoading] = useState(false);

  const [updateConfig] = useUpdateConfigMutation({
    ...(!isPlatform ? { client: localMimirClient } : {}),
  });

  async function handleClick() {
    setLoading(true);

    await executeWithProjectToast(
      async () => {
        await updateConfig({
          variables: {
            appId: project?.id,
            config: {
              ai: null,
            },
          },
        });

        onServiceDisabled();
        closeDialog();

        if (!isPlatform) {
          openDialog({
            title: 'Apply your changes',
            component: <ApplyLocalSettingsDialog />,
            props: {
              PaperProps: {
                className: 'max-w-2xl',
              },
            },
          });
        }
      },
      {
        loadingMessage: 'Disabling the AI service...',
        successMessage: 'The service has been disabled.',
        errorMessage:
          'An error occurred while disabling the AI service. Please try again later.',
      },
    );
  }

  return (
    <div className={cn('w-full rounded-lg px-12 pb-12 text-left')}>
      <div className="grid grid-flow-row gap-1">
        <p className="text-muted-foreground text-sm">
          Are you sure you want to disable this service?
        </p>

        <p className="font-bold text-destructive text-sm">
          This cannot be undone.
        </p>

        <div className="mt-11 flex flex-col-reverse gap-2 sm:flex-row sm:justify-end">
          <Button
            variant="outline"
            onClick={() => {
              onCancel();
              closeDialog();
            }}
          >
            Cancel
          </Button>

          <ButtonWithLoading
            variant="destructive"
            onClick={handleClick}
            loading={loading}
          >
            Disable
          </ButtonWithLoading>
        </div>
      </div>
    </div>
  );
}

import { useDialog } from '@/components/common/DialogProvider';
import { Button, type ButtonProps } from '@/components/ui/v3/button';
import { useIsCurrentUserOwner } from '@/features/orgs/projects/common/hooks/useIsCurrentUserOwner';

interface Props {
  variant?: ButtonProps['variant'];
  buttonText?: string;
  onClick: () => void;
  // Fires on every click regardless of ownership; onClick only fires for owners.
  onInteract?: (meta: { isOwner: boolean }) => void;
}

function OpenTransferDialogButton({
  buttonText,
  variant,
  onClick,
  onInteract,
}: Props) {
  const text = buttonText ?? 'Transfer Project';
  const isOwner = useIsCurrentUserOwner();
  const { openAlertDialog } = useDialog();
  const handleClick = () => {
    onInteract?.({ isOwner });
    if (isOwner) {
      onClick();
    } else {
      openAlertDialog({
        title: "You can't migrate this project",
        payload: (
          <span>Ask an owner of this organization to migrate the project.</span>
        ),
        props: {
          secondaryButtonText: 'I understand',
          hidePrimaryAction: true,
        },
      });
    }
  };
  return (
    <Button
      variant={variant}
      className="max-w-xs lg:w-auto"
      onClick={handleClick}
    >
      {text}
    </Button>
  );
}

export default OpenTransferDialogButton;

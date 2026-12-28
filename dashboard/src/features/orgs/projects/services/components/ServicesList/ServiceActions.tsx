import { Copy, Ellipsis, Pencil, Trash2 } from 'lucide-react';
import { useDialog } from '@/components/common/DialogProvider';
import { Button } from '@/components/ui/v3/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/v3/dropdown-menu';
import { DeleteServiceModal } from '@/features/orgs/projects/common/components/DeleteServiceModal';
import type { RunService } from '@/features/orgs/projects/common/hooks/useRunServices';
import { copy } from '@/utils/copy';

interface ServiceActionsProps {
  service: RunService;
  onEdit: () => void;
  onDelete?: () => Promise<unknown>;
}

export default function ServiceActions({
  service,
  onEdit,
  onDelete,
}: ServiceActionsProps) {
  const { openDialog, closeDialog } = useDialog();
  const id = service.id ?? service.serviceID;
  const name = service.config?.name ?? 'Unknown service';

  function confirmDelete() {
    openDialog({
      component: (
        <DeleteServiceModal
          service={service}
          close={closeDialog}
          onDelete={onDelete}
        />
      ),
    });
  }

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          variant="subtle"
          size="icon-sm"
          aria-label={`More options for ${name}`}
        >
          <Ellipsis />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-48">
        <DropdownMenuItem
          onSelect={onEdit}
          disabled={!service.config}
          className="gap-2"
        >
          <Pencil className="size-4" />
          Edit service
        </DropdownMenuItem>
        {id && (
          <DropdownMenuItem
            onSelect={() => copy(id, 'Service ID')}
            className="gap-2"
          >
            <Copy className="size-4" />
            Copy service ID
          </DropdownMenuItem>
        )}
        <DropdownMenuSeparator />
        <DropdownMenuItem
          className="gap-2 text-destructive focus:bg-destructive-hover focus:text-destructive"
          onSelect={confirmDelete}
          disabled={!onDelete}
        >
          <Trash2 className="size-4" />
          Delete service
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

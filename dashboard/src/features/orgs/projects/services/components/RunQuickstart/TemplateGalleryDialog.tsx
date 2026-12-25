import { LayoutGrid } from 'lucide-react';
import { Button } from '@/components/ui/v3/button';
import {
  Dialog,
  DialogContent,
  DialogTrigger,
} from '@/components/ui/v3/dialog';
import type { ServiceFormInitialData } from '@/features/orgs/projects/services/components/ServiceForm/ServiceFormTypes';
import { useTemplateDialog } from '@/features/orgs/projects/services/hooks/useTemplateDialog';
import TemplateGallery from './TemplateGallery';
import { ServiceTemplates } from './templates';

interface TemplateGalleryDialogProps {
  onCreate?: (initialData: ServiceFormInitialData) => void;
}

export default function TemplateGalleryDialog({
  onCreate,
}: TemplateGalleryDialogProps) {
  const { open, setOpen, handleCloseAutoFocus, selectTemplate } =
    useTemplateDialog(onCreate);

  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>
        <Button variant="outline">
          <LayoutGrid aria-hidden className="mr-2 size-4" />
          Templates
        </Button>
      </DialogTrigger>
      <DialogContent
        className="max-w-[1000px] p-4 sm:p-6"
        closeButtonClassName="sm:top-8 sm:right-6"
        aria-describedby={undefined}
        onCloseAutoFocus={handleCloseAutoFocus}
      >
        <TemplateGallery
          inDialog
          templates={ServiceTemplates}
          onCreate={selectTemplate}
        />
      </DialogContent>
    </Dialog>
  );
}

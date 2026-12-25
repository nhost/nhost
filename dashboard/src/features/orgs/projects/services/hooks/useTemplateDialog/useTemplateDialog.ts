import { useRef, useState } from 'react';
import type { ServiceFormInitialData } from '@/features/orgs/projects/services/components/ServiceForm/ServiceFormTypes';

export default function useTemplateDialog(
  onCreate?: (initialData: ServiceFormInitialData) => void,
) {
  const [open, setOpen] = useState(false);
  const pendingCreation = useRef<ServiceFormInitialData | undefined>(undefined);

  function handleCloseAutoFocus() {
    const values = pendingCreation.current;
    pendingCreation.current = undefined;
    if (values && onCreate) {
      // Restore focus to each dialog's trigger before opening the service drawer.
      queueMicrotask(() => onCreate(values));
    }
  }

  function selectTemplate(values: ServiceFormInitialData) {
    pendingCreation.current = values;
    setOpen(false);
  }

  return {
    open,
    setOpen,
    handleCloseAutoFocus,
    selectTemplate: onCreate && selectTemplate,
  };
}

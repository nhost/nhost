import { ChevronsUpDown, Table2 } from 'lucide-react';
import { useRouter } from 'next/router';
import { type ReactNode, useId, useState } from 'react';
import { RetryableErrorBoundary } from '@/components/presentational/RetryableErrorBoundary';
import { Button } from '@/components/ui/v3/button';
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/v3/popover';

interface PickerProps {
  children: (close: VoidFunction) => ReactNode;
}

export default function DataBrowserPicker({ children }: PickerProps) {
  const [open, setOpen] = useState(false);
  const triggerId = useId();
  const {
    query: { schemaSlug, tableSlug },
  } = useRouter();
  const label =
    schemaSlug && tableSlug ? `${schemaSlug}.${tableSlug}` : 'Browse objects';
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button
          id={triggerId}
          data-object-picker=""
          variant="outline"
          title={label}
          className="mx-2 my-2.5 w-44 shrink-0 justify-between gap-2 group-has-[[data-browser-controls]]/browser:absolute group-has-[[data-browser-controls]]/browser:z-[41]"
        >
          <Table2 className="text-primary" />
          <span className="flex-1 truncate text-left">{label}</span>
          <ChevronsUpDown className="text-muted-foreground" />
        </Button>
      </PopoverTrigger>
      <PopoverContent
        align="start"
        aria-label="Database objects"
        data-focus-fallback={triggerId}
        className="h-[min(32rem,var(--radix-popover-content-available-height))] w-72 overflow-hidden px-0 py-2"
        onOpenAutoFocus={(event) => {
          const input = (event.currentTarget as HTMLElement).querySelector(
            'input',
          );
          if (input) {
            event.preventDefault();
            input.focus();
          }
        }}
      >
        <RetryableErrorBoundary>
          {children(() => setOpen(false))}
        </RetryableErrorBoundary>
      </PopoverContent>
    </Popover>
  );
}

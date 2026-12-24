import { ChevronLeft, ChevronRight } from 'lucide-react';
import { Button } from '@/components/ui/v3/button';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/v3/select';
import { cn } from '@/lib/utils';

export interface PaginationControlsProps {
  offset: number;
  limit: number;
  hasNoPreviousPage: boolean;
  hasNoNextPage: boolean;
  onPrev: () => void;
  onNext: () => void;
  onChangeLimit: (value: number) => void;
  className?: string;
}

export default function PaginationControls({
  offset,
  limit,
  hasNoPreviousPage,
  hasNoNextPage,
  onPrev,
  onNext,
  onChangeLimit,
  className,
}: PaginationControlsProps) {
  return (
    <div
      className={cn(
        'flex w-full flex-wrap items-center justify-end gap-2 whitespace-nowrap px-6 py-4',
        className,
      )}
    >
      <div className="flex shrink-0 items-center gap-2">
        <span className="text-muted-foreground text-sm">Rows per page:</span>
        <Select
          defaultValue={String(limit)}
          onValueChange={(value) => onChangeLimit(parseInt(value, 10))}
        >
          <SelectTrigger aria-label="Rows per page" className="w-20">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="5">5</SelectItem>
            <SelectItem value="10">10</SelectItem>
            <SelectItem value="25">25</SelectItem>
            <SelectItem value="50">50</SelectItem>
            <SelectItem value="75">75</SelectItem>
            <SelectItem value="100">100</SelectItem>
          </SelectContent>
        </Select>
      </div>
      <div className="flex h-11 shrink-0 items-center rounded-md border-1 px-0.5 md:h-9">
        <Button
          variant="outline"
          size="icon-sm"
          disabled={hasNoPreviousPage}
          onClick={onPrev}
          aria-label="Previous page"
          className="h-full border-none bg-transparent shadow-none dark:hover:bg-accent"
        >
          <ChevronLeft className="h-4 w-4" />
        </Button>
        <span className="px-0.5 text-center font-display font-medium text-muted-foreground text-sm tabular-nums md:min-w-20">
          {offset} - {offset + limit}
        </span>
        <Button
          variant="outline"
          size="icon-sm"
          disabled={hasNoNextPage}
          onClick={onNext}
          aria-label="Next page"
          className="h-full border-none bg-transparent shadow-none dark:hover:bg-accent"
        >
          <ChevronRight className="h-4 w-4" />
        </Button>
      </div>
    </div>
  );
}

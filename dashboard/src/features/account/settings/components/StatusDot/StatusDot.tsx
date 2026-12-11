import { cn } from '@/lib/utils';

interface StatusDotProps {
  active: boolean;
  className?: string;
}

export default function StatusDot({ active, className }: StatusDotProps) {
  return (
    <span
      aria-hidden="true"
      className={cn(
        'h-2 w-2 shrink-0 rounded-full',
        active ? 'bg-success' : 'bg-muted-foreground/40',
        className,
      )}
    />
  );
}

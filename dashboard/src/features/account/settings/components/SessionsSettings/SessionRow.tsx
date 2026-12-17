import { formatDistanceToNow } from 'date-fns';
import { LogOut, Monitor, Trash2 } from 'lucide-react';
import { Badge } from '@/components/ui/v3/badge';
import { Button, ButtonWithLoading } from '@/components/ui/v3/button';
import { TableCell, TableRow } from '@/components/ui/v3/table';
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/v3/tooltip';

function formatDateTime(value: string) {
  return new Date(value).toLocaleString(undefined, {
    dateStyle: 'medium',
    timeStyle: 'short',
  });
}

interface RelativeTimeProps {
  label: string;
  value: string;
}

function RelativeTime({ label, value }: RelativeTimeProps) {
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <span>
          {label} {formatDistanceToNow(new Date(value), { addSuffix: true })}
        </span>
      </TooltipTrigger>
      <TooltipContent>{formatDateTime(value)}</TooltipContent>
    </Tooltip>
  );
}

interface SessionRowProps {
  createdAt: string;
  expiresAt: string;
  isCurrent: boolean;
  loading: boolean;
  disabled: boolean;
  onAction: () => void;
}

function SessionAction({
  isCurrent,
  loading,
  disabled,
  onAction,
}: Pick<SessionRowProps, 'isCurrent' | 'loading' | 'disabled' | 'onAction'>) {
  return (
    <div className="flex justify-end">
      {isCurrent ? (
        <Tooltip>
          <TooltipTrigger asChild>
            <Button
              type="button"
              variant="subtle"
              aria-label="Sign out"
              onClick={onAction}
              className="hover:text-destructive dark:hover:text-destructive"
            >
              <LogOut className="h-4 w-4" />
            </Button>
          </TooltipTrigger>
          <TooltipContent>Sign out</TooltipContent>
        </Tooltip>
      ) : (
        <Tooltip>
          <TooltipTrigger asChild>
            <ButtonWithLoading
              type="button"
              variant="subtle"
              aria-label="Delete session"
              loading={loading}
              disabled={disabled}
              onClick={onAction}
              loaderClassName="mr-0 h-4 w-4"
              className="hover:text-destructive dark:hover:text-destructive"
            >
              {!loading && <Trash2 className="h-4 w-4" />}
            </ButtonWithLoading>
          </TooltipTrigger>
          <TooltipContent>Delete</TooltipContent>
        </Tooltip>
      )}
    </div>
  );
}

export default function SessionRow({
  createdAt,
  expiresAt,
  isCurrent,
  ...action
}: SessionRowProps) {
  return (
    <TableRow>
      <TableCell>
        <span className="flex min-w-0 items-center gap-3">
          <Monitor className="h-4 w-4 shrink-0 text-muted-foreground" />
          <span className="truncate font-medium">
            {isCurrent ? 'This browser' : 'Other session'}
          </span>
          {isCurrent && (
            <Badge variant="outline" className="border-success/40 text-success">
              Current
            </Badge>
          )}
        </span>
      </TableCell>
      <TableCell className="truncate text-muted-foreground">
        <RelativeTime label="Signed in" value={createdAt} />
      </TableCell>
      <TableCell className="hidden truncate text-muted-foreground sm:table-cell">
        <RelativeTime label="Expires" value={expiresAt} />
      </TableCell>
      <TableCell className="w-16">
        <SessionAction isCurrent={isCurrent} {...action} />
      </TableCell>
    </TableRow>
  );
}

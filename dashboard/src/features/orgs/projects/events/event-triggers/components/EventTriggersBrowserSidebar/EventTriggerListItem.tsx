import { Ellipsis, Pencil, Trash2 } from 'lucide-react';
import Link from 'next/link';
import { useRouter } from 'next/router';
import { useRef, useState } from 'react';
import { Button } from '@/components/ui/v3/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/v3/dropdown-menu';
import { TextWithTooltip } from '@/features/orgs/projects/common/components/TextWithTooltip';
import type { BaseEventTriggerFormTriggerProps } from '@/features/orgs/projects/events/event-triggers/components/BaseEventTriggerForm';
import { DeleteEventTriggerDialog } from '@/features/orgs/projects/events/event-triggers/components/DeleteEventTriggerDialog';
import { EditEventTriggerForm } from '@/features/orgs/projects/events/event-triggers/components/EditEventTriggerForm';
import type { EventTriggerViewModel } from '@/features/orgs/projects/events/event-triggers/types';
import { cn } from '@/lib/utils';

export interface EventTriggerListItemProps {
  eventTrigger: EventTriggerViewModel;
}

// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
export default function EventTriggerListItem({
  eventTrigger,
}: EventTriggerListItemProps) {
  const router = useRouter();
  const { orgSlug, appSubdomain, eventTriggerSlug } = router.query;
  const editTriggerRef = useRef<BaseEventTriggerFormTriggerProps | null>(null);
  const isSelected = eventTrigger.name === eventTriggerSlug;
  const href = `/orgs/${orgSlug}/projects/${appSubdomain}/events/event-triggers/${eventTrigger.name}`;
  const [isMenuOpen, setIsMenuOpen] = useState(false);

  const [showDeleteEventTriggerDialog, setShowDeleteEventTriggerDialog] =
    useState(false);

  return (
    <>
      <div className="group pb-1">
        <Button
          asChild
          variant="link"
          size="sm"
          className={cn(
            'flex w-full max-w-full justify-between pl-0 text-sm+ hover:bg-accent hover:no-underline',
            {
              'bg-table-selected': isSelected,
            },
          )}
        >
          <div className="flex w-full max-w-full items-center">
            <Link
              href={href}
              className={cn(
                'flex h-full w-[calc(100%-1.6rem)] items-center p-[0.625rem] pr-0 text-left',
                {
                  'text-primary': isSelected,
                },
              )}
            >
              <TextWithTooltip
                containerClassName="w-full"
                className={cn('!truncate text-sm+', {
                  'text-primary': isSelected,
                })}
                text={eventTrigger.name}
              />
            </Link>

            <DropdownMenu
              modal={false}
              open={isMenuOpen}
              onOpenChange={setIsMenuOpen}
            >
              <DropdownMenuTrigger
                asChild
                className={cn(
                  'relative z-10 opacity-0 transition-opacity group-hover:opacity-100',
                  {
                    'opacity-100': isSelected || isMenuOpen,
                  },
                )}
              >
                <Button
                  variant="subtle"
                  size="icon-xs"
                  data-testid={`event-trigger-menu-${eventTrigger.name}`}
                  onClick={(event) => {
                    event.preventDefault();
                    event.stopPropagation();
                  }}
                >
                  <Ellipsis className="size-6" />
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent
                align="start"
                side="bottom"
                className="w-52"
                forceMount
              >
                <DropdownMenuItem
                  onSelect={() => {
                    editTriggerRef.current?.open?.();
                  }}
                  className="cursor-pointer gap-2"
                >
                  <Pencil className="size-4" />
                  Edit Event Trigger
                </DropdownMenuItem>
                <DropdownMenuItem
                  onSelect={() => setShowDeleteEventTriggerDialog(true)}
                  className="cursor-pointer gap-2 text-destructive focus:bg-destructive-hover focus:text-destructive"
                >
                  <Trash2 className="size-4" />
                  Delete Event Trigger
                </DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
          </div>
        </Button>
      </div>
      <EditEventTriggerForm
        eventTrigger={eventTrigger}
        trigger={(controls) => {
          editTriggerRef.current = controls;
          return null;
        }}
      />
      <DeleteEventTriggerDialog
        open={showDeleteEventTriggerDialog}
        setOpen={setShowDeleteEventTriggerDialog}
        eventTriggerToDelete={eventTrigger.name}
      />
    </>
  );
}

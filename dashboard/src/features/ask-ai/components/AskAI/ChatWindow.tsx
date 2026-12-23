import { Content } from '@radix-ui/react-dialog';
import { suppressOthers } from 'aria-hidden';
import {
  ArrowLeft,
  History,
  Maximize2,
  Minimize2,
  Minus,
  Plus,
  Sparkles,
} from 'lucide-react';
import { type ReactNode, useLayoutEffect, useRef } from 'react';
import { Button } from '@/components/ui/v3/button';
import { DialogClose, DialogTitle } from '@/components/ui/v3/dialog';
import { cn } from '@/lib/utils';

export interface WindowControls {
  maximized: boolean;
  onToggleSize: VoidFunction;
}

interface ChatHeaderProps extends WindowControls {
  onNewChat?: VoidFunction;
  onHistory?: VoidFunction;
  history?: boolean;
}

function ChatHeader({
  maximized,
  onToggleSize,
  onNewChat,
  onHistory,
  history,
}: ChatHeaderProps) {
  const historyLabel = history ? 'Back to chat' : 'Chat history';
  return (
    <div className="flex shrink-0 items-center gap-1 border-b py-2.5 pr-2 pl-4">
      <DialogTitle className="mr-auto flex items-center gap-2 text-base">
        <Sparkles className="size-4 text-primary" /> Ask AI
      </DialogTitle>
      <Button
        variant="ghost"
        size="icon-sm"
        aria-label={historyLabel}
        title={historyLabel}
        onClick={onHistory}
        disabled={!onHistory}
      >
        {history ? <ArrowLeft /> : <History />}
      </Button>
      <Button
        size="xs"
        variant="ghost"
        className="gap-1"
        aria-label="New chat"
        title="New chat"
        onClick={onNewChat}
        disabled={!onNewChat}
      >
        <Plus /> <span className="hidden min-[380px]:inline">New chat</span>
      </Button>
      <WindowButtons maximized={maximized} onToggleSize={onToggleSize} />
    </div>
  );
}

function WindowButtons({ maximized, onToggleSize }: WindowControls) {
  const sizeLabel = maximized ? 'Restore chat' : 'Maximize chat';
  return (
    <>
      <DialogClose asChild>
        <Button
          variant="ghost"
          size="icon-sm"
          aria-label="Minimize chat"
          title="Minimize chat"
        >
          <Minus />
        </Button>
      </DialogClose>
      <Button
        variant="ghost"
        size="icon-sm"
        aria-label={sizeLabel}
        title={sizeLabel}
        onClick={onToggleSize}
      >
        {maximized ? <Minimize2 /> : <Maximize2 />}
      </Button>
    </>
  );
}

interface ChatWindowProps extends ChatHeaderProps {
  children: ReactNode;
  onOpenAutoFocus?: (event: Event) => void;
}

export default function ChatWindow({
  children,
  onOpenAutoFocus,
  ...controls
}: ChatWindowProps) {
  const windowRef = useRef<HTMLDivElement>(null);

  // Switching Radix's modal prop remounts the entire chat. Keep its focus
  // loop mounted and make the rest of the page inert only while maximized.
  useLayoutEffect(() => {
    if (controls.maximized && windowRef.current) {
      return suppressOthers(windowRef.current);
    }
  }, [controls.maximized]);

  return (
    <Content
      ref={windowRef}
      aria-modal={controls.maximized}
      onOpenAutoFocus={onOpenAutoFocus}
      onInteractOutside={(event) => event.preventDefault()}
      onFocusOutside={(event) => {
        if (
          controls.maximized &&
          event.target instanceof Element &&
          event.target.closest('[aria-hidden="true"]')
        ) {
          windowRef.current?.focus({ preventScroll: true });
        }
      }}
      onEscapeKeyDown={(event) => {
        if (!windowRef.current?.contains(document.activeElement)) {
          event.preventDefault();
        }
      }}
      className={cn(
        'fixed flex flex-col overflow-hidden bg-background text-foreground shadow-overlay outline-none',
        controls.maximized
          ? 'inset-0 z-[45] h-dvh pt-[env(safe-area-inset-top)] pb-[env(safe-area-inset-bottom)]'
          : 'right-4 bottom-[calc(1rem+env(safe-area-inset-bottom))] z-40 h-[min(48rem,calc(100dvh-2rem-env(safe-area-inset-bottom)))] w-[min(max(36rem,30vw),calc(100vw-2rem))] origin-bottom-right rounded-2xl border motion-safe:animate-in motion-safe:fade-in-0 motion-safe:zoom-in-95 sm:right-6 sm:bottom-6 sm:max-h-[calc(100dvh-3rem)]',
      )}
    >
      <ChatHeader {...controls} />
      <div className="flex min-h-0 w-full flex-1 flex-col">{children}</div>
    </Content>
  );
}

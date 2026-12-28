import { Content } from '@radix-ui/react-dialog';
import { suppressOthers } from 'aria-hidden';
import {
  ArrowLeft,
  History,
  Maximize2,
  Minimize2,
  PanelRightClose,
  PanelRightOpen,
  Plus,
  Sparkles,
  X,
} from 'lucide-react';
import { type ReactNode, type RefObject, useLayoutEffect, useRef } from 'react';
import {
  PanelResizeHandle,
  type PanelWidth,
} from '@/components/layout/PanelResizeHandle';
import { Badge } from '@/components/ui/v3/badge';
import { Button } from '@/components/ui/v3/button';
import { DialogClose, DialogTitle } from '@/components/ui/v3/dialog';
import type { AutoHide } from '@/features/ask-ai/hooks/useAutoHide';
import { cn } from '@/lib/utils';

export interface WindowControls {
  maximized: boolean;
  mobile: boolean;
  docked: boolean;
  // Set only while chat floats over the page.
  autoHide?: AutoHide;
  panel: PanelWidth;
  onToggleDock?: VoidFunction;
  onToggleSize: VoidFunction;
}

interface ChatHeaderProps extends WindowControls {
  onNewChat?: VoidFunction;
  onHistory?: VoidFunction;
  history?: boolean;
}

interface ToolProps {
  label: string;
  action?: VoidFunction;
  children: ReactNode;
}

function ChatTool({ label, action, children }: ToolProps) {
  return (
    <Button
      variant="subtle"
      size="icon-sm"
      aria-label={label}
      title={label}
      onClick={action}
      disabled={!action}
    >
      {children}
    </Button>
  );
}

function ChatHeader({
  maximized,
  docked,
  mobile,
  onToggleDock,
  onToggleSize,
  onNewChat,
  onHistory,
  history,
}: ChatHeaderProps) {
  return (
    <div className="flex h-14 shrink-0 items-center border-b pr-2 pl-4 md:h-[65px]">
      <DialogTitle className="flex shrink-0 items-center gap-2 text-base">
        <Sparkles className="size-4 text-primary" /> Ask AI
      </DialogTitle>
      <Badge
        variant="outline"
        className="mr-auto ml-2 h-5 shrink-0 border-foreground/10 bg-foreground/[0.04] px-1.5 font-medium text-2xs text-muted-foreground"
      >
        Beta
      </Badge>
      <ChatTool
        label={history ? 'Back to chat' : 'Chat history'}
        action={onHistory}
      >
        {history ? <ArrowLeft /> : <History />}
      </ChatTool>
      <ChatTool label="New chat" action={onNewChat}>
        <Plus />
      </ChatTool>
      <div className="mx-1 h-4 border-l" />
      {onToggleDock && (
        <ChatTool
          label={docked ? 'Overlay chat' : 'Dock chat'}
          action={onToggleDock}
        >
          {docked ? <PanelRightClose /> : <PanelRightOpen />}
        </ChatTool>
      )}
      {!mobile && (
        <ChatTool
          label={maximized ? 'Restore chat' : 'Maximize chat'}
          action={onToggleSize}
        >
          {maximized ? <Minimize2 /> : <Maximize2 />}
        </ChatTool>
      )}
      <DialogClose asChild>
        <Button
          variant="subtle"
          size="icon-sm"
          aria-label="Close chat"
          title="Close chat (Esc)"
        >
          <X />
        </Button>
      </DialogClose>
    </div>
  );
}

function ShowChat({ onShow }: { onShow: VoidFunction }) {
  return (
    <Button
      variant="ghost"
      size="inline"
      aria-label="Show chat"
      title="Show chat"
      className="absolute inset-y-0 left-0 z-20 w-10 items-start rounded-none bg-background pt-6"
      onClick={onShow}
    >
      <Sparkles className="text-primary" />
    </Button>
  );
}

// Switching Radix's modal prop remounts the chat. Keep the same content and
// make the rest of the page inert only while maximized.
function useIsolation(ref: RefObject<HTMLElement | null>, maximized: boolean) {
  useLayoutEffect(() => {
    if (maximized && ref.current) {
      return suppressOthers(ref.current);
    }
  }, [ref, maximized]);
}

function placementClassName({ maximized, docked, autoHide }: WindowControls) {
  if (maximized) {
    return 'fixed inset-0 z-[45] h-dvh pt-[env(safe-area-inset-top)] pb-[env(safe-area-inset-bottom)]';
  }
  if (docked) {
    return 'relative border-l';
  }
  return cn(
    'absolute inset-y-0 right-0 z-40 border-l shadow-overlay motion-safe:transition-transform motion-safe:duration-200 motion-safe:data-[state=open]:animate-in motion-safe:data-[state=open]:slide-in-from-right-4',
    autoHide?.hidden && 'translate-x-[calc(100%-2.5rem)]',
  );
}

interface ChatWindowProps extends ChatHeaderProps {
  children: ReactNode;
}

export default function ChatWindow({ children, ...controls }: ChatWindowProps) {
  const windowRef = useRef<HTMLDivElement>(null);
  const { maximized, autoHide, panel } = controls;
  useIsolation(windowRef, maximized);

  return (
    <Content
      ref={windowRef}
      aria-modal={maximized}
      {...autoHide?.hoverProps}
      // Typing in chat or tabbing to it brings it back.
      onKeyUp={autoHide?.show}
      onKeyDownCapture={(event) => {
        // Radix loops Tab even in non-modal dialogs. Let the browser move
        // focus between chat and the workspace while both are interactive.
        if (!maximized && event.key === 'Tab') {
          event.stopPropagation();
        }
      }}
      onInteractOutside={(event) => {
        event.preventDefault();
        if (event.detail.originalEvent.type !== 'focusin') {
          autoHide?.hide();
        }
      }}
      onFocusOutside={(event) => {
        if (
          maximized &&
          event.target instanceof Element &&
          event.target.closest('[aria-hidden="true"]')
        ) {
          windowRef.current?.focus({ preventScroll: true });
        }
      }}
      onEscapeKeyDown={(event) => {
        if (
          !maximized &&
          !windowRef.current?.contains(document.activeElement)
        ) {
          event.preventDefault();
        }
      }}
      style={maximized ? undefined : { width: panel.width }}
      className={cn(
        'flex min-h-0 shrink-0 flex-col overflow-hidden bg-background text-foreground outline-none',
        placementClassName(controls),
      )}
    >
      {!maximized && (
        <PanelResizeHandle
          panel={panel}
          edge="left"
          label="Resize chat"
          className="before:absolute before:top-1/2 before:-left-0.5 before:h-9 before:w-1 before:-translate-y-1/2 before:rounded-full before:bg-muted-foreground/30 hover:before:bg-primary"
        />
      )}
      {autoHide?.hidden && (
        <ShowChat
          onShow={() => {
            autoHide.show();
            windowRef.current?.focus({ preventScroll: true });
          }}
        />
      )}
      <ChatHeader {...controls} />
      <div className="mx-auto flex min-h-0 w-full max-w-3xl flex-1 flex-col">
        {children}
      </div>
    </Content>
  );
}

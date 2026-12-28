import { Sparkles } from 'lucide-react';
import dynamic from 'next/dynamic';
import { createContext, type ReactNode, useContext, useState } from 'react';
import { WorkspaceContext } from '@/components/layout/Workspace';
import { Button } from '@/components/ui/v3/button';
import { Dialog, DialogTrigger } from '@/components/ui/v3/dialog';
import { PopoverClose } from '@/components/ui/v3/popover';
import { useChatLayout } from '@/features/ask-ai/hooks/useChatLayout';
import { useChatNavigation } from '@/features/ask-ai/hooks/useChatNavigation';
import { useIsPlatform } from '@/features/orgs/projects/common/hooks/useIsPlatform';
import { useAuth } from '@/providers/Auth';

const AskAIChat = dynamic(() => import('./AskAIChat'), { ssr: false });
const OpenChat = createContext<VoidFunction | null>(null);
const Enabled = createContext(false);

export function AskAITrigger() {
  const enabled = useContext(Enabled);
  if (!enabled) {
    return null;
  }
  return (
    <DialogTrigger asChild>
      <Button
        variant="outline"
        size="xs"
        title="Ask AI"
        className="gap-1.5 px-2.5 data-[state=open]:border-primary/30 data-[state=open]:bg-primary/10 data-[state=open]:text-primary max-[440px]:size-8 max-[440px]:p-0"
      >
        <Sparkles className="text-primary" />
        <span className="max-[440px]:sr-only">Ask AI</span>
      </Button>
    </DialogTrigger>
  );
}

export function AskAIMenuItem() {
  const open = useContext(OpenChat);
  if (!open) {
    return null;
  }
  return (
    <PopoverClose asChild>
      <Button variant="menu" onClick={open} aria-haspopup="dialog">
        <Sparkles className="text-primary" /> Ask AI
      </Button>
    </PopoverClose>
  );
}

interface AskAIProps {
  orgSlug?: string;
  appSubdomain?: string;
  hasNavigation?: boolean;
  header?: ReactNode;
  children?: ReactNode;
}

type WindowMode = 'initial' | 'minimized' | 'panel' | 'maximized';

export default function AskAI({
  header,
  children,
  hasNavigation = false,
  ...scope
}: AskAIProps) {
  const { user, isAuthenticated, isSigningOut } = useAuth();
  const isPlatform = useIsPlatform();
  const aiUrl = process.env.NEXT_PUBLIC_NHOST_AI_URL?.trim().replace(
    /\/+$/,
    '',
  );
  const transfer = useChatNavigation(
    user?.id,
    scope.orgSlug,
    scope.appSubdomain,
  );
  const [mode, setMode] = useState<WindowMode>(() =>
    transfer ? (transfer.maximized ? 'maximized' : 'panel') : 'initial',
  );
  const enabled =
    isPlatform && aiUrl && user && isAuthenticated && !isSigningOut;
  const maximized = mode === 'maximized';
  const open = !!enabled && (maximized || mode === 'panel');
  const { workspace, controls } = useChatLayout(open, maximized, hasNavigation);

  return (
    <Dialog
      modal={false}
      open={open}
      onOpenChange={(visible) => setMode(visible ? 'panel' : 'minimized')}
    >
      <Enabled value={!!enabled}>
        <OpenChat value={enabled && !open ? () => setMode('panel') : null}>
          {header ?? <AskAITrigger />}
        </OpenChat>
      </Enabled>
      <div className="relative flex min-h-0 flex-1 overflow-x-clip">
        <WorkspaceContext value={workspace}>{children}</WorkspaceContext>
        {controls.autoHide && <div className="w-10 shrink-0" />}
        {enabled && mode !== 'initial' && (
          <AskAIChat
            key={user.id}
            {...scope}
            transfer={transfer}
            aiUrl={aiUrl}
            userId={user.id}
            {...controls}
            onToggleSize={() => setMode(maximized ? 'panel' : 'maximized')}
          />
        )}
      </div>
    </Dialog>
  );
}

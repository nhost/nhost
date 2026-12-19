import { Sparkles } from 'lucide-react';
import dynamic from 'next/dynamic';
import { createContext, type ReactNode, useContext, useState } from 'react';
import { Button } from '@/components/ui/v3/button';
import { Dialog, DialogTrigger } from '@/components/ui/v3/dialog';
import { PopoverClose } from '@/components/ui/v3/popover';
import { useChatNavigation } from '@/features/ask-ai/hooks/useChatNavigation';
import { useIsPlatform } from '@/features/orgs/projects/common/hooks/useIsPlatform';
import { useAuth } from '@/providers/Auth';

const AskAIChat = dynamic(() => import('./AskAIChat'), { ssr: false });
const OpenChat = createContext<VoidFunction | null>(null);

export function AskAIMenuItem() {
  const open = useContext(OpenChat);
  if (!open) {
    return null;
  }

  return (
    <PopoverClose asChild>
      <Button
        variant="ghost"
        className="h-9 w-full justify-start gap-2 px-2"
        onClick={open}
        aria-haspopup="dialog"
      >
        <Sparkles className="text-primary" /> Ask AI
      </Button>
    </PopoverClose>
  );
}

interface AskAIProps {
  orgSlug?: string;
  appSubdomain?: string;
  children?: ReactNode;
}

type WindowMode = 'initial' | 'minimized' | 'floating' | 'maximized';

export default function AskAI({ children, ...scope }: AskAIProps) {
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
    transfer ? (transfer.maximized ? 'maximized' : 'floating') : 'initial',
  );
  const maximized = mode === 'maximized';
  const open = maximized || mode === 'floating';
  const enabled =
    isPlatform && aiUrl && user && isAuthenticated && !isSigningOut;

  return (
    <>
      <OpenChat value={enabled && !open ? () => setMode('floating') : null}>
        {children}
      </OpenChat>
      {enabled && (
        <Dialog
          modal={maximized}
          open={open}
          onOpenChange={(visible) =>
            setMode(visible ? 'floating' : 'minimized')
          }
        >
          <div
            hidden={open}
            className="fixed right-4 bottom-[calc(1rem+env(safe-area-inset-bottom))] z-[45] rounded-full shadow-lg sm:right-6 sm:bottom-6"
          >
            <DialogTrigger asChild>
              <Button size="lg" className="h-12 gap-2 rounded-full px-5">
                <Sparkles aria-hidden="true" /> Ask AI
              </Button>
            </DialogTrigger>
          </div>
          {mode !== 'initial' && (
            <AskAIChat
              key={user.id}
              {...scope}
              transfer={transfer}
              aiUrl={aiUrl}
              userId={user.id}
              maximized={maximized}
              onToggleSize={() => setMode(maximized ? 'floating' : 'maximized')}
            />
          )}
        </Dialog>
      )}
    </>
  );
}

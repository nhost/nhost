import { Home } from 'lucide-react';
import Link from 'next/link';
import { useRouter } from 'next/router';
import { type ComponentPropsWithoutRef, useEffect } from 'react';

import { useMediaQuery } from '@/components/common/useMediaQuery';
import { AccountMenu } from '@/components/layout/AccountMenu';
import { DashboardNavigationSheet } from '@/components/layout/DashboardNavigation';
import { useCurrentRoute } from '@/components/layout/DashboardNavigation/useCurrentRoute';
import { Logo } from '@/components/presentational/Logo';
import { Button } from '@/components/ui/v3/button';
import { AskAI, AskAITrigger } from '@/features/ask-ai/components/AskAI';
import {
  CommandPalette,
  CommandPaletteIconTrigger,
  CommandPaletteTrigger,
  useCommandPalette,
} from '@/features/command-palette';
import { CreateOrgFormDialog } from '@/features/orgs/components/CreateOrgFormDialog';
import {
  setCreateOrgDialogOpen,
  useCreateOrgDialogOpen,
} from '@/features/orgs/components/CreateOrgFormDialog/createOrgDialogStore';
import {
  InboxPopover,
  InboxPopoverTrigger,
  useInbox,
} from '@/features/orgs/components/members/components/InboxPopover';
import { useUpgradePlanLink } from '@/features/orgs/hooks/useUpgradePlanLink';
import { PlatformOnly } from '@/features/orgs/projects/common/components/PlatformOnly';
import { cn } from '@/lib/utils';
import { getSingleQueryParam } from '@/utils/getSingleQueryParam';
import HeaderNavigation from './HeaderNavigation';
import HeaderNavigationSheet from './HeaderNavigationSheet';
import MobileAccountMenu from './MobileAccountMenu';
import SupportPopover from './SupportPopover';

export type HeaderProps = ComponentPropsWithoutRef<'header'> & {
  hideNavigation?: boolean;
};

interface HeaderStartProps {
  isDesktop: boolean;
  hideNavigation: boolean;
}

function HeaderStart({ isDesktop, hideNavigation }: HeaderStartProps) {
  const router = useRouter();
  // Only organization pages have navigation to open; elsewhere the mobile
  // header keeps the logo, as on desktop.
  const { isOrgRoute } = useCurrentRoute();
  const showNavigationSheet = !isDesktop && isOrgRoute;
  const currentOrgSlug = getSingleQueryParam(router.query.orgSlug);
  const dashboardHref = currentOrgSlug
    ? `/orgs/${currentOrgSlug}/projects`
    : '/';

  return (
    <div
      className={cn('flex min-w-0 items-center gap-2', !isDesktop && 'flex-1')}
    >
      {showNavigationSheet ? (
        <DashboardNavigationSheet />
      ) : (
        <Link
          href={dashboardHref}
          aria-label="Dashboard"
          className="group relative grid h-6 w-6 shrink-0 place-items-center"
        >
          <Logo className="col-start-1 row-start-1 h-6 w-6 cursor-pointer transition-all duration-300 ease-out motion-safe:group-hover:-rotate-12 motion-safe:group-hover:scale-75 motion-safe:group-hover:opacity-0" />
          <Home
            aria-hidden="true"
            strokeWidth={2}
            className="col-start-1 row-start-1 h-5 w-5 rotate-12 scale-75 text-foreground opacity-0 transition-all duration-300 ease-out motion-safe:group-hover:rotate-0 motion-safe:group-hover:scale-100 motion-safe:group-hover:opacity-100"
          />
        </Link>
      )}

      {!hideNavigation &&
        (isDesktop ? <HeaderNavigation /> : <HeaderNavigationSheet />)}
    </div>
  );
}

interface HeaderActionsProps {
  isDesktop: boolean;
  hasUnread: boolean;
}

function HeaderActions({ isDesktop, hasUnread }: HeaderActionsProps) {
  const { isFreeOrganization, href: upgradeHref } = useUpgradePlanLink();

  if (!isDesktop) {
    return <MobileAccountMenu hasUnreadInbox={hasUnread} />;
  }

  return (
    <>
      <PlatformOnly>
        {isFreeOrganization && upgradeHref && (
          <Button asChild size="xs" variant="outline">
            <Link href={upgradeHref}>Upgrade</Link>
          </Button>
        )}

        <InboxPopoverTrigger hasUnread={hasUnread} />
      </PlatformOnly>
      <SupportPopover />
      <AccountMenu />
    </>
  );
}

interface DashboardFrameProps extends HeaderProps {
  hasNavigation?: boolean;
}

export default function DashboardFrame({
  hasNavigation,
  children,
  ...props
}: DashboardFrameProps) {
  const { orgSlug, appSubdomain } = useCurrentRoute();

  return (
    <AskAI
      orgSlug={orgSlug}
      appSubdomain={appSubdomain}
      hasNavigation={hasNavigation}
      header={<HeaderBar {...props} />}
    >
      {children}
    </AskAI>
  );
}

function HeaderBar({
  className,
  hideNavigation = false,
  ...props
}: HeaderProps) {
  // Most users are on desktop, so render it until the viewport is known.
  const isDesktop = useMediaQuery('md', { initialValue: true });
  const hasRoomForSearchBox = useMediaQuery('lg', { initialValue: true });
  // One owner for both layouts, so switching between them neither posts the
  // pending organization request again nor drops its result.
  const inbox = useInbox();
  const { openCommandPalette, paletteProps } = useCommandPalette();
  const createOrgDialogOpen = useCreateOrgDialogOpen();
  // The open state lives in a module, so it would otherwise outlive the header
  // and reopen the dialog the next time it mounts.
  useEffect(() => () => setCreateOrgDialogOpen(false), []);

  return (
    <header
      className={cn(
        'relative z-40 flex h-14 w-full transform-gpu items-center gap-2 border-b px-4',
        className,
      )}
      {...props}
    >
      <HeaderStart isDesktop={isDesktop} hideNavigation={hideNavigation} />

      {hasRoomForSearchBox && (
        <div className="flex min-w-0 flex-1 justify-center">
          <CommandPaletteTrigger
            className="w-full max-w-[28rem]"
            onOpen={openCommandPalette}
          />
        </div>
      )}

      <div className="ml-auto flex shrink-0 items-center justify-end gap-2">
        {!hasRoomForSearchBox && (
          <CommandPaletteIconTrigger onOpen={openCommandPalette} />
        )}

        <AskAITrigger />
        <HeaderActions isDesktop={isDesktop} hasUnread={inbox.hasUnread} />
      </div>

      {/* Outside the layout switch, so an open palette survives crossing `lg`
          and an open checkout survives crossing `md`. The inbox attaches to
          the bell or to the mobile account menu; the organization switcher of
          either layout opens the dialog. */}
      <CommandPalette {...paletteProps} />
      <PlatformOnly>
        <InboxPopover inbox={inbox} />
        <CreateOrgFormDialog
          hideNewOrgButton
          isOpen={createOrgDialogOpen}
          onOpenStateChange={setCreateOrgDialogOpen}
        />
      </PlatformOnly>
    </header>
  );
}

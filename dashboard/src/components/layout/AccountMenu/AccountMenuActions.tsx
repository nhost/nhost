import { ShieldCheck, UserRound } from 'lucide-react';
import NextLink from 'next/link';
import { useRouter } from 'next/router';
import { Button } from '@/components/ui/v3/button';
import {
  ACCOUNT_SETTINGS_DEFAULT_TAB,
  type AccountSettingsTab,
  getAccountSettingsHref,
} from '@/features/account/settings/accountSettingsTabs';
import { cn } from '@/lib/utils';
import { getSingleQueryParam } from '@/utils/getSingleQueryParam';

const SECURITY_TABS: string[] = [
  'authentication',
  'sessions',
  'personal-access-tokens',
] satisfies AccountSettingsTab[];

const activeClassName =
  'bg-accent text-primary hover:bg-accent hover:text-primary';

interface AccountMenuActionsProps {
  onNavigate?: VoidFunction;
}

export default function AccountMenuActions({
  onNavigate,
}: AccountMenuActionsProps) {
  const router = useRouter();
  const isAccountPage = router.pathname === '/account';
  const currentTab =
    getSingleQueryParam(router.query.tab) ?? ACCOUNT_SETTINGS_DEFAULT_TAB;
  const isGeneralActive = isAccountPage && currentTab === 'general';
  const isSecurityActive = isAccountPage && SECURITY_TABS.includes(currentTab);

  return (
    <div className="grid grid-flow-row gap-1 p-2">
      <Button
        asChild
        variant="menu"
        className={cn(isGeneralActive && activeClassName)}
      >
        <NextLink
          href={getAccountSettingsHref('general')}
          onClick={onNavigate}
          aria-current={isGeneralActive ? 'page' : undefined}
        >
          <UserRound className="h-4 w-4" />
          Account settings
        </NextLink>
      </Button>
      <Button
        asChild
        variant="menu"
        className={cn(isSecurityActive && activeClassName)}
      >
        <NextLink
          href={getAccountSettingsHref('authentication')}
          onClick={onNavigate}
          aria-current={isSecurityActive ? 'page' : undefined}
        >
          <ShieldCheck className="h-4 w-4" />
          Security
        </NextLink>
      </Button>
    </div>
  );
}

import { ThemeSwitcher } from '@/components/common/ThemeSwitcher';
import { Separator } from '@/components/ui/v3/separator';
import { useIsPlatform } from '@/features/orgs/projects/common/hooks/useIsPlatform';
import AccountMenuActions from './AccountMenuActions';
import AccountMenuSignOut from './AccountMenuSignOut';

interface AccountMenuContentProps {
  onNavigate?: VoidFunction;
}

export default function AccountMenuContent({
  onNavigate,
}: AccountMenuContentProps) {
  const isPlatform = useIsPlatform();

  return (
    <div className="grid grid-flow-row">
      <Separator />

      {isPlatform && (
        <>
          <AccountMenuActions onNavigate={onNavigate} />

          <Separator />
        </>
      )}

      <div className="p-2">
        <ThemeSwitcher />
      </div>

      {isPlatform && (
        <>
          <Separator />
          <AccountMenuSignOut />
        </>
      )}
    </div>
  );
}

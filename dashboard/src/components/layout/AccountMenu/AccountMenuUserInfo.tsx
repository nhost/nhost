import { useIsPlatform } from '@/features/orgs/projects/common/hooks/useIsPlatform';
import { useUserData } from '@/hooks/useUserData';
import { cn } from '@/lib/utils';
import { LOCAL_DISPLAY_NAME } from './constants';
import UserAvatar from './UserAvatar';

export default function AccountMenuUserInfo() {
  const isPlatform = useIsPlatform();
  const user = useUserData();
  const displayName = isPlatform ? user?.displayName : LOCAL_DISPLAY_NAME;
  const email = isPlatform ? user?.email : undefined;

  return (
    <div
      className={cn(
        'grid grid-flow-col items-center justify-start gap-3 p-3',
        !isPlatform && 'gap-4',
      )}
    >
      <UserAvatar className="h-10 w-10" />

      <div className="grid grid-flow-row">
        <span className="font-semibold leading-tight">{displayName}</span>
        {email && (
          <span className="text-muted-foreground text-sm leading-tight">
            {email}
          </span>
        )}
      </div>
    </div>
  );
}

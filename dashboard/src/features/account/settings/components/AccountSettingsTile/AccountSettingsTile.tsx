import type { ReactNode } from 'react';
import { AccountSettingsCard } from '@/features/account/settings/components/AccountSettingsCard';
import { StatusDot } from '@/features/account/settings/components/StatusDot';
import { cn } from '@/lib/utils';

interface AccountSettingsTileProps {
  icon: ReactNode;
  title: ReactNode;
  active: boolean;
  status: string;
  description: ReactNode;
  action: ReactNode;
}

export default function AccountSettingsTile({
  icon,
  title,
  active,
  status,
  description,
  action,
}: AccountSettingsTileProps) {
  return (
    <AccountSettingsCard className="flex h-full flex-col px-6">
      <div className="flex h-10 w-10 items-center justify-center rounded-lg border bg-muted text-muted-foreground">
        {icon}
      </div>

      <div className="grid gap-1">
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
          <h3 className="font-semibold text-lg">{title}</h3>
          <span
            className={cn(
              'inline-flex items-center gap-2 text-sm',
              active ? 'text-foreground' : 'text-muted-foreground',
            )}
          >
            <StatusDot active={active} />
            {status}
          </span>
        </div>
        <p className="text-muted-foreground">{description}</p>
      </div>

      <div className="mt-auto pt-2">{action}</div>
    </AccountSettingsCard>
  );
}

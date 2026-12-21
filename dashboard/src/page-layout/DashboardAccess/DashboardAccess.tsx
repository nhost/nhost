import type { PropsWithChildren } from 'react';
import Analytics from '@/components/analytics/analytics';
import { AuthenticationGuard } from '@/providers/Authentication';
import { isPlatform } from '@/utils/env';
import LocalDashboardGuard from './LocalDashboardGuard';

export default function DashboardAccess({ children }: PropsWithChildren) {
  if (!isPlatform()) {
    return <LocalDashboardGuard>{children}</LocalDashboardGuard>;
  }

  return (
    <AuthenticationGuard>
      <Analytics />
      {children}
    </AuthenticationGuard>
  );
}

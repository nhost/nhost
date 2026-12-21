import type { PropsWithChildren } from 'react';
import { OrgStatusRedirect } from '@/features/orgs/components/OrgStatus';
import { OrganizationGuard } from '@/features/orgs/guards/OrganizationGuard';

/**
 * Wait for the organization to load. The content region scrolls the page.
 */
export default function OrganizationScope({ children }: PropsWithChildren) {
  return (
    <OrganizationGuard>
      <OrgStatusRedirect />
      <div className="relative min-h-0 flex-1 overflow-y-auto">{children}</div>
    </OrganizationGuard>
  );
}

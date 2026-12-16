import type { PropsWithChildren } from 'react';
import { OrgStatusRedirect } from '@/features/orgs/components/OrgStatus';
import { OrganizationGuard } from '@/features/orgs/guards/OrganizationGuard';
import { ProjectGuard } from '@/features/orgs/guards/ProjectGuard';
import { useClearQueryCacheOnProjectChange } from '@/features/orgs/projects/common/hooks/useClearQueryCacheOnProjectChange';

/**
 * Wait for the organization and project to load. The content region scrolls
 * the page, unless a layout inside it scrolls a narrower region.
 */
export default function ProjectScope({ children }: PropsWithChildren) {
  useClearQueryCacheOnProjectChange();

  return (
    <OrganizationGuard>
      <OrgStatusRedirect />
      <div className="relative min-h-0 flex-1 overflow-y-auto">
        <ProjectGuard>{children}</ProjectGuard>
      </div>
    </OrganizationGuard>
  );
}

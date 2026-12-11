import { useRouter } from 'next/router';
import {
  AreaSidebarGroup,
  AreaSidebarLink,
  AreaSidebarNav,
  AreaSidebarRoot,
} from '@/components/layout/AreaSidebar';
import { ProLabel } from '@/features/orgs/projects/common/components/ProLabel';
import { getSingleQueryParam } from '@/utils/getSingleQueryParam';

export default function BackupsSidebar() {
  const router = useRouter();
  const orgSlug = getSingleQueryParam(router.query.orgSlug);
  const appSubdomain = getSingleQueryParam(router.query.appSubdomain);

  if (!orgSlug || !appSubdomain) {
    return null;
  }

  const backupsPath = `/orgs/${orgSlug}/projects/${appSubdomain}/database/backups`;

  return (
    <AreaSidebarRoot>
      <AreaSidebarNav ariaLabel="Backups navigation">
        <AreaSidebarGroup label="Backups">
          <AreaSidebarLink href={backupsPath} exact>
            <ProLabel>Scheduled backups</ProLabel>
          </AreaSidebarLink>
          <AreaSidebarLink href={`${backupsPath}/point-in-time`}>
            <ProLabel>Point-in-Time</ProLabel>
          </AreaSidebarLink>
        </AreaSidebarGroup>
        <AreaSidebarGroup label="Transfer">
          <AreaSidebarLink href={`${backupsPath}/import`}>
            <ProLabel>Import backup</ProLabel>
          </AreaSidebarLink>
        </AreaSidebarGroup>
      </AreaSidebarNav>
    </AreaSidebarRoot>
  );
}

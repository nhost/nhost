import { useRouter } from 'next/router';
import { useIsPlatform } from '@/features/orgs/projects/common/hooks/useIsPlatform';
import OrganizationsCombobox from './OrganizationsCombobox';
import ProjectsComboBox from './ProjectsComboBox';

export default function HeaderNavigation() {
  const isPlatform = useIsPlatform();
  const { query } = useRouter();
  const { appSubdomain } = query;

  if (!isPlatform) {
    return null;
  }

  return (
    <nav
      aria-label="Header navigation"
      className="flex min-w-0 flex-row flex-nowrap items-center overflow-x-auto"
    >
      <div className="flex flex-nowrap items-center gap-1">
        <OrganizationsCombobox />
        {appSubdomain && <ProjectsComboBox />}
      </div>
    </nav>
  );
}

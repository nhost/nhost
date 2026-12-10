import Link from 'next/link';
import { useRouter } from 'next/router';
import OrganizationsCombobox from '@/components/layout/Header/OrganizationsCombobox';
import ProjectsComboBox from '@/components/layout/Header/ProjectsComboBox';
import { useIsPlatform } from '@/features/orgs/projects/common/hooks/useIsPlatform';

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
        {typeof query.orgSlug === 'string' &&
          typeof appSubdomain === 'string' && (
            <Link
              className="rounded-md px-3 py-2 font-medium text-sm hover:bg-accent"
              href={`/orgs/${query.orgSlug}/projects/${appSubdomain}/branches?tab=all`}
            >
              Branches
            </Link>
          )}
      </div>
    </nav>
  );
}

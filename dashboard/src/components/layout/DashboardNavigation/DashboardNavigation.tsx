import { NavigationList } from '@/components/layout/NavigationList';
import OrganizationNavigation from './OrganizationNavigation';
import ProjectNavigation from './ProjectNavigation';
import { useCurrentRoute } from './useCurrentRoute';

/**
 * The dashboard's navigation for the current route. Hosts decide how to
 * frame it: `AppLayout` docks it in a `DashboardSidebar`, the header opens it
 * in a `DashboardNavigationSheet` on small screens.
 */
export default function DashboardNavigation() {
  const { isProjectRoute } = useCurrentRoute();

  return (
    <NavigationList
      ariaLabel={
        isProjectRoute ? 'Project navigation' : 'Organization navigation'
      }
    >
      {isProjectRoute ? <ProjectNavigation /> : <OrganizationNavigation />}
    </NavigationList>
  );
}

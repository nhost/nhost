import type { DashboardScope } from '@/features/ask-ai/utils/buildChatMessage';

interface Organization {
  id: string;
  slug: string;
  apps: { id: string; subdomain: string }[];
}

export interface ChatDestination {
  href: string;
  orgSlug?: string;
  appSubdomain?: string;
  scope: DashboardScope;
}

// Resolve current names from membership. The URL and slugs in a message
// are untrusted snapshots and may also predate a rename. Look a project up by
// its own ID, since it may have moved to another organization.
export function chatDestination(
  scope: DashboardScope | undefined,
  orgs: Organization[],
): ChatDestination | undefined {
  if (!scope) {
    return undefined;
  }
  const { organizationId, projectId } = scope;
  if (!organizationId && !projectId) {
    return { href: '/account', scope };
  }
  const org = orgs.find(({ id, apps }) =>
    projectId
      ? apps.some((project) => project.id === projectId)
      : id === organizationId,
  );
  if (!org) {
    return undefined;
  }
  const href = `/orgs/${encodeURIComponent(org.slug)}/projects`;
  const app = org.apps.find(({ id }) => id === projectId);
  if (!app) {
    return { href, orgSlug: org.slug, scope };
  }
  return {
    href: `${href}/${encodeURIComponent(app.subdomain)}`,
    orgSlug: org.slug,
    appSubdomain: app.subdomain,
    scope,
  };
}

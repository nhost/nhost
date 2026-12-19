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
// are untrusted snapshots and may also predate a rename.
export function chatDestination(
  scope: DashboardScope | undefined,
  orgs: Organization[],
): ChatDestination | undefined {
  if (!scope) {
    return undefined;
  }
  if (!scope.organizationId) {
    return scope.projectId ? undefined : { href: '/account', scope };
  }
  const org = orgs.find(({ id }) => id === scope.organizationId);
  if (!org) {
    return undefined;
  }
  const href = `/orgs/${encodeURIComponent(org.slug)}/projects`;
  if (!scope.projectId) {
    return { href, orgSlug: org.slug, scope };
  }
  const app = org.apps.find(({ id }) => id === scope.projectId);
  if (!app) {
    return undefined;
  }
  return {
    href: `${href}/${encodeURIComponent(app.subdomain)}`,
    orgSlug: org.slug,
    appSubdomain: app.subdomain,
    scope,
  };
}

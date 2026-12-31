import { chatDestination } from './chatDestination';

const orgs = [
  {
    id: 'org',
    slug: 'renamed',
    apps: [{ id: 'project', subdomain: 'new-name' }],
  },
];

it('uses membership and stable IDs, never the saved route', () => {
  const scope = {
    organizationId: 'org',
    organizationSlug: 'old',
    projectId: 'project',
    projectSubdomain: 'wrong',
  };
  expect(chatDestination(scope, orgs)?.href).toBe(
    '/orgs/renamed/projects/new-name',
  );
  expect(chatDestination({ organizationId: 'org' }, orgs)?.href).toBe(
    '/orgs/renamed/projects',
  );
  expect(chatDestination({}, orgs)?.href).toBe('/account');
});

it('follows a project that moved to another organization', () => {
  const scope = { organizationId: 'former', projectId: 'project' };
  const former = { id: 'former', slug: 'former', apps: [] };
  expect(chatDestination(scope, [former, ...orgs])).toMatchObject({
    href: '/orgs/renamed/projects/new-name',
    orgSlug: 'renamed',
  });
});

it('does not navigate on missing context, removed membership or an inaccessible project', () => {
  expect(chatDestination(undefined, orgs)).toBeUndefined();
  expect(chatDestination({ organizationId: 'removed' }, orgs)).toBeUndefined();
  expect(
    chatDestination({ organizationId: 'org', projectId: 'removed' }, orgs),
  ).toBeUndefined();
});

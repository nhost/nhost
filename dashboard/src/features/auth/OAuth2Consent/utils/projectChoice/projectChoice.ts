import { z } from 'zod';
import type { AuthorizationRequest } from '@/features/auth/OAuth2Consent/types/authorizationRequest';
import type {
  GetMcpAccessQuery,
  McpSessions_Insert_Input,
} from '@/generated/graphql';

export const projectChoiceSchema = z
  .object({
    // Empty until the user chooses.
    access: z
      .enum(['', 'all', 'selected'])
      .refine(Boolean, 'Choose which projects it can read.'),
    // By organization ID: all its projects, or the IDs of the selected ones.
    organizations: z.record(
      z.string(),
      z.union([z.literal('all'), z.array(z.string())]),
    ),
  })
  .refine(
    ({ access, organizations }) =>
      access !== 'selected' ||
      Object.values(organizations).some((projects) => projects.length > 0),
    {
      path: ['organizations'],
      message: 'Select at least one organization or project.',
    },
  );

export type ProjectChoice = z.infer<typeof projectChoiceSchema>;

const ROLE_SCOPE_PREFIX = 'graphql:role:';
const ROLES_WITHOUT_OTHER_PROJECTS = ['user_mcp', 'user_grafana', 'me'];

/**
 * The role `user_mcp` can be limited to projects. With another role, such as
 * `user`, the app could reach the other projects anyway.
 */
export function canChooseProjects(scopes: string[]) {
  const roles = scopes
    .filter((scope) => scope.startsWith(ROLE_SCOPE_PREFIX))
    .map((scope) => scope.slice(ROLE_SCOPE_PREFIX.length));

  return (
    roles.includes('user_mcp') &&
    roles.every((role) => ROLES_WITHOUT_OTHER_PROJECTS.includes(role))
  );
}

/** Returns the last choice of the user for the app, or an empty choice. */
export function getProjectChoice({
  organizations,
  mcpSessions: [saved],
}: GetMcpAccessQuery): ProjectChoice {
  if (!saved) {
    return { access: '', organizations: {} };
  }

  if (saved.allOrganizations) {
    return { access: 'all', organizations: {} };
  }

  const wholeOrganizations = saved.organizations.map(
    ({ organizationID }) => organizationID,
  );
  const projects = saved.apps.map(({ appID }) => appID);
  const choice: ProjectChoice['organizations'] = {};

  for (const { id, apps } of organizations) {
    const selected = apps
      .map((app) => app.id)
      .filter((appID) => projects.includes(appID));

    if (wholeOrganizations.includes(id)) {
      choice[id] = 'all';
    } else if (selected.length > 0) {
      choice[id] = selected;
    }
  }

  return { access: 'selected', organizations: choice };
}

/** The session of the app gets the ID of the request that the user approves. */
export function getMcpSession(
  { requestId: sessionID, clientId: clientID }: AuthorizationRequest,
  { access, organizations }: ProjectChoice,
): McpSessions_Insert_Input {
  if (access === 'all') {
    return { sessionID, clientID, allOrganizations: true };
  }

  const choices = Object.entries(organizations);
  const wholeOrganizations = choices
    .filter(([, projects]) => projects === 'all')
    .map(([organizationID]) => ({ organizationID }));
  const apps = choices
    .flatMap(([, projects]) => (projects === 'all' ? [] : projects))
    .map((appID) => ({ appID }));

  // The backend refuses an empty list.
  return {
    sessionID,
    clientID,
    allOrganizations: false,
    ...(wholeOrganizations.length > 0 && {
      organizations: { data: wholeOrganizations },
    }),
    ...(apps.length > 0 && { apps: { data: apps } }),
  };
}

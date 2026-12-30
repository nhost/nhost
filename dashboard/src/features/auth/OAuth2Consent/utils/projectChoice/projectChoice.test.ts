import type { GetMcpAccessQuery } from '@/generated/graphql';
import {
  canChooseProjects,
  getMcpSession,
  getProjectChoice,
  type ProjectChoice,
} from './projectChoice';

describe('canChooseProjects', () => {
  it.each([
    { scopes: ['openid', 'graphql:role:user_mcp'], expected: true },
    { scopes: ['openid', 'profile'], expected: false },
    { scopes: ['graphql:role:user_grafana'], expected: false },
    { scopes: ['graphql'], expected: false },
    { scopes: ['graphql:role:user_mcp', 'graphql:role:me'], expected: true },
    { scopes: ['graphql:role:user', 'graphql:role:user_mcp'], expected: false },
    {
      scopes: ['graphql:role:user_mcp', 'graphql:role:support'],
      expected: false,
    },
  ])('is $expected for $scopes', ({ scopes, expected }) => {
    expect(canChooseProjects(scopes)).toBe(expected);
  });
});

type SavedChoice = GetMcpAccessQuery['mcpSessions'][number];

// Only the IDs matter here.
const organizations = [
  { id: 'acme', name: '', apps: [{ id: 'website', name: '' }] },
  { id: 'empty', name: '', apps: [] },
];
const saved = (
  organizationIDs: string[],
  appIDs: string[],
  allOrganizations = false,
): SavedChoice => ({
  allOrganizations,
  organizations: organizationIDs.map((organizationID) => ({ organizationID })),
  apps: appIDs.map((appID) => ({ appID })),
});

describe('getProjectChoice', () => {
  it.each<{ name: string; saved: SavedChoice[]; expected: ProjectChoice }>([
    {
      name: 'nothing yet',
      saved: [],
      expected: { access: '', organizations: {} },
    },
    {
      name: 'all organizations',
      saved: [saved([], [], true)],
      expected: { access: 'all', organizations: {} },
    },
    {
      name: 'an organization without projects and a project',
      saved: [saved(['empty'], ['website'])],
      expected: {
        access: 'selected',
        organizations: { empty: 'all', acme: ['website'] },
      },
    },
    {
      name: 'an organization and a project that are gone',
      saved: [saved(['left'], ['deleted'])],
      expected: { access: 'selected', organizations: {} },
    },
  ])('returns $name', ({ saved: mcpSessions, expected }) => {
    expect(getProjectChoice({ organizations, mcpSessions })).toEqual(expected);
  });
});

describe('getMcpSession', () => {
  it.each<{ name: string; choice: ProjectChoice; expected: object }>([
    {
      name: 'all organizations, without what was selected before',
      choice: { access: 'all', organizations: { acme: ['website'] } },
      expected: { allOrganizations: true },
    },
    {
      name: 'only organizations',
      choice: { access: 'selected', organizations: { acme: 'all', empty: [] } },
      expected: {
        allOrganizations: false,
        organizations: { data: [{ organizationID: 'acme' }] },
      },
    },
    {
      name: 'only projects',
      choice: { access: 'selected', organizations: { acme: ['website'] } },
      expected: {
        allOrganizations: false,
        apps: { data: [{ appID: 'website' }] },
      },
    },
  ])('saves $name', ({ choice, expected }) => {
    const request = {
      requestId: 'request',
      clientId: 'claude',
      redirectUri: '',
      scopes: [],
    };

    expect(getMcpSession(request, choice)).toEqual({
      sessionID: 'request',
      clientID: 'claude',
      ...expected,
    });
  });
});

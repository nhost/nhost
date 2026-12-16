import { execFileSync } from 'node:child_process';
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join, resolve } from 'node:path';
import type { ICruiseResult } from 'dependency-cruiser';

const org = 'features/orgs';
const project = `${org}/projects`;
const pages = 'pages/orgs/[orgSlug]/projects';
const useProject = `${project}/hooks/useProject`;
const useCurrentOrg = `${project}/hooks/useCurrentOrg`;
const projectScope = `${org}/guards/ProjectScope`;
const regionPicker = `${project}/common/components/RegionPicker`;

type Import = [from: string, to: string];

// Cruise a small, isolated source tree with the real config and no baseline.
function cruise(imports: Import[]): ICruiseResult {
  const root = mkdtempSync(join(tmpdir(), 'dashboard-deps-'));
  try {
    writeFileSync(
      join(root, 'tsconfig.json'),
      JSON.stringify({ compilerOptions: { paths: { '@/*': ['./src/*'] } } }),
    );
    const files = new Map<string, string[]>();
    for (const [from, to] of imports) {
      if (!files.has(to)) {
        files.set(to, []);
      }
      const specifier = to.replace(/\/index$/, '');
      files.set(from, [...(files.get(from) ?? []), `import '@/${specifier}';`]);
    }
    for (const [path, lines] of files) {
      const file = join(root, 'src', `${path}.tsx`);
      mkdirSync(dirname(file), { recursive: true });
      writeFileSync(file, lines.join('\n'));
    }
    const output = execFileSync(
      resolve('node_modules/.bin/depcruise'),
      ['src', '--config', resolve('.dependency-cruiser.cjs'), '-T', 'json'],
      { cwd: root, encoding: 'utf8' },
    );
    return JSON.parse(output);
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
}

it('enforces organization and project feature boundaries', () => {
  const backups = `${project}/database/backups`;
  const backupHook = `${backups}/hooks/useIsPiTREnabled/index`;
  const pitrSettings = `${backups}/components/DatabasePiTRSettings`;
  const sharedToast = 'utils/executeWithToast/index';
  const projectToast = `${project}/common/utils/executeWithProjectToast/index`;
  const organizationToProject: Import[] = [
    [`${org}/utils/saveOrganization/index`, projectToast],
    [`${pages}/new`, `${regionPicker}/index`],
    [`${pages}/index`, `${projectScope}/index`],
    [`${pages}/new`, `${org}/components/TransferProject/index`],
    [`${org}/components/billing/Estimate`, `${useProject}/index`],
    [
      `${org}/project-list/Grid`,
      `${org}/hooks/useRemoteApplicationGQLClient/index`,
    ],
    [
      `${org}/hooks/useIsOrgAdmin/index`,
      `${org}/components/UpgradeBanner/index`,
    ],
    [`${useCurrentOrg}/index`, `${useProject}/index`],
    [`${pages}/new`, backupHook],
  ];
  const crossFeature: Import[] = [[`${project}/storage/Bucket`, backupHook]];
  const allowed: Import[] = [
    [`${pages}/new`, sharedToast],
    [`${project}/storage/Bucket`, projectToast],
    [projectToast, sharedToast],
    [
      `${backups}/hooks/useDatabasePiTRSettings/useDatabasePiTRSettings`,
      backupHook,
    ],
    [`${pages}/[appSubdomain]/database/settings`, `${pitrSettings}/index`],
    [
      `${pitrSettings}/DatabasePiTRSettings`,
      `${backups}/hooks/useUpdateDatabasePiTRConfig/index`,
    ],
    [`${pages}/new`, `${project}/hooks/useOrgs/index`],
    [`${pages}/index`, `${useCurrentOrg}/index`],
    [`${pages}/index`, `${org}/components/projects/ProjectsGrid/index`],
    [`${pages}/[appSubdomain]/index`, `${projectScope}/index`],
    [`${projectScope}/index`, `${useProject}/index`],
    [`${org}/components/TransferProject/index`, `${useProject}/index`],
    [`${project}/storage/Bucket`, `${useCurrentOrg}/index`],
    [`${project}/storage/Bucket`, `${org}/hooks/useIsOrgAdmin/index`],
    [
      `${org}/components/billing/Estimate`,
      `${project}/common/metrics/types/index`,
    ],
    [
      `${org}/hooks/useIsOrgAdmin/index`,
      `${project}/common/hooks/useIsPlatform/index`,
    ],
    [`${org}/project-list/Grid.test`, `${useProject}/index`],
    ['features/command-palette/Search', `${useProject}/index`],
  ];

  const imports = [...organizationToProject, ...crossFeature, ...allowed];
  const { modules, summary } = cruise(imports);
  const edges = modules.flatMap((module) =>
    module.dependencies.map((dep) => `${module.source} -> ${dep.resolved}`),
  );
  const expectedEdge = ([from, to]: Import) =>
    `src/${from}.tsx -> src/${to}.tsx`;
  expect(edges.sort()).toEqual(imports.map(expectedEdge).sort());
  expect(
    summary.violations
      .map(
        ({ from, to, rule }) =>
          `${rule.severity} ${rule.name}: ${from} -> ${to}`,
      )
      .sort(),
  ).toEqual(
    [
      ...organizationToProject.map(
        (edge) => `error organization-not-to-project: ${expectedEdge(edge)}`,
      ),
      ...crossFeature.map(
        (edge) => `error no-cross-feature: ${expectedEdge(edge)}`,
      ),
    ].sort(),
  );
});

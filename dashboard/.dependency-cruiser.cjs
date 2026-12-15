// Import rules for dashboard/src. The layers and their meaning are defined in
// the "Folder structure" section of .claude/docs/javascript-design-rules.md.
//
// Some code still lives where it was before the folder structure was defined.
// The TRANSITIONAL entries below give that code its target role, so the rules
// already apply as if it had moved. Each move PR deletes its entry here, its
// row from .claude/docs/dashboard-folder-migration.md, and regenerates the
// baseline.

const TEST = '(^src/tests/|\\.(test|spec)\\.tsx?$)';

const PROJECT = 'src/features/orgs/projects';
const ORG = 'src/features/orgs';

// Target role of code that has not moved yet.
const TRANSITIONAL = {
  pageLayout: [
    'src/components/layout/(AppLayout|StandaloneLayout|AuthFlowLayout|BaseLayout|DashboardNavigation)/',
    // UserAvatar and its constant move to components/common.
    'src/components/layout/AccountMenu/(?!(?:UserAvatar|constants)\\.)',
    // OrganizationPlanBadge moves to features/orgs/components.
    'src/components/layout/Header/(?!OrganizationPlanBadge)',
  ],
  ui: ['src/components/layout/SettingsCard/'],
  hooks: ['src/components/common/useMediaQuery/'],
  // Shared code in src/ that still lives in features/ or a page layout.
  shared: [
    'src/components/layout/AccountMenu/(UserAvatar|constants)\\.',
    `${PROJECT}/common/hooks/useIsPlatform/`,
    `${PROJECT}/common/components/InfoTooltip/`,
    `${PROJECT}/common/metrics/`,
  ],
  // App-wide integrations, not organization code. The existing shared-feature
  // rules still apply to them, including the ban on importing features.
  appIntegrations: [
    `${ORG}/guards/AuthGuard/`,
    `${ORG}/utils/execPromiseWithErrorToast/`,
  ],
  orgShared: [
    `${PROJECT}/hooks/(useOrgs|useCurrentOrg)/`,
    `${PROJECT}/common/utils/planDescriptions/`,
    'src/components/common/(SelectOrg|SelectOrgAndProject)/',
    'src/components/analytics/',
    'src/components/layout/Header/OrganizationPlanBadge',
  ],
  projectShared: [
    `${ORG}/guards/(ProjectGuard|ProjectScope|ProjectStateGate|ServiceVersionGate|SettingsGuard)/`,
    `${ORG}/hooks/useRemoteApplicationGQLClient/`,
    `${ORG}/hooks/(useDatabasePiTRSettings|useImportBackupSourceProjectList|usePiTRBaseBackups)/`,
    `${ORG}/hooks/(useIsPiTREnabled|useIsPiTREnabledLazy|useUpdateDatabasePiTRConfig)/`,
    `${ORG}/hooks/(useRestoreApplicationDatabase|useRestoreApplicationDatabasePiTR)/`,
    `${ORG}/components/common/TransferProjectDialog/`,
    `${ORG}/components/UpgradeBanner/`,
    'src/components/common/OpenTransferDialogButton/',
    'src/components/common/(PermissionsGrid|PermissionsGridLayout|PermissionSettingsSection|RoleActionSwitcher|ApplyLocalSettingsDialog)/',
  ],
  // Feature name: current folders that become that feature.
  features: {
    account: [
      'src/features/account/',
      'src/features/auth/',
      'src/components/auth/',
    ],
    billing: [`${ORG}/components/billing/`],
    members: [`${ORG}/components/members/`],
    'org-settings': [`${ORG}/components/general/`],
    'project-list': [`${ORG}/components/projects/`],
  },
  projectFeatures: {
    auth: [`${PROJECT}/(authentication|jwt|roles|permissions)/`],
    functions: [
      `${PROJECT}/serverless-functions/`,
      'src/features/serverless-functions/',
    ],
    run: [`${PROJECT}/(run|services)/`],
    graphql: [`${PROJECT}/(graphql|hasura|remote-schemas)/`],
    deployments: [`${PROJECT}/(deployments|git)/`],
    general: [`${PROJECT}/general/`, `${ORG}/components/TransferProject/`],
  },
};

const PROJECT_FEATURE_PATHS = Object.values(
  TRANSITIONAL.projectFeatures,
).flat();
const TRANSITIONAL_FEATURES = [
  ...Object.values(TRANSITIONAL.features),
  ...Object.values(TRANSITIONAL.projectFeatures),
];
const TRANSITIONAL_FEATURE_PATHS = TRANSITIONAL_FEATURES.flat();
const TRANSITIONAL_PATHS = [
  ...TRANSITIONAL.pageLayout,
  ...TRANSITIONAL.ui,
  ...TRANSITIONAL.orgShared,
  ...TRANSITIONAL.projectShared,
  ...TRANSITIONAL_FEATURE_PATHS,
];

const anchored = (paths) => paths.map((path) => `^${path}`);

// Use the same ownership in both directions: project code may import its
// parent's shared modules, but organization code cannot depend on a project.
const PROJECT_CODE = anchored([
  `${PROJECT}/`,
  ...TRANSITIONAL.projectShared,
  ...PROJECT_FEATURE_PATHS,
]);
const PAGE_LAYOUT = anchored(['src/page-layout/', ...TRANSITIONAL.pageLayout]);
const UI = anchored(['src/components/ui/', ...TRANSITIONAL.ui]);
const SHARED_FEATURE_CODE = anchored([
  `${ORG}/(components|guards|hooks|utils)/`,
  `${PROJECT}/(common|hooks)/`,
  ...TRANSITIONAL.orgShared,
  ...TRANSITIONAL.projectShared,
]);

// Every folder of a scope that is not that scope's shared code is a feature.
const SCOPES = [
  { base: 'src/features/', notFeature: '(?!orgs/)' },
  {
    base: `${ORG}/`,
    notFeature: '(?!(?:components|guards|hooks|utils|projects)/)',
  },
  { base: `${PROJECT}/`, notFeature: '(?!(?:common|hooks)/)' },
];
const FEATURE_FOLDERS = SCOPES.map(
  ({ base, notFeature }) => `^${base}${notFeature}[^/]+/`,
);
const FEATURES = [...FEATURE_FOLDERS, ...anchored(TRANSITIONAL_FEATURE_PATHS)];

const SHARED_SRC =
  '^src/(lib|utils|hooks|components|providers|types|constants|data|gql)/';

// Packages the rules below restrict. The graph includes these from
// node_modules and no other package.
// yup and its react-hook-form resolver.
const YUP = '^node_modules/(yup|@hookform/resolvers/yup)/';
const TOAST_LIBRARY = '^node_modules/react-hot-toast/';
const CLASS_NAME_LIBRARIES = '^node_modules/(clsx|tailwind-merge)/';

module.exports = {
  forbidden: [
    {
      name: 'shared-not-to-higher-layers',
      comment:
        'Shared code in src/ knows nothing about the product: it must not import features, page layouts or pages.',
      severity: 'error',
      from: {
        path: [SHARED_SRC, ...anchored(TRANSITIONAL.shared)],
        pathNot: [TEST, ...anchored(TRANSITIONAL_PATHS)],
      },
      to: {
        path: [
          '^src/(features|page-layout|pages)/',
          ...anchored(
            TRANSITIONAL_PATHS.filter(
              (path) => !TRANSITIONAL.ui.includes(path),
            ),
          ),
        ],
        pathNot: anchored(TRANSITIONAL.shared),
      },
    },
    {
      name: 'ui-lowest-layer',
      comment:
        'components/ui is the lowest UI layer: from src/ it imports only lib/, hooks/, utils/ and constants/, which know nothing about the product and never import components.',
      severity: 'error',
      from: { path: UI, pathNot: TEST },
      to: {
        path: '^src/',
        pathNot: [
          ...UI,
          '^src/(lib|hooks|utils|constants)/',
          ...anchored(TRANSITIONAL.hooks),
        ],
      },
    },
    {
      name: 'shared-feature-code-not-to-features',
      comment:
        'Shared organization and project code must not import a feature, a page layout or a page.',
      severity: 'error',
      from: {
        path: SHARED_FEATURE_CODE,
        pathNot: [
          TEST,
          ...anchored(TRANSITIONAL_FEATURE_PATHS),
          ...anchored(TRANSITIONAL.shared),
        ],
      },
      to: { path: [...FEATURES, ...PAGE_LAYOUT] },
    },
    {
      name: 'organization-not-to-project',
      comment:
        'Organization pages, features and shared code must not import project code. Put code needed by both scopes in organization shared code.',
      severity: 'error',
      from: {
        path: [
          '^src/pages/orgs/',
          `^${ORG}/(?!projects/)`,
          ...anchored(TRANSITIONAL.orgShared),
        ],
        pathNot: [
          TEST,
          '^src/pages/orgs/\\[orgSlug\\]/projects/\\[appSubdomain\\]/',
          ...anchored(TRANSITIONAL.projectShared),
          ...anchored(TRANSITIONAL.appIntegrations),
          ...anchored(PROJECT_FEATURE_PATHS),
        ],
      },
      to: {
        path: PROJECT_CODE,
        pathNot: anchored([...TRANSITIONAL.orgShared, ...TRANSITIONAL.shared]),
      },
    },
    ...featureRules(),
    {
      name: 'page-layout-only-from-pages',
      comment: 'Only pages use page layouts.',
      severity: 'error',
      from: { pathNot: ['^src/pages/', ...PAGE_LAYOUT, TEST] },
      to: { path: PAGE_LAYOUT },
    },
    {
      name: 'not-to-pages',
      comment: 'Pages are routes; only tests import them.',
      severity: 'error',
      from: { pathNot: ['^src/pages/', TEST] },
      to: { path: '^src/pages/' },
    },
    {
      name: 'not-to-test',
      comment: 'Production code must not import test code.',
      severity: 'error',
      from: { pathNot: TEST },
      to: { path: TEST },
    },
    {
      name: 'no-yup',
      comment:
        'Validate with zod. yup is being removed: the files in the known violations move to zod over time, and new code must not add yup.',
      severity: 'error',
      from: {},
      to: { path: YUP },
    },
    {
      name: 'toasts-through-helpers',
      comment:
        "Show a request with execPromiseWithErrorToast and any other toast with the helpers in src/utils/toast. Only those helpers, the app's <Toaster> and tests import react-hot-toast.",
      severity: 'error',
      from: {
        pathNot: [
          '^src/utils/toast/',
          '^src/features/orgs/utils/execPromiseWithErrorToast/',
          '^src/pages/_app\\.tsx$',
          TEST,
        ],
      },
      to: { path: TOAST_LIBRARY },
    },
    {
      name: 'class-names-through-cn',
      comment:
        "Combine class names with cn() from src/lib/utils, which merges conflicting Tailwind classes, so a caller's className overrides the defaults. Only cn imports clsx and tailwind-merge.",
      severity: 'error',
      from: { pathNot: '^src/lib/utils\\.ts$' },
      to: { path: CLASS_NAME_LIBRARIES },
    },
  ],
  options: {
    doNotFollow: { path: 'node_modules' },
    exclude: { path: '(__generated__|hasura-api/generated)/' },
    includeOnly: ['^src/', YUP, TOAST_LIBRARY, CLASS_NAME_LIBRARIES],
    // Keep package paths as node_modules/<package>/. Followed, pnpm's symlinks
    // resolve into its store, whose folder names differ between installs and
    // in the Nix check, so the known violations wouldn't match there.
    preserveSymlinks: true,
    tsPreCompilationDeps: true,
    tsConfig: { fileName: 'tsconfig.json' },
    enhancedResolveOptions: {
      exportsFields: ['exports'],
      conditionNames: ['import', 'require', 'node', 'default', 'types'],
      extensions: ['.ts', '.tsx', '.js', '.jsx', '.d.ts'],
      mainFields: ['module', 'main', 'types', 'typings'],
    },
  },
};

// A feature imports only itself and shared code. Features in their own folder
// get one rule per scope; each transitional feature gets its own rule, because
// it spans several folders that count as one feature.
function featureRules() {
  const comment =
    'A feature imports only itself and shared code. Move code two features need to the shared code of the lowest scope that contains both.';
  const generic = SCOPES.map(({ base, notFeature }) => ({
    name: 'no-cross-feature',
    comment,
    severity: 'error',
    from: {
      path: `^${base}${notFeature}([^/]+)/`,
      pathNot: [TEST, ...anchored(TRANSITIONAL_FEATURE_PATHS)],
    },
    to: { path: FEATURES, pathNot: `^${base}$1/` },
  }));
  const transitional = TRANSITIONAL_FEATURES.map((paths) => ({
    name: 'no-cross-feature',
    comment,
    severity: 'error',
    from: { path: anchored(paths), pathNot: TEST },
    to: { path: FEATURES, pathNot: anchored(paths) },
  }));
  return [...generic, ...transitional];
}

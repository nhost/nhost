# Dashboard folder migration

Parts of `dashboard/src` don't match the structure in the "Folder structure" section of `javascript-design-rules.md` yet. Each row goes away when its move lands, together with its `TRANSITIONAL` entry in `dashboard/.dependency-cruiser.cjs` if it has one; until then, add new code to the current location, not the target.

| Target | Current location |
|---|---|
| `page-layout/` | `components/layout/{AppLayout,StandaloneLayout,AuthFlowLayout,BaseLayout,Header,AccountMenu,DashboardNavigation}` |
| `components/ui/v3/settings-card.tsx` | `components/layout/SettingsCard` |
| `components/common/` | `components/presentational/` |
| `hooks/useMediaQuery` | `components/common/useMediaQuery` |
| `providers/Dialog` | `components/common/DialogProvider` |
| The features that use them | Product components in `components/common/` (`SelectOrg`, `SelectOrgAndProject`, `PermissionsGrid`, `PermissionsGridLayout`, `PermissionSettingsSection`, `RoleActionSwitcher`, `ApplyLocalSettingsDialog`), `components/analytics/`, `components/auth/` |
| `features/account/{sign-in,sign-up}` | `features/auth/` |
| `features/orgs/{billing,members,settings,project-list}` | `features/orgs/components/{billing,members,general,projects}` |
| `features/orgs/projects/auth` | `features/orgs/projects/{authentication,jwt,roles,permissions}` |
| `features/orgs/projects/functions` | `features/orgs/projects/serverless-functions`, `features/serverless-functions` |
| `features/orgs/projects/run` | `features/orgs/projects/{run,services}` |
| `features/orgs/projects/graphql` | `features/orgs/projects/{graphql,hasura,remote-schemas}` |
| `features/orgs/projects/deployments` | `features/orgs/projects/{deployments,git}` |
| `features/orgs/projects/environment-variables` | `features/orgs/projects/environmentVariables` |
| `features/orgs/projects/general` | `features/orgs/components/TransferProject` |
| `features/orgs/components` | `components/layout/Header/OrganizationPlanBadge` |
| `providers/Elevation` | `components/common/ElevateSessionDialog` |
| The `getLayout` of `pages/account` | `features/account/settings/components/AccountSettingsLayout` |
| `page-layout/SupportLayout` | `getSupportLayout` and `getSupportHubLayout` (with `SupportArea` and `SupportHubLayout`) in `features/support/components/SupportArea.tsx`; `SupportError` and `SupportBreadcrumb` get their own folders in `features/support/components` |
| `components/common/UserAvatar` | `components/layout/AccountMenu/{UserAvatar.tsx,constants.ts}` |
| `hooks/useIsPlatform` | `features/orgs/projects/common/hooks/useIsPlatform` |
| `features/orgs/hooks/{useOrgs,useCurrentOrg}` | `features/orgs/projects/hooks/{useOrgs,useCurrentOrg}` |
| `features/orgs/utils/planDescriptions` | `features/orgs/projects/common/utils/planDescriptions` |
| `components/common/InfoTooltip` | `features/orgs/projects/common/components/InfoTooltip` |
| Shared chart components, hooks, types and utilities in `src/` | `features/orgs/projects/common/metrics/` |
| `features/orgs/projects/common/guards/` | `features/orgs/guards/{ProjectGuard,ProjectScope,ProjectStateGate,ServiceVersionGate,SettingsGuard}` |
| `features/orgs/projects/hooks/` | `features/orgs/hooks/useRemoteApplicationGQLClient` |
| Project database hooks | `features/orgs/hooks/{useDatabasePiTRSettings,useImportBackupSourceProjectList,useIsPiTREnabled,useIsPiTREnabledLazy,usePiTRBaseBackups,useRestoreApplicationDatabase,useRestoreApplicationDatabasePiTR,useUpdateDatabasePiTRConfig}` |
| `features/orgs/projects/common/components/` | `features/orgs/components/common/TransferProjectDialog`, `features/orgs/components/UpgradeBanner`, `components/common/OpenTransferDialogButton` |
| App-wide authentication and error handling | `features/orgs/guards/AuthGuard`, `features/orgs/utils/execPromiseWithErrorToast` |

`AuthGuard` checks local project health before it shows the dashboard. The error toast can show project details and handle metadata conflicts. These two app-wide integrations sit under `features/orgs/` but do not belong to the organization scope. They still cannot import features.

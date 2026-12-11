export type AccountSettingsTab =
  | 'general'
  | 'authentication'
  | 'sessions'
  | 'personal-access-tokens';

export const ACCOUNT_SETTINGS_DEFAULT_TAB: AccountSettingsTab = 'general';

export const ACCOUNT_SETTINGS_TABS: Record<
  AccountSettingsTab,
  { title: string }
> = {
  general: { title: 'Account settings' },
  authentication: { title: 'Authentication' },
  sessions: { title: 'Sessions' },
  'personal-access-tokens': { title: 'Personal access tokens' },
};

export type AuthenticationSection =
  | 'password'
  | 'multi-factor-authentication'
  | 'passkeys'
  | 'connected-accounts';

export function getAccountSettingsHref(
  tab: AccountSettingsTab,
  section?: AuthenticationSection,
) {
  return `/account?tab=${tab}${section ? `#${section}` : ''}`;
}

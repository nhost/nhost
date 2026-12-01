import type { User } from '@nhost/nhost-js/auth';

// `[auth.totp] issuer` in nhost/nhost.toml, which auth puts in its QR code. A
// test keeps the two equal, so the app and the QR code add the same entry.
export const TOTP_ISSUER = 'Nhost + React Native';

/**
 * The account as auth names it in its QR code: by email, else display name,
 * else id.
 */
export const totpAccount = (
  user: Pick<User, 'email' | 'displayName' | 'id'>,
): string => user.email || user.displayName || user.id;

/**
 * The entry an authenticator app lists for the account, which the screens name
 * wherever they ask for a code: with two accounts on one device, a code from
 * the other's entry is the likeliest reason one is refused.
 */
export const totpEntry = (account: string): string =>
  `${TOTP_ISSUER}: ${account}`;

/**
 * The `otpauth://` link auth's QR code holds, for an authenticator app on this
 * device. Auth does not send it, so it is built the way auth builds it.
 */
export function totpUri(secret: string, user: User): string {
  const account = totpAccount(user);
  const label = `${encodeURIComponent(TOTP_ISSUER)}:${encodeURIComponent(account)}`;
  const query = [
    `secret=${encodeURIComponent(secret)}`,
    `issuer=${encodeURIComponent(TOTP_ISSUER)}`,
    'algorithm=SHA1',
    'digits=6',
    'period=30',
  ].join('&');
  return `otpauth://totp/${label}?${query}`;
}

/** The key in groups of four, the way authenticator apps show one. */
export const groupedKey = (secret: string): string =>
  secret.match(/.{1,4}/g)?.join(' ') ?? '';

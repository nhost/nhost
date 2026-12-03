export const ENTER_EMAIL = 'Enter your email address.';

export const INVALID_EMAIL = 'Enter a valid email address.';

/**
 * Whether `value` has the shape of an email address: something, an @, then
 * something, with no spaces. Auth checks the full format; this catches what a
 * person mistypes before a request goes out.
 */
export const looksLikeEmail = (value: string): boolean =>
  /^[^\s@]+@[^\s@]+$/.test(value);

/** What is wrong with a typed address, or nothing when it can be sent. */
export function emailProblem(value: string): string | undefined {
  const address = value.trim();
  if (!address) {
    return ENTER_EMAIL;
  }
  return looksLikeEmail(address) ? undefined : INVALID_EMAIL;
}

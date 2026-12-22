/**
 * Returns the message of a caught error, or of any other thrown object with a
 * string `message`, or the fallback. TypeScript types a caught value as
 * `unknown`, as anything can be thrown.
 */
export default function getCaughtErrorMessage(
  error: unknown,
  fallback: string,
): string {
  if (
    typeof error === 'object' &&
    error !== null &&
    'message' in error &&
    typeof error.message === 'string' &&
    error.message
  ) {
    return error.message;
  }

  return fallback;
}

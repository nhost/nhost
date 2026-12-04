import { FetchError } from '@nhost/nhost-js/fetch';
import {
  errorMessage,
  NETWORK_ERROR,
  RETRY_IN,
  UNREADABLE_ANSWER,
} from '@/lib/nhost/errors';

const failed = (status: number, body: unknown = '') =>
  new FetchError(body, status, new Headers());

describe('errorMessage', () => {
  it("passes auth's own message through", () => {
    expect(
      errorMessage(
        failed(401, {
          error: 'invalid-email-password',
          message: 'Incorrect email or password',
        }),
      ),
    ).toBe('Incorrect email or password');
  });

  // The SDK parses an error's body as JSON, so a proxy's plain-text or HTML
  // page, while auth restarts or is down, throws a parse error instead.
  it('says the answer could not be read, not the parse error', () => {
    let parseError: unknown;
    try {
      JSON.parse('404 page not found');
    } catch (err) {
      parseError = err;
    }

    expect(errorMessage(parseError)).toBe(UNREADABLE_ANSWER);
  });

  // React Native's fetch throws when there is no answer at all: Expo's with
  // the platform's own error, which on Android names a Java exception.
  it('says the request did not reach the server when there is no answer', () => {
    expect(
      errorMessage(
        new Error(
          'fetch failed: java.net.UnknownHostException: Unable to resolve host "local.auth.local.nhost.run"',
        ),
      ),
    ).toBe(NETWORK_ERROR);
    expect(errorMessage(new TypeError('Network request failed'))).toBe(
      NETWORK_ERROR,
    );
    // Anything else keeps its own words.
    expect(errorMessage(new Error('Could not read the file'))).toBe(
      'Could not read the file',
    );
  });

  // Auth's request validation answers `{ msg }`, which the SDK reads as "An
  // unexpected error occurred".
  it('says the address is not valid when auth refuses its format', () => {
    expect(
      errorMessage(
        failed(400, { msg: 'email: failed to pass regex validation' }),
      ),
    ).toBe('Enter a valid email address.');
  });

  it('says how long to wait when rate-limited', () => {
    expect(errorMessage(failed(429))).toBe(
      'Too many attempts. Try again in a minute.',
    );
    expect(errorMessage(failed(429), RETRY_IN.signIn)).toBe(
      'Too many attempts. Try again in 5 minutes.',
    );
    expect(errorMessage(failed(429), RETRY_IN.email)).toBe(
      'Too many attempts. Try again in an hour.',
    );
  });
});

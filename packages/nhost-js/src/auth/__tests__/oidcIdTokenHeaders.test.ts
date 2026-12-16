import { afterEach, expect, jest, test } from '@jest/globals';
import { createAPIClient } from '../client';

const AUTH_URL = 'https://auth.example.com';
const CONTENT_TYPE = 'application/json; charset=utf-8';
const TRACE_ID = 'oidc-request';
const headerRecord = { 'Content-Type': CONTENT_TYPE, 'X-Trace-Id': TRACE_ID };

afterEach(() => {
  jest.restoreAllMocks();
});

test.each<[string, HeadersInit]>([
  ['a header object', headerRecord],
  ['a Headers instance', new Headers(headerRecord)],
  ['header pairs', Object.entries(headerRecord)],
])(
  'native OIDC preserves custom headers supplied as %s',
  async (_, headers) => {
    const fetch = jest
      .spyOn(globalThis, 'fetch')
      .mockResolvedValueOnce(Response.json({ session: null }))
      .mockResolvedValueOnce(Response.json({ session: null }));
    const auth = createAPIClient(AUTH_URL);
    const body = { idToken: 'test-token', nonce: 'app-nonce' };

    await auth.signInOidcIdToken('dex', body, { headers });
    await auth.signUpOidcIdToken('dex', body, { headers });

    expect(fetch).toHaveBeenCalledTimes(2);
    const requests = fetch.mock.calls.map((args) => new Request(...args));
    expect(requests.map((request) => request.url)).toEqual([
      `${AUTH_URL}/signin/oidc/dex/idtoken`,
      `${AUTH_URL}/signup/oidc/dex/idtoken`,
    ]);
    for (const request of requests) {
      expect(request.headers.get('x-trace-id')).toBe(TRACE_ID);
      expect(request.headers.get('content-type')).toBe(CONTENT_TYPE);
      expect(await request.json()).toEqual(body);
    }
  },
);

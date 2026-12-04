import { afterEach, expect, jest, test } from '@jest/globals';
import { createAPIClient } from '../client';

const AUTH_URL = 'https://auth.example.com';
const PROVIDER_URL = 'https://idp.example.com/authorize';
const AUTHORIZATION = 'Bearer fixture-token';
const CHALLENGE = 'E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM';
const VERIFIER = 'dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk';

afterEach(() => {
  jest.restoreAllMocks();
});

test.each<[string, HeadersInit]>([
  ['a header object', { Authorization: AUTHORIZATION }],
  ['a Headers instance', new Headers({ Authorization: AUTHORIZATION })],
  ['header pairs', [['Authorization', AUTHORIZATION]]],
])(
  'OIDC linking preserves authorization supplied as %s',
  async (_, headers) => {
    const fetch = jest
      .spyOn(globalThis, 'fetch')
      .mockResolvedValueOnce(Response.json({ redirectUrl: PROVIDER_URL }))
      .mockResolvedValueOnce(Response.json('OK'));

    const client = createAPIClient(AUTH_URL);
    const startBody = { codeChallenge: CHALLENGE, state: 'link-state' };
    const result = await client.linkOidc('dex', startBody, { headers });

    const completionBody = { code: 'link-code', codeVerifier: VERIFIER };
    const completed = await client.completeLinkOidc('dex', completionBody, {
      headers,
    });

    expect(fetch).toHaveBeenCalledTimes(2);
    const start = new Request(...fetch.mock.calls[0]);
    const complete = new Request(...fetch.mock.calls[1]);
    expect(start.url).toBe(`${AUTH_URL}/link/oidc/dex`);
    expect(complete.url).toBe(`${AUTH_URL}/link/oidc/dex/complete`);
    for (const request of [start, complete]) {
      expect(request.method).toBe('POST');
      expect(request.credentials).toBe('same-origin');
      expect(request.headers.get('authorization')).toBe(AUTHORIZATION);
      expect(request.headers.get('content-type')).toBe('application/json');
    }
    expect(await start.json()).toEqual(startBody);
    expect(await complete.json()).toEqual(completionBody);
    expect(result.body.redirectUrl).toBe(PROVIDER_URL);
    expect(completed.body).toBe('OK');
  },
);

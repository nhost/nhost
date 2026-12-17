import { StatusCodes } from 'http-status-codes';
import * as jose from 'jose';
import { Client } from 'pg';
import { request, resetEnvironment } from '../../server';
import { ENV } from '../../src/env';
import { isValidAccessToken } from '../../utils';

describe('token', () => {
  let client: Client;

  beforeAll(async () => {
    await resetEnvironment();
    client = new Client({
      connectionString: ENV.HASURA_GRAPHQL_DATABASE_URL,
    });
    await client.connect();
  });

  afterAll(async () => {
    await client.end();
  });

  beforeEach(async () => {
    await client.query(`DELETE FROM auth.users;`);
  });

  it('should should sign in and get access token with standard claims', async () => {
    // set env vars
    await request.post('/change-env').send({
      AUTH_DISABLE_NEW_USERS: false,
      AUTH_ANONYMOUS_USERS_ENABLED: true,
    });

    const { body } = await request
      .post('/signin/anonymous')
      .send()
      .expect(StatusCodes.OK);

    const { accessToken, accessTokenExpiresIn, refreshToken } = body.session;
    const { mfa } = body;

    expect(await isValidAccessToken(accessToken)).toBe(true);
    expect(typeof accessTokenExpiresIn).toBe('number');
    expect(typeof refreshToken).toBe('string');
    expect(mfa).toBe(undefined);
  });

  it('should keep sid and session metadata and issue a new jti on refresh', async () => {
    await request.post('/change-env').send({
      AUTH_DISABLE_NEW_USERS: false,
      AUTH_ANONYMOUS_USERS_ENABLED: true,
    });

    const ip = '192.0.2.10';
    const userAgent = 'auth-session-test/1.0';
    const { body } = await request
      .post('/signin/anonymous')
      .set('X-Forwarded-For', ip)
      .set('User-Agent', userAgent)
      .send()
      .expect(StatusCodes.OK);

    const sessionQuery =
      'SELECT type, metadata FROM auth.refresh_tokens WHERE id = $1;';
    const sessionID = body.session.refreshTokenId;
    const initial = await client.query(sessionQuery, [sessionID]);
    expect(initial.rows).toEqual([
      { type: 'regular', metadata: { session: { ip, userAgent } } },
    ]);

    const { body: refreshed } = await request
      .post('/token')
      .set('X-Forwarded-For', '198.51.100.20')
      .set('User-Agent', 'auth-session-test/2.0')
      .send({ refreshToken: body.session.refreshToken })
      .expect(StatusCodes.OK);

    const afterRefresh = await client.query(sessionQuery, [sessionID]);
    expect(afterRefresh.rows).toEqual(initial.rows);

    const initialClaims = jose.decodeJwt(body.session.accessToken);
    const refreshedClaims = jose.decodeJwt(refreshed.accessToken);
    expect(refreshedClaims.sid).toBe(body.session.refreshTokenId);
    expect(refreshedClaims.sid).toBe(initialClaims.sid);
    expect(refreshedClaims.jti).not.toBe(initialClaims.jti);
  });
});

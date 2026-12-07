import { StatusCodes } from 'http-status-codes';
import { authenticator } from 'otplib';
import { Client } from 'pg';
import type { Response } from 'supertest';
import { v4 as uuidv4 } from 'uuid';

import { request } from '../../server';
import { ENV } from '../../src/env';
import type { SignInResponse } from '../../src/types';

interface ErrorBody {
  status: number;
  message: string;
  error: string;
}

interface TotpUser {
  id: string;
  email: string;
  password: string;
  secret: string;
}

const INVALID_TOTP: ErrorBody = {
  status: StatusCodes.UNAUTHORIZED,
  message: 'Invalid TOTP code',
  error: 'invalid-totp',
};

const INVALID_TICKET: ErrorBody = {
  status: StatusCodes.UNAUTHORIZED,
  message: 'Invalid ticket',
  error: 'invalid-ticket',
};

const TOO_MANY_TOTP_ATTEMPTS: ErrorBody = {
  status: StatusCodes.TOO_MANY_REQUESTS,
  message: 'Too many TOTP attempts. Please try again later.',
  error: 'otp-too-many-attempts',
};

const CONCEALED_ERROR: ErrorBody = {
  status: StatusCodes.BAD_REQUEST,
  message: 'The request payload is incorrect',
  error: 'invalid-request',
};

const TOTP_ATTEMPT_LIMIT = 5;
const TOTP_STEP_MS = 30_000;
// Auth accepts one step either side of the current one. Excluding a wider range
// keeps a wrong code wrong despite request latency or a step boundary.
const WRONG_TOTP_MARGIN_STEPS = 3;
const REQUEST_TIMEOUT_MS = 10_000;
const TEST_TIMEOUT_MS = 60_000;

// Seconds before the database's current time: outside and inside the
// five-minute window, each with a minute of margin for test latency.
const EXPIRED_AGE_SECONDS = 360;
const LIVE_AGE_SECONDS = 240;

const wrongTotp = (secret: string): string => {
  const now = Date.now();
  const nearby = new Set<string>();
  for (
    let step = -WRONG_TOTP_MARGIN_STEPS;
    step <= WRONG_TOTP_MARGIN_STEPS;
    step++
  ) {
    nearby.add(
      authenticator
        .clone({ epoch: now + step * TOTP_STEP_MS })
        .generate(secret),
    );
  }

  for (let candidate = 0; candidate <= nearby.size; candidate++) {
    const code = candidate.toString().padStart(6, '0');
    if (!nearby.has(code)) {
      return code;
    }
  }

  throw new Error('no wrong TOTP code available');
};

const verifyTotp = (ticket: string, otp: string) =>
  request
    .post('/signin/mfa/totp')
    .timeout(REQUEST_TIMEOUT_MS)
    .send({ ticket, otp });

const expectErrorResponse = (response: Response, expected: ErrorBody) => {
  expect({ status: response.status, body: response.body }).toEqual({
    status: expected.status,
    body: expected,
  });
};

const expectTotpError = async (
  ticket: string,
  otp: string,
  expected: ErrorBody,
) => {
  expectErrorResponse(await verifyTotp(ticket, otp), expected);
};

const expectTotpSession = async (user: TotpUser, ticket: string) => {
  const response = await verifyTotp(
    ticket,
    authenticator.generate(user.secret),
  ).expect(StatusCodes.OK);
  const body: SignInResponse = response.body;

  expect(body.session?.user?.id).toBe(user.id);
};

const getTicket = async ({ email, password }: TotpUser): Promise<string> => {
  const { body }: { body: SignInResponse } = await request
    .post('/signin/email-password')
    .send({ email, password })
    .expect(StatusCodes.OK);

  const ticket = body.mfa?.ticket;
  if (!ticket) {
    throw new Error('mfa ticket is not set');
  }

  return ticket;
};

const createTotpUser = async (): Promise<TotpUser> => {
  const email = `totp-cap-${uuidv4()}@example.com`;
  const password = uuidv4();

  await request
    .post('/signup/email-password')
    .send({ email, password })
    .expect(StatusCodes.OK);

  const { body }: { body: SignInResponse } = await request
    .post('/signin/email-password')
    .send({ email, password })
    .expect(StatusCodes.OK);

  const id = body.session?.user?.id;
  const accessToken = body.session?.accessToken;
  if (!id || !accessToken) {
    throw new Error('session is not set');
  }

  const {
    body: { totpSecret },
  } = await request
    .get('/mfa/totp/generate')
    .set('Authorization', `Bearer ${accessToken}`)
    .expect(StatusCodes.OK);

  await request
    .post('/user/mfa')
    .set('Authorization', `Bearer ${accessToken}`)
    .send({
      code: authenticator.generate(totpSecret),
      activeMfaType: 'totp',
    })
    .expect(StatusCodes.OK);

  return { id, email, password, secret: totpSecret };
};

describe('mfa totp', () => {
  let client: Client;

  beforeAll(async () => {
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

    await request.post('/change-env').send({
      AUTH_DISABLE_SIGNUP: false,
    });
  });

  it('should generate a secret, enable mfa and sign in with mfa', async () => {
    await request.post('/change-env').send({
      AUTH_TOTP_ENABLED: true,
      AUTH_DISABLE_NEW_USERS: false,
      AUTH_EMAIL_SIGNIN_EMAIL_VERIFIED_REQUIRED: false,
    });

    const email = 'asdasd@asdasd.com';
    const password = '123123123';

    let accessToken = '';

    await request
      .post('/signup/email-password')
      .send({ email, password })
      .expect(StatusCodes.OK);

    const { body }: { body: SignInResponse } = await request
      .post('/signin/email-password')
      .send({ email, password })
      .expect(StatusCodes.OK);

    expect(body.session).toBeTruthy();

    if (!body.session) {
      throw new Error('session is not set');
    }

    accessToken = body.session.accessToken;

    // generate
    const {
      body: { totpSecret },
    } = await request
      .get('/mfa/totp/generate')
      .set('Authorization', `Bearer ${accessToken}`)
      .expect(StatusCodes.OK);

    // enable totp mfa
    await request
      .post('/user/mfa')
      .set('Authorization', `Bearer ${accessToken}`)
      .send({
        code: authenticator.generate(totpSecret),
        activeMfaType: 'totp',
      })
      .expect(StatusCodes.OK);

    // TODO: log out

    const { body: signInBody }: { body: SignInResponse } = await request
      .post('/signin/email-password')
      .send({ email, password })
      .expect(StatusCodes.OK);

    const ticket = signInBody.mfa?.ticket;
    const otp = authenticator.generate(totpSecret);

    // a wrong code must not consume the ticket
    const { body: wrongOtpBody } = await request
      .post('/signin/mfa/totp')
      .send({ ticket, otp: wrongTotp(totpSecret) })
      .expect(StatusCodes.UNAUTHORIZED);

    expect(wrongOtpBody.error).toBe('invalid-totp');

    const { body: mfaTotpBody }: { body: SignInResponse } = await request
      .post('/signin/mfa/totp')
      .send({ ticket, otp })
      .expect(StatusCodes.OK);

    expect(mfaTotpBody.session).toBeTruthy();

    if (!mfaTotpBody.session) {
      throw new Error('session is not set');
    }

    // the ticket is single-use once the code is accepted
    const { body: reusedTicketBody } = await request
      .post('/signin/mfa/totp')
      .send({ ticket, otp })
      .expect(StatusCodes.UNAUTHORIZED);

    expect(reusedTicketBody.error).toBe('invalid-ticket');

    accessToken = mfaTotpBody.session.accessToken;

    // must be correct activeMfaType
    await request
      .post('/user/mfa')
      .set('Authorization', `Bearer ${accessToken}`)
      .send({
        code: authenticator.generate(totpSecret),
        activeMfaType: 'incorrect',
      })
      .expect(StatusCodes.BAD_REQUEST);

    // Disable MFA for user
    await request
      .post('/user/mfa')
      .set('Authorization', `Bearer ${accessToken}`)
      .send({
        code: authenticator.generate(totpSecret),
        activeMfaType: '',
      })
      .expect(StatusCodes.OK);

    // TODO: validate tokens

    const { body: signInBodyThird }: { body: SignInResponse } = await request
      .post('/signin/email-password')
      .send({ email, password })
      .expect(StatusCodes.OK);

    expect(signInBodyThird.mfa).toBe(undefined);
  });

  it('shoud not be possible to generate MFA code when anonymous', async () => {
    await request.post('/change-env').send({
      AUTH_TOTP_ENABLED: true,
      AUTH_DISABLE_NEW_USERS: false,
      AUTH_ANONYMOUS_USERS_ENABLED: true,
    });

    const { body }: { body: SignInResponse } = await request
      .post('/signin/anonymous')
      .expect(StatusCodes.OK);

    if (!body.session) {
      throw new Error('session is not set');
    }

    await request
      .get('/mfa/totp/generate')
      .set('Authorization', `Bearer ${body.session.accessToken}`)
      .expect(StatusCodes.FORBIDDEN);
  });

  it('shoud not be possible to enable MFA when anonymous', async () => {
    await request.post('/change-env').send({
      AUTH_TOTP_ENABLED: true,
      AUTH_DISABLE_NEW_USERS: false,
      AUTH_ANONYMOUS_USERS_ENABLED: true,
    });

    const { body }: { body: SignInResponse } = await request
      .post('/signin/anonymous')
      .expect(StatusCodes.OK);

    if (!body.session) {
      throw new Error('session is not set');
    }

    await request
      .post('/user/mfa')
      .set('Authorization', `Bearer ${body.session.accessToken}`)
      .send({
        code: authenticator.generate('anything'),
        activeMfaType: 'totp',
      })
      .expect(StatusCodes.FORBIDDEN);
  });

  // Expected errors are compared as full bodies: the optional IP rate limiter,
  // which is off in the development stack, answers 429 without a body.
  describe('sign-in attempt cap', () => {
    const attemptsOf = async (userId: string): Promise<string[] | null> => {
      const { rows } = await client.query<{ attempts: string[] }>(
        `SELECT attempted_at::text[] AS attempts
         FROM auth.totp_sign_in_attempts
         WHERE user_id = $1`,
        [userId],
      );

      return rows[0]?.attempts ?? null;
    };

    const allAttempts = async () => {
      const { rows } = await client.query(
        `SELECT user_id, attempted_at::text[] AS attempts
         FROM auth.totp_sign_in_attempts
         ORDER BY user_id`,
      );

      return rows;
    };

    // Replaces the stored attempts with ones recorded the given number of
    // seconds ago, oldest first, so recovery needs no waiting.
    const backdateAttempts = async (userId: string, ages: number[]) => {
      const { rowCount } = await client.query(
        `UPDATE auth.totp_sign_in_attempts
         SET attempted_at = ARRAY(
           SELECT now() - make_interval(secs => age)
           FROM unnest($2::double precision[]) WITH ORDINALITY AS a(age, position)
           ORDER BY position
         )
         WHERE user_id = $1`,
        [userId, ages],
      );

      expect(rowCount).toBe(1);
    };

    const expireTicket = async (userId: string) => {
      const { rowCount } = await client.query(
        `UPDATE auth.users
         SET ticket_expires_at = now() - interval '1 second'
         WHERE id = $1`,
        [userId],
      );

      expect(rowCount).toBe(1);
    };

    const exhaustWithWrongCodes = async (user: TotpUser, ticket: string) => {
      for (let i = 0; i < TOTP_ATTEMPT_LIMIT; i++) {
        await expectTotpError(ticket, wrongTotp(user.secret), INVALID_TOTP);
      }

      const attempts = await attemptsOf(user.id);
      expect(attempts).toHaveLength(TOTP_ATTEMPT_LIMIT);

      return attempts;
    };

    const changeEnv = async (env: Record<string, boolean>) => {
      await request.post('/change-env').send(env).expect(StatusCodes.OK);
    };

    beforeAll(async () => {
      await changeEnv({
        AUTH_TOTP_ENABLED: true,
        AUTH_DISABLE_NEW_USERS: false,
        AUTH_EMAIL_SIGNIN_EMAIL_VERIFIED_REQUIRED: false,
        AUTH_CONCEAL_ERRORS: false,
      });
    });

    afterAll(async () => {
      await changeEnv({
        AUTH_TOTP_ENABLED: false,
        AUTH_CONCEAL_ERRORS: false,
      });
    });

    it(
      'blocks a correct code after five wrong checks, also with a replacement ticket, but not for another user',
      async () => {
        const user = await createTotpUser();
        const otherUser = await createTotpUser();

        const ticket = await getTicket(user);
        const exhausted = await exhaustWithWrongCodes(user, ticket);

        await expectTotpError(
          ticket,
          authenticator.generate(user.secret),
          TOO_MANY_TOTP_ATTEMPTS,
        );

        const replacement = await getTicket(user);
        await expectTotpError(
          replacement,
          authenticator.generate(user.secret),
          TOO_MANY_TOTP_ATTEMPTS,
        );

        expect(await attemptsOf(user.id)).toEqual(exhausted);

        const { rows } = await client.query(
          'SELECT ticket FROM auth.users WHERE id = $1',
          [user.id],
        );
        expect(rows[0]?.ticket).toBe(replacement);

        await expectTotpSession(otherUser, await getTicket(otherUser));
        expect(await attemptsOf(otherUser.id)).toHaveLength(1);
        expect(await attemptsOf(user.id)).toEqual(exhausted);
      },
      TEST_TIMEOUT_MS,
    );

    it(
      'does not reserve a slot for unknown or expired tickets',
      async () => {
        const user = await createTotpUser();
        const correct = () => authenticator.generate(user.secret);

        await expectTotpError(`mfaTotp:${uuidv4()}`, correct(), INVALID_TICKET);
        expect(await allAttempts()).toEqual([]);

        const expired = await getTicket(user);
        await expireTicket(user.id);
        await expectTotpError(expired, correct(), INVALID_TICKET);
        expect(await allAttempts()).toEqual([]);

        const live = await getTicket(user);
        await expectTotpError(live, wrongTotp(user.secret), INVALID_TOTP);
        const recorded = await allAttempts();
        expect(recorded).toHaveLength(1);
        expect(recorded[0]?.attempts).toHaveLength(1);

        await expireTicket(user.id);
        await expectTotpError(live, correct(), INVALID_TICKET);
        await expectTotpError(`mfaTotp:${uuidv4()}`, correct(), INVALID_TICKET);
        expect(await allAttempts()).toEqual(recorded);
      },
      TEST_TIMEOUT_MS,
    );

    it(
      'counts successful sign-ins without resetting the budget across tickets',
      async () => {
        const user = await createTotpUser();

        const first = await getTicket(user);
        await expectTotpError(first, wrongTotp(user.secret), INVALID_TOTP);
        await expectTotpError(first, wrongTotp(user.secret), INVALID_TOTP);
        await expectTotpSession(user, first);
        const afterFirstSuccess = await attemptsOf(user.id);
        expect(afterFirstSuccess).toHaveLength(3);

        await expectTotpSession(user, await getTicket(user));
        const afterSecondSuccess = await attemptsOf(user.id);
        expect(afterSecondSuccess).toHaveLength(4);
        expect(afterSecondSuccess?.slice(0, 3)).toEqual(afterFirstSuccess);

        const third = await getTicket(user);
        await expectTotpError(third, wrongTotp(user.secret), INVALID_TOTP);
        const exhausted = await attemptsOf(user.id);
        expect(exhausted).toHaveLength(TOTP_ATTEMPT_LIMIT);
        expect(exhausted?.slice(0, 4)).toEqual(afterSecondSuccess);

        await expectTotpError(
          await getTicket(user),
          authenticator.generate(user.secret),
          TOO_MANY_TOTP_ATTEMPTS,
        );
        expect(await attemptsOf(user.id)).toEqual(exhausted);
      },
      TEST_TIMEOUT_MS,
    );

    it(
      'restores capacity as individual attempts expire',
      async () => {
        const user = await createTotpUser();

        const ticket = await getTicket(user);
        await exhaustWithWrongCodes(user, ticket);
        await expectTotpError(
          ticket,
          authenticator.generate(user.secret),
          TOO_MANY_TOTP_ATTEMPTS,
        );

        await backdateAttempts(user.id, [
          EXPIRED_AGE_SECONDS,
          EXPIRED_AGE_SECONDS,
          LIVE_AGE_SECONDS,
          LIVE_AGE_SECONDS,
          LIVE_AGE_SECONDS,
        ]);
        const backdated = await attemptsOf(user.id);

        const partial = await getTicket(user);
        await expectTotpError(partial, wrongTotp(user.secret), INVALID_TOTP);
        await expectTotpError(partial, wrongTotp(user.secret), INVALID_TOTP);
        const refilled = await attemptsOf(user.id);
        expect(refilled).toHaveLength(TOTP_ATTEMPT_LIMIT);
        expect(refilled?.slice(0, 3)).toEqual(backdated?.slice(2));

        await expectTotpError(
          partial,
          authenticator.generate(user.secret),
          TOO_MANY_TOTP_ATTEMPTS,
        );
        expect(await attemptsOf(user.id)).toEqual(refilled);

        await backdateAttempts(
          user.id,
          Array(TOTP_ATTEMPT_LIMIT).fill(EXPIRED_AGE_SECONDS),
        );
        const fullyExpired = await attemptsOf(user.id);

        await expectTotpSession(user, await getTicket(user));
        const afterRecovery = await attemptsOf(user.id);
        expect(afterRecovery).toHaveLength(1);
        expect(fullyExpired).not.toContain(afterRecovery?.[0]);
      },
      TEST_TIMEOUT_MS,
    );

    it(
      'keeps a ticket single-use when correct codes race',
      async () => {
        const concurrentChecks = TOTP_ATTEMPT_LIMIT - 1;
        const user = await createTotpUser();
        const ticket = await getTicket(user);
        const otp = authenticator.generate(user.secret);

        const responses = await Promise.all(
          Array.from({ length: concurrentChecks }, () =>
            verifyTotp(ticket, otp),
          ),
        );

        const succeeded = responses.filter(
          (response) => response.status === StatusCodes.OK,
        );
        expect(succeeded).toHaveLength(1);
        const body: SignInResponse | undefined = succeeded[0]?.body;
        expect(body?.session?.user?.id).toBe(user.id);

        for (const response of responses) {
          if (response.status !== StatusCodes.OK) {
            expectErrorResponse(response, INVALID_TICKET);
          }
        }

        // Losers either fail the ticket lookup without a slot or, having
        // passed it before the winner consumed the ticket, spend one.
        const recorded = await attemptsOf(user.id);
        expect(recorded?.length).toBeGreaterThanOrEqual(1);
        expect(recorded?.length).toBeLessThanOrEqual(concurrentChecks);

        await expectTotpError(ticket, otp, INVALID_TICKET);
        expect(await attemptsOf(user.id)).toEqual(recorded);
      },
      TEST_TIMEOUT_MS,
    );

    it(
      'conceals exhaustion behind the generic error when enabled',
      async () => {
        const user = await createTotpUser();
        const ticket = await getTicket(user);
        let exhausted: string[] | null = null;

        await changeEnv({ AUTH_CONCEAL_ERRORS: true });
        try {
          for (let i = 0; i < TOTP_ATTEMPT_LIMIT; i++) {
            await expectTotpError(
              ticket,
              wrongTotp(user.secret),
              CONCEALED_ERROR,
            );
          }
          exhausted = await attemptsOf(user.id);
          expect(exhausted).toHaveLength(TOTP_ATTEMPT_LIMIT);

          await expectTotpError(
            ticket,
            authenticator.generate(user.secret),
            CONCEALED_ERROR,
          );
          expect(await attemptsOf(user.id)).toEqual(exhausted);
        } finally {
          await changeEnv({ AUTH_CONCEAL_ERRORS: false });
        }

        await expectTotpError(
          ticket,
          authenticator.generate(user.secret),
          TOO_MANY_TOTP_ATTEMPTS,
        );
        expect(await attemptsOf(user.id)).toEqual(exhausted);
      },
      TEST_TIMEOUT_MS,
    );
  });
});

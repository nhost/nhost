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
  accessToken: string;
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

// Each check moves the stored time a step later, and checks are refused once
// it would land more than a window ahead: five at once, then one per step.
const TOTP_THROTTLE_STEP_SECONDS = 180;
const TOTP_THROTTLE_WINDOW_SECONDS = 900;
// Margin for test latency when moving the stored time.
const CLOCK_MARGIN_SECONDS = 60;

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

  return { id, email, password, secret: totpSecret, accessToken };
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
  describe('TOTP attempt cap', () => {
    interface ThrottleState {
      // Attempts spent and not yet given back.
      spent: number;
      // When the user has the full budget back, or null with nothing spent.
      until: string | null;
    }

    const NOTHING_SPENT: ThrottleState = { spent: 0, until: null };

    const throttleOf = async (userId: string): Promise<ThrottleState> => {
      const { rows } = await client.query<ThrottleState>(
        `SELECT throttles ->> 'totp' AS until,
                ceil(GREATEST(extract(epoch FROM
                  (throttles ->> 'totp')::timestamptz - now()), 0) / $2)::int AS spent
         FROM auth.users
         WHERE id = $1`,
        [userId, TOTP_THROTTLE_STEP_SECONDS],
      );

      const state = rows[0];
      if (!state) {
        throw new Error('user not found');
      }

      return state;
    };

    const usersWithThrottles = async () => {
      const { rows } = await client.query(
        `SELECT id, throttles
         FROM auth.users
         WHERE throttles <> '{}'
         ORDER BY id`,
      );

      return rows;
    };

    // Moves the stored time the given number of seconds back on the database
    // clock, so time passes without waiting.
    const rewindThrottle = async (userId: string, seconds: number) => {
      const { rowCount } = await client.query(
        `UPDATE auth.users
         SET throttles = jsonb_set(throttles, '{totp}', to_jsonb(
           (throttles ->> 'totp')::timestamptz - make_interval(secs => $2)))
         WHERE id = $1 AND throttles ? 'totp'`,
        [userId, seconds],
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
      const before = (await throttleOf(user.id)).spent;
      for (let i = before; i < TOTP_ATTEMPT_LIMIT; i++) {
        await expectTotpError(ticket, wrongTotp(user.secret), INVALID_TOTP);
      }

      const state = await throttleOf(user.id);
      expect(state.spent).toBe(TOTP_ATTEMPT_LIMIT);

      return state;
    };

    const elevate = (user: TotpUser, otp: string) =>
      request
        .post('/elevate/totp')
        .timeout(REQUEST_TIMEOUT_MS)
        .set('Authorization', `Bearer ${user.accessToken}`)
        .send({ otp });

    const deactivateMfa = (user: TotpUser, code: string) =>
      request
        .post('/user/mfa')
        .timeout(REQUEST_TIMEOUT_MS)
        .set('Authorization', `Bearer ${user.accessToken}`)
        .send({ code, activeMfaType: '' });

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

        expect(await throttleOf(user.id)).toEqual(exhausted);

        const { rows } = await client.query(
          'SELECT ticket FROM auth.users WHERE id = $1',
          [user.id],
        );
        expect(rows[0]?.ticket).toBe(replacement);

        await expectTotpSession(otherUser, await getTicket(otherUser));
        expect(await throttleOf(otherUser.id)).toEqual(NOTHING_SPENT);
        expect(await throttleOf(user.id)).toEqual(exhausted);
      },
      TEST_TIMEOUT_MS,
    );

    it(
      'shares one budget across elevation, MFA deactivation and sign-in',
      async () => {
        const user = await createTotpUser();
        const wrong = () => wrongTotp(user.secret);

        expectErrorResponse(await elevate(user, wrong()), INVALID_TOTP);
        expectErrorResponse(await deactivateMfa(user, wrong()), INVALID_TOTP);
        await expectTotpError(await getTicket(user), wrong(), INVALID_TOTP);
        expectErrorResponse(await elevate(user, wrong()), INVALID_TOTP);
        expectErrorResponse(await deactivateMfa(user, wrong()), INVALID_TOTP);

        const exhausted = await throttleOf(user.id);
        expect(exhausted.spent).toBe(TOTP_ATTEMPT_LIMIT);

        const correct = authenticator.generate(user.secret);
        expectErrorResponse(
          await elevate(user, correct),
          TOO_MANY_TOTP_ATTEMPTS,
        );
        expectErrorResponse(
          await deactivateMfa(user, correct),
          TOO_MANY_TOTP_ATTEMPTS,
        );
        await expectTotpError(
          await getTicket(user),
          correct,
          TOO_MANY_TOTP_ATTEMPTS,
        );

        const { rows } = await client.query(
          'SELECT active_mfa_type FROM auth.users WHERE id = $1',
          [user.id],
        );
        expect(rows[0]?.active_mfa_type).toBe('totp');
        expect(await throttleOf(user.id)).toEqual(exhausted);
      },
      TEST_TIMEOUT_MS,
    );

    it(
      'does not spend an attempt for unknown or expired tickets',
      async () => {
        const user = await createTotpUser();
        const correct = () => authenticator.generate(user.secret);

        // Activating MFA with a correct code left nothing spent.
        expect(await usersWithThrottles()).toEqual([]);

        await expectTotpError(`mfaTotp:${uuidv4()}`, correct(), INVALID_TICKET);
        expect(await usersWithThrottles()).toEqual([]);

        const expired = await getTicket(user);
        await expireTicket(user.id);
        await expectTotpError(expired, correct(), INVALID_TICKET);
        expect(await usersWithThrottles()).toEqual([]);

        const live = await getTicket(user);
        await expectTotpError(live, wrongTotp(user.secret), INVALID_TOTP);
        const recorded = await usersWithThrottles();
        expect(recorded).toHaveLength(1);
        expect((await throttleOf(user.id)).spent).toBe(1);

        await expireTicket(user.id);
        await expectTotpError(live, correct(), INVALID_TICKET);
        await expectTotpError(`mfaTotp:${uuidv4()}`, correct(), INVALID_TICKET);
        expect(await usersWithThrottles()).toEqual(recorded);
      },
      TEST_TIMEOUT_MS,
    );

    it(
      'gives back the full budget after a correct code',
      async () => {
        const user = await createTotpUser();
        expect(await throttleOf(user.id)).toEqual(NOTHING_SPENT);

        const first = await getTicket(user);
        await expectTotpError(first, wrongTotp(user.secret), INVALID_TOTP);
        await expectTotpError(first, wrongTotp(user.secret), INVALID_TOTP);
        expect((await throttleOf(user.id)).spent).toBe(2);

        await expectTotpSession(user, first);
        expect(await throttleOf(user.id)).toEqual(NOTHING_SPENT);

        expectErrorResponse(
          await elevate(user, wrongTotp(user.secret)),
          INVALID_TOTP,
        );
        expect((await throttleOf(user.id)).spent).toBe(1);

        await elevate(user, authenticator.generate(user.secret)).expect(
          StatusCodes.OK,
        );
        expect(await throttleOf(user.id)).toEqual(NOTHING_SPENT);

        const next = await getTicket(user);
        await exhaustWithWrongCodes(user, next);
        await expectTotpError(
          next,
          authenticator.generate(user.secret),
          TOO_MANY_TOTP_ATTEMPTS,
        );
      },
      TEST_TIMEOUT_MS,
    );

    it(
      'gives back one attempt every three minutes once exhausted',
      async () => {
        const user = await createTotpUser();
        const ticket = await getTicket(user);
        await exhaustWithWrongCodes(user, ticket);

        // Less than a step later, checks are still refused.
        await rewindThrottle(
          user.id,
          TOTP_THROTTLE_STEP_SECONDS - CLOCK_MARGIN_SECONDS,
        );
        const almost = await throttleOf(user.id);
        await expectTotpError(
          ticket,
          authenticator.generate(user.secret),
          TOO_MANY_TOTP_ATTEMPTS,
        );
        expect(await throttleOf(user.id)).toEqual(almost);

        // Once a step has passed, exactly one check is admitted.
        await rewindThrottle(user.id, 2 * CLOCK_MARGIN_SECONDS);
        await expectTotpError(ticket, wrongTotp(user.secret), INVALID_TOTP);
        await expectTotpError(
          ticket,
          authenticator.generate(user.secret),
          TOO_MANY_TOTP_ATTEMPTS,
        );

        // Once the whole window has passed, the full budget is back.
        await rewindThrottle(user.id, TOTP_THROTTLE_WINDOW_SECONDS);
        expect((await throttleOf(user.id)).spent).toBe(0);
        await expectTotpSession(user, ticket);
        expect(await throttleOf(user.id)).toEqual(NOTHING_SPENT);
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

        // Losers either fail the ticket lookup without a check or, having
        // passed it before the winner consumed the ticket, spend an attempt
        // that their correct code then gives back.
        expect(await throttleOf(user.id)).toEqual(NOTHING_SPENT);

        await expectTotpError(ticket, otp, INVALID_TICKET);
        expect(await throttleOf(user.id)).toEqual(NOTHING_SPENT);
      },
      TEST_TIMEOUT_MS,
    );

    it(
      'conceals exhaustion behind the generic error when enabled',
      async () => {
        const user = await createTotpUser();
        const ticket = await getTicket(user);
        let exhausted: ThrottleState | null = null;

        await changeEnv({ AUTH_CONCEAL_ERRORS: true });
        try {
          for (let i = 0; i < TOTP_ATTEMPT_LIMIT; i++) {
            await expectTotpError(
              ticket,
              wrongTotp(user.secret),
              CONCEALED_ERROR,
            );
          }
          exhausted = await throttleOf(user.id);
          expect(exhausted.spent).toBe(TOTP_ATTEMPT_LIMIT);

          await expectTotpError(
            ticket,
            authenticator.generate(user.secret),
            CONCEALED_ERROR,
          );
          expect(await throttleOf(user.id)).toEqual(exhausted);
        } finally {
          await changeEnv({ AUTH_CONCEAL_ERRORS: false });
        }

        await expectTotpError(
          ticket,
          authenticator.generate(user.secret),
          TOO_MANY_TOTP_ATTEMPTS,
        );
        expect(await throttleOf(user.id)).toEqual(exhausted);
      },
      TEST_TIMEOUT_MS,
    );
  });
});

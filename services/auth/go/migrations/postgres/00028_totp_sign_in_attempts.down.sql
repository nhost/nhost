BEGIN;

DROP FUNCTION auth.reserve_totp_sign_in_attempt(uuid);
DROP FUNCTION auth.prune_totp_sign_in_attempts(timestamptz[], timestamptz);
DROP TABLE auth.totp_sign_in_attempts;

COMMIT;

BEGIN;

CREATE TABLE auth.totp_sign_in_attempts (
    user_id uuid PRIMARY KEY REFERENCES auth.users(id) ON UPDATE CASCADE ON DELETE CASCADE,
    attempted_at timestamptz[] NOT NULL DEFAULT '{}',
    CHECK (cardinality(attempted_at) <= 5),
    CHECK (array_position(attempted_at, NULL) IS NULL)
);

CREATE FUNCTION auth.prune_totp_sign_in_attempts(attempts timestamptz[], sampled_at timestamptz)
RETURNS timestamptz[]
LANGUAGE sql IMMUTABLE SECURITY INVOKER
SET search_path = pg_catalog
AS $$
    SELECT ARRAY(
        SELECT attempted_at
        FROM unnest(attempts) WITH ORDINALITY AS entries(attempted_at, position)
        WHERE attempted_at > sampled_at - interval '5 minutes'
        ORDER BY position
    );
$$;

CREATE FUNCTION auth.reserve_totp_sign_in_attempt(resolved_user_id uuid)
RETURNS boolean
LANGUAGE plpgsql VOLATILE SECURITY INVOKER
SET search_path = pg_catalog
AS $$
DECLARE
    attempts timestamptz[];
    sampled_at timestamptz;
BEGIN
    INSERT INTO auth.totp_sign_in_attempts (user_id)
    VALUES (resolved_user_id)
    ON CONFLICT (user_id) DO NOTHING;

    SELECT attempted_at INTO STRICT attempts
    FROM auth.totp_sign_in_attempts
    WHERE user_id = resolved_user_id
    FOR UPDATE;

    -- Sample only after acquiring the row lock, including any lock wait on insert.
    sampled_at := clock_timestamp();
    attempts := auth.prune_totp_sign_in_attempts(attempts, sampled_at);

    IF cardinality(attempts) >= 5 THEN
        RETURN false;
    END IF;

    UPDATE auth.totp_sign_in_attempts
    SET attempted_at = array_append(attempts, sampled_at)
    WHERE user_id = resolved_user_id;

    RETURN true;
END;
$$;

COMMIT;

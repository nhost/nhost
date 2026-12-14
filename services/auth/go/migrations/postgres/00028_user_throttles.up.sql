CREATE TABLE auth.user_throttles (
    user_id uuid NOT NULL,
    key text NOT NULL,
    resets_at timestamp with time zone NOT NULL,
    PRIMARY KEY (user_id, key),
    CONSTRAINT fk_user_throttles_user FOREIGN KEY (user_id)
        REFERENCES auth.users(id) ON UPDATE CASCADE ON DELETE CASCADE
);

COMMENT ON TABLE auth.user_throttles IS 'Per-user attempt throttles. resets_at is when the user has the full budget for key back. Don''t modify its structure as Hasura Auth relies on it to function properly.';

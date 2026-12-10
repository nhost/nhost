CREATE TABLE IF NOT EXISTS auth.oauth2_grants (
    id uuid PRIMARY KEY,
    client_id text NOT NULL REFERENCES auth.oauth2_clients(client_id) ON UPDATE CASCADE ON DELETE CASCADE,
    user_id uuid NOT NULL REFERENCES auth.users(id) ON UPDATE CASCADE ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now()
);

DO $$
BEGIN
    IF obj_description('auth.oauth2_grants'::regclass, 'pg_class') IS NULL THEN
        COMMENT ON TABLE auth.oauth2_grants IS 'OAuth2 grants linking user consent to a client application.';
    END IF;
END $$;

ALTER TABLE auth.oauth2_auth_requests ADD COLUMN IF NOT EXISTS grant_id uuid;
ALTER TABLE auth.oauth2_refresh_tokens ADD COLUMN IF NOT EXISTS grant_id uuid;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conrelid = 'auth.oauth2_auth_requests'::regclass
          AND conname = 'oauth2_auth_requests_grant_id_fkey'
    ) THEN
        ALTER TABLE auth.oauth2_auth_requests
            ADD CONSTRAINT oauth2_auth_requests_grant_id_fkey
            FOREIGN KEY (grant_id) REFERENCES auth.oauth2_grants(id) ON DELETE CASCADE;
    END IF;
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conrelid = 'auth.oauth2_refresh_tokens'::regclass
          AND conname = 'oauth2_refresh_tokens_grant_id_fkey'
    ) THEN
        ALTER TABLE auth.oauth2_refresh_tokens
            ADD CONSTRAINT oauth2_refresh_tokens_grant_id_fkey
            FOREIGN KEY (grant_id) REFERENCES auth.oauth2_grants(id) ON DELETE CASCADE;
    END IF;
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conrelid = 'auth.oauth2_refresh_tokens'::regclass
          AND conname = 'oauth2_refresh_tokens_grant_id_key'
    ) THEN
        ALTER TABLE auth.oauth2_refresh_tokens
            ADD CONSTRAINT oauth2_refresh_tokens_grant_id_key UNIQUE (grant_id);
    END IF;
END $$;

CREATE INDEX IF NOT EXISTS oauth2_grants_user_id_idx ON auth.oauth2_grants(user_id);
CREATE INDEX IF NOT EXISTS oauth2_grants_client_id_idx ON auth.oauth2_grants(client_id);
CREATE INDEX IF NOT EXISTS oauth2_auth_requests_grant_id_idx ON auth.oauth2_auth_requests(grant_id);

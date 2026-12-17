BEGIN;
ALTER TABLE auth.oauth2_refresh_tokens
ADD COLUMN metadata JSONB;
COMMIT;

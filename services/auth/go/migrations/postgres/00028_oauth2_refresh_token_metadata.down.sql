BEGIN;
ALTER TABLE auth.oauth2_refresh_tokens
DROP COLUMN IF EXISTS metadata;
COMMIT;

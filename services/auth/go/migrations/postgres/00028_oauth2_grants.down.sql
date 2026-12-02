-- Intentionally a no-op: rolling back keeps auth.oauth2_grants, the grant_id
-- columns, and their constraints and indexes.
--
-- An older auth release runs this file automatically when it starts against a
-- migrated database. Dropping these objects would delete every OAuth2 consent,
-- unlink refresh tokens from their grants, and fail on project foreign keys to
-- auth.oauth2_grants. Keeping them is safe: older releases never read them, and
-- the up migration can run again. Released files can't change, so removing
-- them needs a new migration. Down files need a statement, hence SELECT 1.
SELECT 1;

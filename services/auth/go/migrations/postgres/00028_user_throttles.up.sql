ALTER TABLE auth.users ADD COLUMN throttles jsonb NOT NULL DEFAULT '{}';

-- Private: never tracked in Hasura. A batch lives until its paired tool rows
-- and the removal of this proposal commit together.
CREATE TABLE ai.agent_pending_approvals (
  assistant_id uuid PRIMARY KEY REFERENCES ai.agent_messages(id) ON DELETE CASCADE,
  session_id uuid NOT NULL UNIQUE REFERENCES ai.agent_sessions(id) ON DELETE CASCADE,
  turn_id uuid NOT NULL,
  caller_fingerprint bytea NOT NULL CHECK (octet_length(caller_fingerprint) = 32),
  digest bytea NOT NULL CHECK (octet_length(digest) = 32),
  calls jsonb NOT NULL CHECK (jsonb_typeof(calls) = 'array' AND jsonb_array_length(calls) > 0),
  -- Per-public-ID status and outcome, separate from the immutable ordered calls.
  -- An absent entry means the call has not been claimed.
  state jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(state) = 'object'),
  expires_at timestamptz NOT NULL DEFAULT now() + interval '15 minutes'
);

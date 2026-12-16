-- Existing history and providers that omit usage leave these values unknown.
ALTER TABLE ai.agent_messages
  ADD COLUMN turn_id uuid,
  ADD COLUMN provider text CHECK (octet_length(provider) BETWEEN 1 AND 63),
  ADD COLUMN model text,
  ADD COLUMN provider_response_id text,
  ADD COLUMN input_tokens bigint CHECK (input_tokens >= 0),
  ADD COLUMN output_tokens bigint CHECK (output_tokens >= 0),
  ADD COLUMN total_tokens bigint CHECK (total_tokens >= 0),
  ADD COLUMN cache_read_tokens bigint CHECK (cache_read_tokens >= 0),
  ADD COLUMN cache_write_tokens bigint CHECK (cache_write_tokens >= 0),
  ADD COLUMN reasoning_tokens bigint CHECK (reasoning_tokens >= 0),
  ADD COLUMN usage_details jsonb,
  ADD COLUMN cost_usd numeric CHECK (cost_usd >= 0),
  ADD COLUMN cost_source text,
  ADD COLUMN stop_reason text,
  ADD COLUMN status text,
  ADD COLUMN duration_ms bigint CHECK (duration_ms >= 0),
  ADD COLUMN time_to_first_token_ms bigint CHECK (time_to_first_token_ms >= 0);

CREATE INDEX idx_agent_messages_turn ON ai.agent_messages(turn_id) WHERE turn_id IS NOT NULL;

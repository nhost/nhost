-- Snapshot the public pre-request estimate, independently of provider usage.
ALTER TABLE ai.agent_messages
  ADD COLUMN context_window integer,
  ADD COLUMN estimated_input_tokens integer,
  ADD COLUMN reserved_output_tokens integer,
  ADD COLUMN available_tokens integer,
  ADD COLUMN context_compaction jsonb,
  ADD CONSTRAINT agent_messages_context_snapshot CHECK (
    (context_window IS NULL AND estimated_input_tokens IS NULL AND reserved_output_tokens IS NULL
      AND available_tokens IS NULL AND context_compaction IS NULL)
    OR (role = 'assistant'
      AND context_window IS NOT NULL AND context_window BETWEEN 1024 AND 100000000
      AND estimated_input_tokens IS NOT NULL AND estimated_input_tokens >= 0
      AND reserved_output_tokens IS NOT NULL AND reserved_output_tokens BETWEEN 1 AND context_window - 1
      AND available_tokens IS NOT NULL
      AND available_tokens = GREATEST(0, context_window - reserved_output_tokens - estimated_input_tokens)
      AND (context_compaction IS NULL OR jsonb_typeof(context_compaction) = 'object'))
  );

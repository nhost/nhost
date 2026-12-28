ALTER TABLE ai.agent_messages
  DROP CONSTRAINT agent_messages_context_snapshot,
  DROP COLUMN context_compaction,
  DROP COLUMN available_tokens,
  DROP COLUMN reserved_output_tokens,
  DROP COLUMN estimated_input_tokens,
  DROP COLUMN context_window;

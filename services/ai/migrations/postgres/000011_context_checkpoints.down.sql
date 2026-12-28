DROP TRIGGER invalidate_context_backfill ON ai.agent_messages;
DROP TRIGGER invalidate_context_checkpoint ON ai.agent_messages;
DROP FUNCTION ai.invalidate_context_checkpoint();
DROP TABLE ai.agent_context_checkpoints;
DROP FUNCTION ai.guard_context_checkpoint();
ALTER TABLE ai.agent_sessions DROP COLUMN context_revision;

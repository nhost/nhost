-- A derived cache, never part of the transcript. Only the service writes it.
CREATE TABLE ai.agent_context_checkpoints (
  session_id uuid PRIMARY KEY REFERENCES ai.agent_sessions(id) ON DELETE CASCADE,
  through_id uuid NOT NULL REFERENCES ai.agent_messages(id) ON DELETE CASCADE,
  through_at timestamptz NOT NULL,
  through_seq bigint NOT NULL,
  policy_hash text NOT NULL,
  summary jsonb NOT NULL CHECK (jsonb_typeof(summary) = 'array'),
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_agent_checkpoint_message ON ai.agent_context_checkpoints(through_id);

CREATE TRIGGER set_ai_checkpoint_updated_at BEFORE UPDATE ON ai.agent_context_checkpoints
  FOR EACH ROW EXECUTE FUNCTION ai.set_current_timestamp_updated_at();

-- Normal appends leave the checkpoint alone. Invalidate on edits, removals,
-- or a historical insert, including a move between sessions.
CREATE FUNCTION ai.invalidate_context_checkpoint() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP <> 'INSERT' THEN
    DELETE FROM ai.agent_context_checkpoints WHERE session_id = OLD.session_id;
  END IF;
  IF TG_OP <> 'DELETE' THEN
    DELETE FROM ai.agent_context_checkpoints WHERE session_id = NEW.session_id
      AND (NEW.created_at, NEW.seq) <= (through_at, through_seq);
  END IF;
  RETURN NULL;
END;
$$;

CREATE TRIGGER invalidate_context_checkpoint AFTER INSERT OR UPDATE OR DELETE ON ai.agent_messages
  FOR EACH ROW EXECUTE FUNCTION ai.invalidate_context_checkpoint();

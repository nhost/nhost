-- This revision must survive invalidation, even before the first checkpoint exists.
ALTER TABLE ai.agent_sessions ADD COLUMN context_revision bigint NOT NULL DEFAULT 0;

-- A derived cache, never part of the transcript. Only the service writes it.
CREATE TABLE ai.agent_context_checkpoints (
  session_id uuid PRIMARY KEY REFERENCES ai.agent_sessions(id) ON DELETE CASCADE,
  context_revision bigint NOT NULL,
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

-- Serialize the revision check with invalidations. A stale insert must be
-- rejected even when the invalidator already removed the conflict target.
CREATE FUNCTION ai.guard_context_checkpoint() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  PERFORM 1 FROM ai.agent_sessions
    WHERE id = NEW.session_id AND context_revision = NEW.context_revision FOR SHARE;
  IF NOT FOUND THEN
    RETURN NULL;
  END IF;
  RETURN NEW;
END;
$$;

CREATE TRIGGER guard_context_checkpoint BEFORE INSERT OR UPDATE ON ai.agent_context_checkpoints
  FOR EACH ROW EXECUTE FUNCTION ai.guard_context_checkpoint();

CREATE FUNCTION ai.invalidate_context_checkpoint() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  affected uuid[];
BEGIN
  IF TG_OP = 'INSERT' THEN
    -- Serialize concurrent appends before checking their order. A BEFORE
    -- trigger sees earlier rows of this batch but not its later siblings.
    PERFORM 1 FROM ai.agent_sessions WHERE id = NEW.session_id FOR NO KEY UPDATE;
    IF NOT EXISTS (SELECT 1 FROM ai.agent_messages WHERE session_id = NEW.session_id
                   AND (created_at, seq) > (NEW.created_at, NEW.seq)) THEN
      RETURN NEW;
    END IF;
    affected := ARRAY[NEW.session_id];
  ELSIF TG_OP = 'UPDATE' THEN
    affected := ARRAY[OLD.session_id, NEW.session_id];
  ELSE
    affected := ARRAY[OLD.session_id];
  END IF;

  UPDATE ai.agent_sessions SET context_revision = context_revision + 1 WHERE id = ANY(affected);
  DELETE FROM ai.agent_context_checkpoints WHERE session_id = ANY(affected);
  RETURN NEW;
END;
$$;

CREATE TRIGGER invalidate_context_backfill BEFORE INSERT ON ai.agent_messages
  FOR EACH ROW EXECUTE FUNCTION ai.invalidate_context_checkpoint();
CREATE TRIGGER invalidate_context_checkpoint AFTER UPDATE OR DELETE ON ai.agent_messages
  FOR EACH ROW EXECUTE FUNCTION ai.invalidate_context_checkpoint();

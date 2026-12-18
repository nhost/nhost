CREATE TABLE ai.knowledge_documents (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  user_id uuid REFERENCES auth.users(id) ON DELETE SET NULL ON UPDATE CASCADE,
  group_id uuid,
  title text,
  metadata jsonb NOT NULL DEFAULT '{}'::jsonb,
  -- Include Unicode whitespace that [:space:] can miss depending on the database locale.
  content text NOT NULL CHECK (
    octet_length(content) <= 1048576 AND content ~ U&'[^[:space:]\0085\00A0\1680\2000-\200A\2028\2029\202F\205F\3000]'
  ),
  content_version bigint NOT NULL DEFAULT 1
);

CREATE INDEX idx_knowledge_documents_user ON ai.knowledge_documents(user_id, id);
CREATE INDEX idx_knowledge_documents_group ON ai.knowledge_documents(group_id, id)
  WHERE group_id IS NOT NULL;

CREATE TABLE ai.knowledge_memories (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  user_id uuid NOT NULL REFERENCES auth.users(id) ON DELETE CASCADE ON UPDATE CASCADE,
  group_id uuid,
  session_id uuid REFERENCES ai.agent_sessions(id) ON DELETE SET NULL ON UPDATE CASCADE,
  always_present boolean NOT NULL DEFAULT false,
  content text NOT NULL CHECK (
    octet_length(content) <= 8192 AND content ~ U&'[^[:space:]\0085\00A0\1680\2000-\200A\2028\2029\202F\205F\3000]'
  ),
  content_version bigint NOT NULL DEFAULT 1
);

CREATE INDEX idx_knowledge_memories_user ON ai.knowledge_memories(user_id, id);
CREATE INDEX idx_knowledge_memories_group ON ai.knowledge_memories(group_id, id)
  WHERE group_id IS NOT NULL;
CREATE INDEX idx_knowledge_memories_session ON ai.knowledge_memories(session_id)
  WHERE session_id IS NOT NULL;

-- A version identifies the text, not its title, permissions or provenance.
CREATE FUNCTION ai.stamp_knowledge_content() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP = 'INSERT' THEN
    NEW.created_at := now();
    NEW.content_version := 1;
  ELSE
    NEW.created_at := OLD.created_at;
    NEW.content_version := OLD.content_version;
    IF NEW.content IS DISTINCT FROM OLD.content THEN
      NEW.content_version := OLD.content_version + 1;
    END IF;
  END IF;
  NEW.updated_at := now();
  RETURN NEW;
END;
$$;

CREATE TRIGGER stamp_knowledge_documents BEFORE INSERT OR UPDATE ON ai.knowledge_documents
  FOR EACH ROW EXECUTE FUNCTION ai.stamp_knowledge_content();
CREATE TRIGGER stamp_knowledge_memories BEFORE INSERT OR UPDATE ON ai.knowledge_memories
  FOR EACH ROW EXECUTE FUNCTION ai.stamp_knowledge_content();

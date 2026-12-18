-- Private derived state. Only the fingerprint of the vector space is persisted,
-- not the provider declaration or any credentials.
CREATE TABLE ai.knowledge_generation (
  singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
  fingerprint bytea NOT NULL CHECK (octet_length(fingerprint) = 32),
  generation bigint NOT NULL DEFAULT 1
);

-- A lease covers one passage. NULL ready_at means the entire parent is complete.
-- Earlier generations (including unassigned jobs) are always eligible for rebuild.
CREATE TABLE ai.knowledge_jobs (
  source text NOT NULL CHECK (source IN ('document', 'memory')),
  id uuid NOT NULL,
  content_version bigint NOT NULL,
  generation bigint NOT NULL DEFAULT 0,
  ready_at timestamptz DEFAULT now(),
  lease uuid,
  failures integer NOT NULL DEFAULT 0,
  byte_start integer NOT NULL DEFAULT 0,
  digest bytea CHECK (octet_length(digest) = 32),
  PRIMARY KEY (source, id)
);
CREATE INDEX knowledge_jobs_ready ON ai.knowledge_jobs (generation, ready_at, source, id);
CREATE INDEX knowledge_jobs_complete ON ai.knowledge_jobs (generation, source, id) WHERE ready_at IS NULL;

CREATE TABLE ai.knowledge_passages (
  source text NOT NULL,
  id uuid NOT NULL,
  byte_start integer NOT NULL CHECK (byte_start >= 0),
  byte_end integer NOT NULL CHECK (byte_end > byte_start),
  embedding real[] NOT NULL CHECK (array_ndims(embedding) = 1 AND cardinality(embedding) BETWEEN 1 AND 4096),
  PRIMARY KEY (source, id, byte_start),
  FOREIGN KEY (source, id) REFERENCES ai.knowledge_jobs ON DELETE CASCADE
);

-- The job row serializes publication with parent edits. Replacing it also
-- revokes outstanding leases, even if a deleted UUID is reused at version 1.
CREATE FUNCTION ai.queue_knowledge_content() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP = 'TRUNCATE' THEN
    DELETE FROM ai.knowledge_jobs WHERE source = TG_ARGV[0];
    RETURN NULL;
  END IF;
  IF TG_OP = 'UPDATE' AND NEW.id = OLD.id AND NEW.content_version = OLD.content_version THEN
    RETURN NULL;
  END IF;
  IF TG_OP <> 'INSERT' THEN
    DELETE FROM ai.knowledge_jobs WHERE source = TG_ARGV[0] AND id = OLD.id;
  END IF;
  IF TG_OP <> 'DELETE' THEN
    INSERT INTO ai.knowledge_jobs (source, id, content_version)
      VALUES (TG_ARGV[0], NEW.id, NEW.content_version);
  END IF;
  RETURN NULL;
END;
$$;

CREATE TRIGGER queue_knowledge_documents AFTER INSERT OR UPDATE OR DELETE ON ai.knowledge_documents
  FOR EACH ROW EXECUTE FUNCTION ai.queue_knowledge_content('document');
CREATE TRIGGER queue_knowledge_memories AFTER INSERT OR UPDATE OR DELETE ON ai.knowledge_memories
  FOR EACH ROW EXECUTE FUNCTION ai.queue_knowledge_content('memory');

CREATE TRIGGER truncate_knowledge_documents AFTER TRUNCATE ON ai.knowledge_documents
  FOR EACH STATEMENT EXECUTE FUNCTION ai.queue_knowledge_content('document');
CREATE TRIGGER truncate_knowledge_memories AFTER TRUNCATE ON ai.knowledge_memories
  FOR EACH STATEMENT EXECUTE FUNCTION ai.queue_knowledge_content('memory');

INSERT INTO ai.knowledge_jobs (source, id, content_version)
  SELECT 'document', id, content_version FROM ai.knowledge_documents
  UNION ALL
  SELECT 'memory', id, content_version FROM ai.knowledge_memories;

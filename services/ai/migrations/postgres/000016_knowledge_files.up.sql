-- Private, untracked state. Storage need not be installed in this database.
CREATE TABLE ai.knowledge_file_generation (
  singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
  extractor integer NOT NULL,
  endpoint bytea NOT NULL CHECK (octet_length(endpoint) = 32),
  generation bigint NOT NULL DEFAULT 1,
  next_id uuid NOT NULL DEFAULT '00000000-0000-0000-0000-000000000000'
);

-- A completed job holds the extracted UTF-8 bytes for exactly one version.
-- Never use the cached row alone as evidence of freshness or authorization.
CREATE TABLE ai.knowledge_file_jobs (
  id uuid PRIMARY KEY,
  generation bigint NOT NULL,
  updated_at timestamptz NOT NULL,
  etag text NOT NULL,
  size integer NOT NULL CHECK (size BETWEEN 1 AND 1048576),
  mime_type text NOT NULL,
  ready_at timestamptz DEFAULT now(),
  lease uuid,
  failures integer NOT NULL DEFAULT 0,
  mismatches integer NOT NULL DEFAULT 0,
  content text CHECK (octet_length(content) = size),
  digest bytea CHECK (octet_length(digest) = 32),
  CHECK ((content IS NULL) = (digest IS NULL)),
  CHECK (content IS NULL OR (ready_at IS NULL AND lease IS NULL))
);
CREATE INDEX knowledge_file_ready ON ai.knowledge_file_jobs (generation, ready_at, id)
  WHERE ready_at IS NOT NULL;

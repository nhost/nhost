-- provider defaults to openai so inserts that predate this column keep working;
-- existing rows get the default too. Names follow ai.agents.provider.
ALTER TABLE ai.auto_embeddings_configuration
ADD COLUMN provider text NOT NULL DEFAULT 'openai'
    CHECK (octet_length(provider) BETWEEN 1 AND 63),
ADD COLUMN dimensions integer CHECK (dimensions > 0);

-- NULL dimensions means the model's default size. Record the declared size of
-- each existing target vector column so the stored value matches the data.
UPDATE ai.auto_embeddings_configuration AS c
SET dimensions = (
    SELECT a.atttypmod
    FROM pg_attribute AS a
    JOIN pg_type AS t ON t.oid = a.atttypid
    WHERE a.attrelid = to_regclass(format('%I.%I', c.schema_name, c.table_name))
      AND a.attname = c.column_name
      AND a.attnum > 0 AND NOT a.attisdropped
      AND t.typname = 'vector' AND a.atttypmod > 0
);

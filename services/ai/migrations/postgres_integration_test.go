//go:build integration

package migrations_test

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"io/fs"
	"log/slog"
	"maps"
	"net/url"
	"os"
	"path"
	"testing"
	"testing/fstest"

	migratedatabase "github.com/golang-migrate/migrate/v4/database"
	"github.com/golang-migrate/migrate/v4/database/postgres"
	"github.com/golang-migrate/migrate/v4/source"
	"github.com/lib/pq"
	"github.com/nhost/nhost/internal/lib/pgmigrate"
	"github.com/nhost/nhost/services/ai/migrations"
)

//nolint:paralleltest // These integration cases intentionally replace the shared AI schema serially.
func TestPostgresMigrationIntegration(t *testing.T) {
	const latestVersion = 16

	database, dsn := openAIMigrationTestDatabase(t)

	t.Run("service applies real bundle and releases lock", func(t *testing.T) {
		resetAISchema(t, database)
		applyLatestAI(t, dsn)
		assertLatestAISchema(t, database, latestVersion)
		// Only a fresh catalog has no historical entries from prior downgrades.
		assertAICatalogRows(t, database, latestVersion)
	})

	t.Run("auto embeddings provider backfill and defaults", func(t *testing.T) {
		resetAISchema(t, database)
		executeAIMigrationSQL(t.Context(), t, database, "CREATE SCHEMA ai")
		migrateAIThrough(t, database, 7)

		executeAIMigrationSQL(t.Context(), t, database, `
DROP SCHEMA IF EXISTS "Fixtures" CASCADE;
CREATE SCHEMA "Fixtures";
CREATE TABLE "Fixtures"."Sized" ("Emb" vector(768));
CREATE TABLE "Fixtures".unsized (emb vector);
CREATE TABLE "Fixtures".plain (emb text);
INSERT INTO ai.auto_embeddings_configuration (name, schema_name, table_name, column_name, model)
VALUES
  ('sized', 'Fixtures', 'Sized', 'Emb', 'text-embedding-3-small'),
  ('unsized', 'Fixtures', 'unsized', 'emb', 'text-embedding-3-large'),
  ('plain', 'Fixtures', 'plain', 'emb', 'text-embedding-ada-002'),
  ('missing', 'Fixtures', 'missing', 'emb', 'text-embedding-3-small');
`)

		applyLatestAI(t, dsn)
		assertAIMigrationState(t, database, latestVersion)

		// Inserts written before the provider column existed must keep working.
		executeAIMigrationSQL(t.Context(), t, database, `
INSERT INTO ai.auto_embeddings_configuration (name, schema_name, table_name, column_name)
VALUES ('new', 'Fixtures', 'new', 'emb')
`)

		assertAutoEmbeddingsProviders(t, database, map[string]sql.NullInt64{
			"sized":   {Int64: 768, Valid: true},
			"unsized": {Int64: 0, Valid: false},
			"plain":   {Int64: 0, Valid: false},
			"missing": {Int64: 0, Valid: false},
			"new":     {Int64: 0, Valid: false},
		})

		for _, statement := range []string{
			"UPDATE ai.auto_embeddings_configuration SET provider = '' WHERE name = 'new'",
			"UPDATE ai.auto_embeddings_configuration SET dimensions = 0 WHERE name = 'new'",
		} {
			var pqErr *pq.Error
			if _, err := database.ExecContext(t.Context(), statement); !errors.As(err, &pqErr) ||
				pqErr.Code != "23514" {
				t.Errorf("%s: error = %v, want check violation", statement, err)
			}
		}

		migrateAIThrough(t, database, 7)
		assertAIMigrationState(t, database, 7)

		var columns int
		if err := database.QueryRowContext(t.Context(), `
SELECT count(*) FROM information_schema.columns
WHERE table_schema = 'ai' AND table_name = 'auto_embeddings_configuration'
  AND column_name IN ('provider', 'dimensions')
`).Scan(&columns); err != nil {
			t.Fatalf("counting provider columns: %v", err)
		}

		if columns != 0 {
			t.Errorf("provider columns after down = %d, want 0", columns)
		}
	})

	t.Run("message metrics preserve existing history", func(t *testing.T) {
		resetAISchema(t, database)
		executeAIMigrationSQL(t.Context(), t, database, "CREATE SCHEMA ai")
		migrateAIThrough(t, database, 8)

		executeAIMigrationSQL(t.Context(), t, database, `
WITH agent AS (
  INSERT INTO ai.agents (name, provider, model) VALUES ('old', 'test', 'old') RETURNING id
), session AS (
  INSERT INTO ai.agent_sessions (agent_id) SELECT id FROM agent RETURNING id
)
INSERT INTO ai.agent_messages (session_id, role, content) SELECT id, 'assistant', 'legacy' FROM session`)

		applyLatestAI(t, dsn)

		var preserved bool
		if err := database.QueryRowContext(t.Context(), `
SELECT turn_id IS NULL AND input_tokens IS NULL AND cost_usd IS NULL AND status IS NULL
  AND context_window IS NULL AND estimated_input_tokens IS NULL AND reserved_output_tokens IS NULL
  AND available_tokens IS NULL AND context_compaction IS NULL
FROM ai.agent_messages WHERE content = 'legacy'`).Scan(&preserved); err != nil || !preserved {
			t.Fatalf("legacy fields unknown = %v, error: %v", preserved, err)
		}

		if err := database.QueryRowContext(t.Context(), `SELECT context_config = '{}' FROM ai.agents`).
			Scan(&preserved); err != nil ||
			!preserved {
			t.Fatalf("legacy agent should keep full replay: %v", err)
		}

		for _, valid := range []string{
			`{"context_window":128000}`,
			`{"context_window":128000,"compaction":{"strategy":"vcc","trigger_ratio":0.85,"target_ratio":0.35,"keep_recent_tokens":24000,"max_summary_tokens":4000}}`,
			`{"context_window":128000,"compaction":{"trigger_ratio":0.9}}`,
			`{"context_window":128000,"compaction":{"target_ratio":0.5}}`,
			`{"context_window":128000,"compaction":{"trigger_ratio":1,"target_ratio":0.9,"keep_recent_tokens":1,"max_summary_tokens":64}}`,
			`{"context_window":128000,"compaction":{"keep_recent_tokens":100000000,"max_summary_tokens":32000}}`,
			`{"context_window":4096,"recall":{"enabled":false}}`,
			`{"context_window":4096,"recall":{"max_results":1,"max_tokens":64}}`,
			`{"context_window":4096,"recall":{"enabled":true,"max_results":20,"max_tokens":16000}}`,
		} {
			if _, err := database.ExecContext(
				t.Context(),
				"UPDATE ai.agents SET context_config = $1",
				valid,
			); err != nil {
				t.Fatalf("config %s: expected valid settings, got %v", valid, err)
			}
		}

		for _, invalid := range []string{
			`{"context_window":8192,"reserve_tokens":8192}`,
			`{"context_window":128000,"compaction":{"strategy":"unknown"}}`,
			`{"context_window":128000,"compaction":{"typo":1}}`,
			`{"context_window":128000,"compaction":{"trigger_ratio":"0.9"}}`,
			`{"context_window":128000,"compaction":{"trigger_ratio":1.01}}`,
			`{"context_window":128000,"compaction":{"trigger_ratio":0.35}}`,
			`{"context_window":128000,"compaction":{"target_ratio":0}}`,
			`{"context_window":128000,"compaction":{"target_ratio":0.9}}`,
			`{"context_window":128000,"compaction":{"trigger_ratio":0.3,"target_ratio":0.4}}`,
			`{"context_window":128000,"compaction":{"trigger_ratio":0.5,"target_ratio":0.5}}`,
			`{"context_window":128000,"compaction":{"trigger_ratio":0.50000000000000001,"target_ratio":0.5}}`,
			`{"context_window":128000,"compaction":{"keep_recent_tokens":0}}`,
			`{"context_window":128000,"compaction":{"keep_recent_tokens":100000001}}`,
			`{"context_window":128000,"compaction":{"keep_recent_tokens":24000.0}}`,
			`{"context_window":128000,"compaction":{"max_summary_tokens":63}}`,
			`{"context_window":128000,"compaction":{"max_summary_tokens":32001}}`,
			`{"context_window":128000,"compaction":{"max_summary_tokens":4000.0}}`,
			`{"context_window":1024,"reserve_tokens":0}`,
			`{"context_window":1024,"typo":1}`,
			`{"context_window":1024,"Reserve_Tokens":2048}`,
			`{"context_window":1024,"tool_results":{"max_tokens":100000001}}`,
			`{"context_window":1024,"tool_results":{"prune_after_turns":2147483648}}`,
			`{"context_window":128000.0}`,
			`{"context_window":1024,"reserve_tokens":100.0}`,
			`{"context_window":1024,"tool_results":{"max_tokens":128.0}}`,
			`{"context_window":1024,"tool_results":{"prune_after_turns":3.0}}`,
			`{"context_window":1024,"recall":{"typo":1}}`,
			`{"context_window":1024,"recall":{"enabled":"false"}}`,
			`{"context_window":1024,"recall":{"enabled":false,"max_results":0}}`,
			`{"context_window":1024,"recall":{"max_results":21}}`,
			`{"context_window":1024,"recall":{"max_results":5.0}}`,
			`{"context_window":1024,"recall":{"max_tokens":63}}`,
			`{"context_window":1024,"recall":{"max_tokens":16001}}`,
			`{"context_window":1024,"recall":{"max_tokens":8000.0}}`,
		} {
			_, err := database.ExecContext(
				t.Context(),
				"UPDATE ai.agents SET context_config = $1",
				invalid,
			)

			pgErr, ok := errors.AsType[*pq.Error](err)
			if !ok || pgErr.Code.Name() != "check_violation" {
				t.Errorf("config %s: expected check violation, got %v", invalid, err)
			}
		}

		executeAIMigrationSQL(t.Context(), t, database, `
UPDATE ai.agent_messages SET turn_id = gen_random_uuid(), input_tokens = 0, cost_usd = 0.000000123456789123`)
		checkContextSnapshots(t, database)

		migrateAIThrough(t, database, 8)

		if err := database.QueryRowContext(t.Context(), `
SELECT content = 'legacy' AND NOT (to_jsonb(m) ?| ARRAY['turn_id', 'context_window', 'context_compaction'])
FROM ai.agent_messages m`).Scan(&preserved); err != nil || !preserved {
			t.Fatalf("downgrade preserved history = %v, error: %v", preserved, err)
		}
	})

	t.Run("context checkpoints follow the source transcript", func(t *testing.T) {
		resetAISchema(t, database)
		applyLatestAI(t, dsn)
		checkCheckpointInvalidation(t, database)
	})

	t.Run("knowledge upgrade, populated downgrade and re-upgrade", func(t *testing.T) {
		checkKnowledgeMigrations(t, database, dsn)
		assertLatestAISchema(t, database, latestVersion)
	})

	t.Run("pending approvals are not executable after downgrade", func(t *testing.T) {
		resetAISchema(t, database)
		applyLatestAI(t, dsn)
		checkPendingMigration(t, database)
		applyLatestAI(t, dsn)
		assertKnowledgeSQL(
			t,
			database,
			`SELECT NOT EXISTS (SELECT FROM ai.agent_pending_approvals)`,
		)
	})

	t.Run("extension retention downs remain non-destructive", func(t *testing.T) {
		resetAISchema(t, database)
		applyLatestAI(t, dsn)

		migrateAIThrough(t, database, 4)
		assertAIMigrationState(t, database, 4)
		assertExtensionsInstalled(t, database, "pg_jsonschema")

		firstRetentionDown, err := os.ReadFile("postgres/000001_extensions.down.sql")
		if err != nil {
			t.Fatalf("reading migration 1 retention down: %v", err)
		}

		executeAIMigrationSQL(t.Context(), t, database, string(firstRetentionDown))
		assertExtensionsInstalled(t, database, "vector", "http", "pg_jsonschema")
	})
}

func applyLatestAI(t *testing.T, dsn string) {
	t.Helper()

	logger := slog.New(slog.DiscardHandler)
	if err := migrations.ApplyPostgresMigration(t.Context(), dsn, logger); err != nil {
		t.Fatalf("applying latest AI migrations: %v", err)
	}
}

func migrateAIThrough(t *testing.T, database *sql.DB, version uint) {
	t.Helper()

	if err := pgmigrate.Migrate(
		t.Context(),
		slog.New(slog.DiscardHandler),
		database,
		realAIMigrationBundleThrough(t, version),
		"postgres",
		"ai",
	); err != nil {
		t.Fatalf("migrating AI schema to version %d: %v", version, err)
	}
}

func checkPendingMigration(t *testing.T, db *sql.DB) {
	t.Helper()

	executeAIMigrationSQL(t.Context(), t, db, `
WITH agent AS (
  INSERT INTO ai.agents (name, provider, model) VALUES ('old', 'test', 'old') RETURNING id
), session AS (
  INSERT INTO ai.agent_sessions (agent_id) SELECT id FROM agent RETURNING id
)
INSERT INTO ai.agent_messages (session_id, turn_id, role, tool_calls)
SELECT id, gen_random_uuid(), 'assistant', '[{"id":"a","name":"memory_create","arguments":"{}"},
  {"id":"b","name":"web_fetch","arguments":"{}"}]' FROM session;
INSERT INTO ai.agent_context_checkpoints
  (session_id, context_revision, through_id, through_at, through_seq, policy_hash, summary)
SELECT session_id, 0, id, created_at, seq, 'policy', '[]' FROM ai.agent_messages;
INSERT INTO ai.agent_pending_approvals (assistant_id, session_id, turn_id, caller_fingerprint, digest, calls, state)
SELECT id, session_id, turn_id, sha256('caller'), sha256('proposal'),
  '[{"public_id":"new","provider_id":"a","name":"memory_create","arguments":"private-argument"},
    {"public_id":"b","provider_id":"b","name":"web_fetch","arguments":"{}"}]',
  '{"new":{"status":"claimed"}}' FROM ai.agent_messages;`)

	migrateAIThrough(t, db, 14)
	assertKnowledgeSQL(t, db, `SELECT to_regclass('ai.agent_pending_approvals') IS NULL
  AND count(DISTINCT turn_id) = 1 AND count(DISTINCT session_id) = 1
  AND array_agg(role ORDER BY created_at, seq) = ARRAY['assistant','tool','tool']
  AND array_agg(tool_call_id ORDER BY created_at, seq) = ARRAY[NULL,'a','b']
  AND array_agg(status ORDER BY created_at, seq) = ARRAY[NULL,'interrupted','denied']
  AND bool_and(to_jsonb(m)::text NOT LIKE '%private-argument%')
  AND EXISTS (SELECT FROM ai.agent_context_checkpoints)
FROM ai.agent_messages m`)
}

func checkKnowledgeMigrations(t *testing.T, database *sql.DB, dsn string) {
	t.Helper()

	resetAISchema(t, database)
	executeAIMigrationSQL(t.Context(), t, database, "CREATE SCHEMA ai")
	migrateAIThrough(t, database, 12)

	executeAIMigrationSQL(t.Context(), t, database, `
INSERT INTO auth.users (id) VALUES (gen_random_uuid());
WITH agent AS (
  INSERT INTO ai.agents (name, provider, model) VALUES ('old', 'test', 'old') RETURNING id
)
INSERT INTO ai.agent_sessions (agent_id) SELECT id FROM agent`)

	applyLatestAI(t, dsn)

	checkKnowledgeContent(t, database)
	checkKnowledgeReferences(t, database)

	// Leave both tables populated when the catalogued down SQL runs.
	executeAIMigrationSQL(t.Context(), t, database, `
WITH owner AS (INSERT INTO auth.users (id) VALUES (gen_random_uuid()) RETURNING id)
INSERT INTO ai.knowledge_memories (user_id, content) SELECT id, 'another memory' FROM owner`)

	migrateAIThrough(t, database, 12)
	assertAIMigrationState(t, database, 12)
	assertKnowledgeSQL(t, database, `SELECT to_regclass('ai.knowledge_file_jobs') IS NULL
  AND to_regclass('ai.knowledge_file_generation') IS NULL
  AND to_regclass('ai.knowledge_documents') IS NULL
  AND to_regclass('ai.knowledge_memories') IS NULL
  AND to_regprocedure('ai.stamp_knowledge_content()') IS NULL
  AND EXISTS (SELECT FROM ai.agents WHERE name = 'old')`)

	applyLatestAI(t, dsn)
}

func assertLatestAISchema(t *testing.T, database *sql.DB, latestVersion int) {
	t.Helper()

	assertAISchemaExists(t, database)
	assertAIMigrationState(t, database, latestVersion)
	assertExtensionsInstalled(t, database, "vector", "http", "pg_jsonschema")
	assertExactAIMigrationLockAvailable(t, database)
	assertKnowledgeSQL(t, database, `SELECT NOT EXISTS (SELECT FROM ai.knowledge_documents)
  AND NOT EXISTS (SELECT FROM ai.knowledge_memories)
  AND NOT EXISTS (SELECT FROM ai.knowledge_file_jobs)
  AND NOT EXISTS (SELECT FROM ai.knowledge_file_generation)`)
}

func assertKnowledgeSQL(t *testing.T, db *sql.DB, statement string) {
	t.Helper()

	var ok bool
	if err := db.QueryRowContext(t.Context(), statement).Scan(&ok); err != nil || !ok {
		t.Fatalf("knowledge assertion failed (%v): %s", err, statement)
	}
}

func checkKnowledgeContent(t *testing.T, db *sql.DB) {
	t.Helper()

	assertKnowledgeSQL(t, db, `
INSERT INTO ai.knowledge_documents (user_id, content, content_version, created_at)
SELECT id, repeat('é', 524288), 42, '2000-01-01' FROM auth.users
RETURNING content_version = 1 AND metadata = '{}' AND created_at = now() AND updated_at = now()`)
	assertKnowledgeSQL(t, db, `
INSERT INTO ai.knowledge_memories (user_id, session_id, content, content_version)
SELECT u.id, s.id, repeat('é', 4096), -1 FROM auth.users u CROSS JOIN ai.agent_sessions s
RETURNING content_version = 1 AND NOT always_present AND created_at = updated_at`)

	tests := []struct {
		name, statement, violation string
	}{
		{
			"blank document",
			`UPDATE ai.knowledge_documents SET content = E' \n\t'`,
			"check_violation",
		},
		{"empty memory", `UPDATE ai.knowledge_memories SET content = ''`, "check_violation"},
		{
			"nonbreaking spaces",
			`UPDATE ai.knowledge_memories SET content = U&'\00A0\202F'`,
			"check_violation",
		},
		{
			"oversized document",
			`UPDATE ai.knowledge_documents SET content = content || 'x'`,
			"check_violation",
		},
		{
			"oversized memory",
			`UPDATE ai.knowledge_memories SET content = content || 'x'`,
			"check_violation",
		},
		{"missing owner", `UPDATE ai.knowledge_memories SET user_id = NULL`, "not_null_violation"},
		{
			"missing pin",
			`UPDATE ai.knowledge_memories SET always_present = NULL`,
			"not_null_violation",
		},
		{
			"unknown session",
			`UPDATE ai.knowledge_memories SET session_id = gen_random_uuid()`,
			"foreign_key_violation",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := db.ExecContext(t.Context(), tt.statement)

			pgErr, ok := errors.AsType[*pq.Error](err)
			if !ok || pgErr.Code.Name() != tt.violation {
				t.Errorf("expected %s, got %v", tt.violation, err)
			}
		})
	}

	assertKnowledgeSQL(t, db, `
UPDATE ai.knowledge_documents SET title = 'title', content_version = 0, updated_at = '2000-01-01'
RETURNING content_version = 1 AND updated_at = now() AND created_at < updated_at`)
	assertKnowledgeSQL(t, db, `
UPDATE ai.knowledge_memories SET always_present = true, content = content, content_version = NULL
RETURNING content_version = 1 AND updated_at = now()`)
	assertKnowledgeSQL(t, db, `
UPDATE ai.knowledge_documents SET content = 'edited', content_version = 99 RETURNING content_version = 2`)
	assertKnowledgeSQL(t, db, `
UPDATE ai.knowledge_memories SET content = 'edited', content_version = 99 RETURNING content_version = 2`)
}

func checkKnowledgeReferences(t *testing.T, db *sql.DB) {
	t.Helper()

	executeAIMigrationSQL(t.Context(), t, db, `DELETE FROM ai.agent_sessions`)
	assertKnowledgeSQL(
		t,
		db,
		`SELECT session_id IS NULL AND content_version = 2 FROM ai.knowledge_memories`,
	)
	executeAIMigrationSQL(
		t.Context(),
		t,
		db,
		`DELETE FROM auth.users WHERE id IN (SELECT user_id FROM ai.knowledge_memories)`,
	)
	assertKnowledgeSQL(t, db, `SELECT user_id IS NULL AND content_version = 2
  AND NOT EXISTS (SELECT FROM ai.knowledge_memories) FROM ai.knowledge_documents`)
}

func checkContextSnapshots(t *testing.T, db *sql.DB) {
	t.Helper()

	const (
		update = `UPDATE ai.agent_messages SET role = $1, context_window = $2,
 reserved_output_tokens = $3, estimated_input_tokens = $4, available_tokens = $5, context_compaction = $6`
		compacted = `{"strategy":"vcc"}`
	)

	tests := []struct {
		name  string
		args  []any
		valid bool
	}{
		{"no compaction", []any{"assistant", 4096, 512, 1000, 2584, nil}, true},
		{"minimum window and maximum reserve", []any{"assistant", 1024, 1023, 0, 1, nil}, true},
		{
			"maximum window and minimum reserve",
			[]any{"assistant", 100_000_000, 1, 0, 99_999_999, nil},
			true,
		},
		{"clamp negative availability", []any{"assistant", 2048, 256, 1793, 0, nil}, true},
		{"compacted at capacity", []any{"assistant", 2048, 256, 1792, 0, compacted}, true},
		{"window too small", []any{"assistant", 1023, 1, 0, 1022, nil}, false},
		{"window too large", []any{"assistant", 100_000_001, 1, 0, 100_000_000, nil}, false},
		{"zero reserve", []any{"assistant", 1024, 0, 0, 1024, nil}, false},
		{"reserve fills window", []any{"assistant", 1024, 1024, 0, 0, nil}, false},
		{"negative estimate", []any{"assistant", 1024, 1, -1, 1024, nil}, false},
		{"tool message", []any{"tool", 2048, 256, 1792, 0, compacted}, false},
		{"missing estimate", []any{"assistant", 2048, 256, nil, 0, compacted}, false},
		{"wrong availability", []any{"assistant", 2048, 256, 1792, 1, compacted}, false},
		{"non-object compaction", []any{"assistant", 2048, 256, 1792, 0, `[]`}, false},
		{"compaction without counts", []any{"assistant", nil, nil, nil, nil, compacted}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := db.ExecContext(t.Context(), update, tt.args...)
			if tt.valid {
				if err != nil {
					t.Fatalf("expected valid snapshot, got %v", err)
				}

				return
			}

			pgErr, ok := errors.AsType[*pq.Error](err)
			if !ok || pgErr.Code.Name() != "check_violation" ||
				pgErr.Constraint != "agent_messages_context_snapshot" {
				t.Errorf("expected agent_messages_context_snapshot check violation, got %v", err)
			}
		})
	}
}

func checkCheckpointInvalidation(t *testing.T, db *sql.DB) {
	t.Helper()

	ctx := t.Context()
	exec := func(statement string, args ...any) {
		t.Helper()

		if _, err := db.ExecContext(ctx, statement, args...); err != nil {
			t.Fatal(err)
		}
	}
	newSession := func() string {
		t.Helper()

		var id string
		if err := db.QueryRowContext(ctx, `WITH a AS (
  INSERT INTO ai.agents (name,provider,model) VALUES ('test','test','test') RETURNING id
) INSERT INTO ai.agent_sessions(agent_id) SELECT id FROM a RETURNING id`).Scan(&id); err != nil {
			t.Fatal(err)
		}

		exec(`INSERT INTO ai.agent_messages(session_id, role, content)
  VALUES ($1,'user','first'), ($1,'assistant','boundary')`, id)

		return id
	}
	revision := func(id string) int64 {
		t.Helper()

		var rev int64
		if err := db.QueryRowContext(ctx, `SELECT context_revision FROM ai.agent_sessions WHERE id=$1`, id).
			Scan(&rev); err != nil {
			t.Fatal(err)
		}

		return rev
	}
	save := func(id string, rev int64) {
		t.Helper()
		exec(
			`INSERT INTO ai.agent_context_checkpoints(session_id,context_revision,through_id,through_at,through_seq,policy_hash,summary)
  SELECT session_id,$2,id,created_at,seq,'policy','["excerpt"]' FROM ai.agent_messages
  WHERE session_id=$1 ORDER BY created_at DESC,seq DESC LIMIT 1
  ON CONFLICT (session_id) DO UPDATE SET context_revision=excluded.context_revision, summary=excluded.summary`,
			id,
			rev,
		)
	}
	assertCached := func(id string, want bool) {
		t.Helper()

		var got bool
		if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT FROM ai.agent_context_checkpoints WHERE session_id=$1)`, id).
			Scan(&got); err != nil ||
			got != want {
			t.Fatalf("session %s cached = %t, want %t: %v", id, got, want, err)
		}
	}

	a, b := newSession(), newSession()
	start := revision(a)
	save(a, start)
	exec(`INSERT INTO ai.agent_messages(session_id,role) VALUES ($1,'user'), ($1,'assistant')`, a)
	assertCached(a, true)

	if revision(a) != start {
		t.Fatal("normal batch append changed the revision")
	}

	for _, change := range []string{
		`UPDATE ai.agent_messages SET content='edited' WHERE session_id=$1 AND content='first'`,
		`DELETE FROM ai.agent_messages WHERE session_id=$1 AND content='edited'`,
		`INSERT INTO ai.agent_messages(session_id,created_at,role,content) VALUES ($1,'2001-01-01','user','backfill')`,
	} {
		before := revision(a)
		exec(change, a)
		assertCached(a, false)
		save(a, before)
		assertCached(a, false)
		save(a, revision(a))
		assertCached(a, true)
	}

	save(b, revision(b))
	assertCached(b, true)
	exec(
		`UPDATE ai.agent_messages SET session_id=$2 WHERE session_id=$1 AND content='backfill'`,
		a,
		b,
	)
	assertCached(a, false)
	assertCached(b, false)

	// A first save must also fail if the transcript changed before a row existed.
	before := revision(a)
	exec(`UPDATE ai.agent_messages SET content='changed' WHERE session_id=$1`, a)
	save(a, before)
	assertCached(a, false)
	save(a, revision(a))
	assertCached(a, true)
	exec(`DELETE FROM ai.agent_sessions WHERE id=$1`, a)
	assertCached(a, false)
}

func openAIMigrationTestDatabase(t *testing.T) (*sql.DB, string) {
	t.Helper()

	adminDSN, canSkip, err := aiMigrationTestDatabaseConfiguration(
		os.Getenv("POSTGRES_CONNECTION"),
		os.Getenv("AI_MIGRATION_TEST_DATABASE_REQUIRED"),
	)
	if err != nil {
		t.Fatalf("PostgreSQL integration test setup: %v", err)
	}

	adminDatabase, err := sql.Open("postgres", adminDSN)
	if err != nil {
		if canSkip {
			t.Skipf("optional PostgreSQL integration server cannot be opened: %v", err)
		}

		t.Fatalf("opening required PostgreSQL integration server: %v", err)
	}

	if err := adminDatabase.PingContext(t.Context()); err != nil {
		if closeErr := adminDatabase.Close(); closeErr != nil {
			t.Logf("closing unreachable PostgreSQL integration server: %v", closeErr)
		}

		if canSkip {
			t.Skipf("optional PostgreSQL integration server cannot be reached: %v", err)
		}

		t.Fatalf("connecting to required PostgreSQL integration server: %v", err)
	}

	databaseName := randomAIMigrationTestDatabaseName(t)
	testDSN := postgresDSNWithDatabase(t, adminDSN, databaseName)
	quotedDatabase := pq.QuoteIdentifier(databaseName)
	cleanupContext := context.WithoutCancel(t.Context())

	t.Cleanup(func() {
		result, err := adminDatabase.ExecContext(
			cleanupContext,
			"DROP DATABASE IF EXISTS "+quotedDatabase+" WITH (FORCE)",
		)
		if err != nil {
			t.Errorf("dropping PostgreSQL integration database %q: %v", databaseName, err)
		} else if result == nil {
			t.Errorf(
				"dropping PostgreSQL integration database %q returned a nil result",
				databaseName,
			)
		}

		if err := adminDatabase.Close(); err != nil {
			t.Errorf("closing PostgreSQL integration server: %v", err)
		}
	})

	result, err := adminDatabase.ExecContext(
		t.Context(),
		"CREATE DATABASE "+quotedDatabase,
	)
	if err != nil {
		t.Fatalf("creating PostgreSQL integration database %q: %v", databaseName, err)
	}

	if result == nil {
		t.Fatalf("creating PostgreSQL integration database %q returned a nil result", databaseName)
	}

	database, err := sql.Open("postgres", testDSN)
	if err != nil {
		t.Fatalf("opening PostgreSQL integration database %q: %v", databaseName, err)
	}

	database.SetMaxOpenConns(8)

	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Errorf("closing PostgreSQL integration database: %v", err)
		}
	})

	if err := database.PingContext(t.Context()); err != nil {
		t.Fatalf("connecting to PostgreSQL integration database %q: %v", databaseName, err)
	}

	executeAIMigrationSQL(t.Context(), t, database, `
CREATE SCHEMA auth;
CREATE TABLE auth.users (id UUID PRIMARY KEY);
`)

	return database, testDSN
}

func randomAIMigrationTestDatabaseName(t *testing.T) string {
	t.Helper()

	var suffix [16]byte

	bytesRead, err := rand.Read(suffix[:])
	if err != nil {
		t.Fatalf("generating random PostgreSQL integration database name: %v", err)
	}

	if bytesRead != len(suffix) {
		t.Fatalf("random database name bytes = %d, want %d", bytesRead, len(suffix))
	}

	return "ai_migrations_phase6_" + hex.EncodeToString(suffix[:])
}

func postgresDSNWithDatabase(t *testing.T, dsn, database string) string {
	t.Helper()

	parsed, err := url.Parse(dsn)
	if err != nil {
		t.Fatalf("parsing PostgreSQL integration DSN: %v", err)
	}

	if parsed.Scheme != "postgres" && parsed.Scheme != "postgresql" {
		t.Fatalf("PostgreSQL integration DSN must be a postgres URL, got scheme %q", parsed.Scheme)
	}

	parsed.Path = "/" + database
	parsed.RawPath = ""

	return parsed.String()
}

func resetAISchema(t *testing.T, database *sql.DB) {
	t.Helper()

	executeAIMigrationSQL(t.Context(), t, database, "DROP SCHEMA IF EXISTS ai CASCADE")
}

func executeAIMigrationSQL(
	ctx context.Context,
	t *testing.T,
	database *sql.DB,
	statement string,
) {
	t.Helper()

	result, err := database.ExecContext(ctx, statement)
	if err != nil {
		t.Fatalf("executing AI integration SQL: %v", err)
	}

	if result == nil {
		t.Fatal("executing AI integration SQL returned a nil result")
	}
}

func assertAISchemaExists(t *testing.T, database *sql.DB) {
	t.Helper()

	var exists bool
	if err := database.QueryRowContext(t.Context(), `
SELECT EXISTS (SELECT 1 FROM information_schema.schemata WHERE schema_name = 'ai')
`).Scan(&exists); err != nil {
		t.Fatalf("checking AI schema existence: %v", err)
	}

	if !exists {
		t.Fatal("AI schema does not exist")
	}
}

func assertAIMigrationState(t *testing.T, database *sql.DB, wantVersion int) {
	t.Helper()

	var (
		version int
		dirty   bool
	)
	if err := database.QueryRowContext(
		t.Context(),
		"SELECT version, dirty FROM ai.schema_migrations",
	).Scan(&version, &dirty); err != nil {
		t.Fatalf("reading AI migration state: %v", err)
	}

	if version != wantVersion || dirty {
		t.Fatalf("AI migration state = (%d, %t), want (%d, false)", version, dirty, wantVersion)
	}
}

func assertAICatalogRows(t *testing.T, database *sql.DB, want int) {
	t.Helper()

	var count int
	if err := database.QueryRowContext(
		t.Context(),
		"SELECT count(*) FROM ai.schema_migration_catalog",
	).Scan(&count); err != nil {
		t.Fatalf("counting AI migration catalog rows: %v", err)
	}

	if count != want {
		t.Fatalf("AI migration catalog rows = %d, want %d", count, want)
	}
}

func assertAutoEmbeddingsProviders(
	t *testing.T,
	database *sql.DB,
	want map[string]sql.NullInt64,
) {
	t.Helper()

	rows, err := database.QueryContext(
		t.Context(),
		"SELECT name, provider, dimensions FROM ai.auto_embeddings_configuration",
	)
	if err != nil {
		t.Fatalf("reading auto embeddings configurations: %v", err)
	}
	defer rows.Close()

	got := make(map[string]sql.NullInt64)

	for rows.Next() {
		var (
			name, provider string
			dimensions     sql.NullInt64
		)
		if err := rows.Scan(&name, &provider, &dimensions); err != nil {
			t.Fatalf("scanning auto embeddings configuration: %v", err)
		}

		if provider != "openai" {
			t.Errorf("%s provider = %q, want openai", name, provider)
		}

		got[name] = dimensions
	}

	if err := rows.Err(); err != nil {
		t.Fatalf("iterating auto embeddings configurations: %v", err)
	}

	if !maps.Equal(got, want) {
		t.Errorf("dimensions = %v, want %v", got, want)
	}
}

func assertExtensionsInstalled(t *testing.T, database *sql.DB, extensions ...string) {
	t.Helper()

	var installed bool
	if err := database.QueryRowContext(t.Context(), `
SELECT count(*) = cardinality($1::text[])
FROM pg_extension
WHERE extname = ANY($1)
`, pq.Array(extensions)).Scan(&installed); err != nil {
		t.Fatalf("checking extensions %v: %v", extensions, err)
	}

	if !installed {
		t.Errorf("not all expected extensions are installed: %v", extensions)
	}
}

func realAIMigrationBundleThrough(t *testing.T, maximum uint) fstest.MapFS {
	t.Helper()

	entries, err := os.ReadDir("postgres")
	if err != nil {
		t.Fatalf("reading real AI migration directory: %v", err)
	}

	bundle := make(fstest.MapFS)
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}

		parsed, parseErr := source.Parse(entry.Name())
		if parseErr != nil {
			t.Fatalf("parsing real AI migration %q: %v", entry.Name(), parseErr)
		}

		if parsed.Version > maximum {
			continue
		}

		migrationPath := path.Join("postgres", entry.Name())

		body, readErr := fs.ReadFile(os.DirFS("."), migrationPath)
		if readErr != nil {
			t.Fatalf("reading real AI migration %q: %v", migrationPath, readErr)
		}

		bundle[migrationPath] = &fstest.MapFile{Data: body}
	}

	return bundle
}

func assertExactAIMigrationLockAvailable(t *testing.T, database *sql.DB) {
	t.Helper()

	connection, err := database.Conn(t.Context())
	if err != nil {
		t.Fatalf("acquiring lock probe connection: %v", err)
	}

	defer func() {
		if closeErr := connection.Close(); closeErr != nil {
			t.Errorf("closing lock probe connection: %v", closeErr)
		}
	}()

	var databaseName string
	if err := connection.QueryRowContext(t.Context(), "SELECT current_database()").
		Scan(&databaseName); err != nil {
		t.Fatalf("reading lock probe database name: %v", err)
	}

	identifier, err := migratedatabase.GenerateAdvisoryLockId(
		databaseName,
		"ai",
		postgres.DefaultMigrationsTable,
	)
	if err != nil {
		t.Fatalf("GenerateAdvisoryLockId() error = %v", err)
	}

	var acquired bool
	if err := connection.QueryRowContext(
		t.Context(),
		"SELECT pg_try_advisory_lock($1)",
		identifier,
	).Scan(&acquired); err != nil {
		t.Fatalf("trying exact AI migration lock: %v", err)
	}

	if !acquired {
		t.Fatal("exact AI migration lock remained held after migration")
	}

	var unlocked bool
	if err := connection.QueryRowContext(
		t.Context(),
		"SELECT pg_advisory_unlock($1)",
		identifier,
	).Scan(&unlocked); err != nil {
		t.Fatalf("releasing exact AI migration lock probe: %v", err)
	}

	if !unlocked {
		t.Fatal("lock probe did not hold the exact AI migration lock")
	}
}

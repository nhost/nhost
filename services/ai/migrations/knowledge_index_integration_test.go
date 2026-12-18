//go:build integration

package migrations_test

import (
	"context"
	"database/sql"
	"log/slog"
	"testing"
	"time"

	"github.com/nhost/nhost/services/ai/knowledge/index"
	"github.com/nhost/nhost/services/ai/knowledge/index/mock"
	"go.uber.org/mock/gomock"
)

func TestKnowledgeIndexRebuild(t *testing.T) {
	t.Parallel()
	db, dsn := openAIMigrationTestDatabase(t)
	executeAIMigrationSQL(t.Context(), t, db, "CREATE SCHEMA ai")
	migrateAIThrough(t, db, 13)
	executeAIMigrationSQL(t.Context(), t, db, `
INSERT INTO ai.knowledge_documents(content) VALUES ('before');
WITH u AS (INSERT INTO auth.users VALUES (gen_random_uuid()) RETURNING id)
INSERT INTO ai.knowledge_memories(user_id,content) SELECT id,'memory' FROM u`)
	applyLatestAI(t, dsn)
	backfillKnowledge(t, db, "before")

	migrateAIThrough(t, db, 13)
	assertKnowledgeSQL(t, db, `SELECT to_regclass('ai.knowledge_generation') IS NULL
  AND to_regclass('ai.knowledge_jobs') IS NULL AND to_regclass('ai.knowledge_passages') IS NULL
  AND to_regprocedure('ai.queue_knowledge_content()') IS NULL`)
	executeAIMigrationSQL(t.Context(), t, db, `UPDATE ai.knowledge_documents SET content='after'`)
	applyLatestAI(t, dsn)
	backfillKnowledge(t, db, "after")
	assertKnowledgeSQL(
		t,
		db,
		`SELECT content_version=2 FROM ai.knowledge_jobs WHERE source='document'`,
	)
	executeAIMigrationSQL(t.Context(), t, db, `TRUNCATE ai.knowledge_memories`)
	assertKnowledgeSQL(
		t,
		db,
		`SELECT count(*)=1 AND bool_and(source='document') FROM ai.knowledge_passages`,
	)
}

func backfillKnowledge(t *testing.T, db *sql.DB, document string) {
	t.Helper()
	assertKnowledgeSQL(t, db, `SELECT count(*)=2 AND bool_and(generation=0 AND lease IS NULL)
  AND NOT EXISTS(SELECT FROM ai.knowledge_passages) FROM ai.knowledge_jobs`)

	provider := mock.NewMockgenerator(gomock.NewController(t))
	for _, input := range []string{document, "memory"} {
		provider.EXPECT().
			EmbeddingsGenerate(gomock.Any(), input, "model", new(int64(2))).
			Return([]float64{1, 2}, nil)
	}

	i, err := index.New(
		db,
		provider,
		index.Config{Provider: "test", Model: "model", Dimensions: 2},
		"",
	)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)

	done := make(chan struct{})
	go func() {
		defer close(done)

		i.Run(ctx, slog.New(slog.DiscardHandler))
	}()

	defer func() { cancel(); <-done }()

	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()

	for {
		select {
		case <-ctx.Done():
			t.Fatal("timed out rebuilding Knowledge index")
		case <-tick.C:
			var n int
			if err := db.QueryRowContext(ctx, `SELECT count(*) FROM ai.knowledge_passages`).
				Scan(&n); err != nil {
				t.Fatal(err)
			}

			if n == 2 {
				return
			}
		}
	}
}

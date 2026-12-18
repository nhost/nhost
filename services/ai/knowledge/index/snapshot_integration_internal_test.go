//go:build integration

package index

import (
	"database/sql"
	"log/slog"
	"os"
	"testing"

	"github.com/nhost/nhost/internal/lib/pgmigrate"
	"github.com/nhost/nhost/services/ai/knowledge/knowledgetest"
)

func TestKnowledgeIndexSnapshot(t *testing.T) {
	t.Parallel()
	db := knowledgetest.New(t).DB
	exec := func(query string, args ...any) {
		t.Helper()

		if _, err := db.ExecContext(t.Context(), query, args...); err != nil {
			t.Fatal(err)
		}
	}

	exec(`CREATE SCHEMA ai; CREATE SCHEMA auth; CREATE TABLE auth.users(id uuid PRIMARY KEY)`)

	if err := pgmigrate.Migrate(t.Context(), slog.New(slog.DiscardHandler), db,
		os.DirFS("../../migrations"), "postgres", "ai"); err != nil {
		t.Fatal(err)
	}

	i := &Index{db: db, config: Config{Dimensions: 2}}
	if err := i.activate(t.Context()); err != nil {
		t.Fatal(err)
	}

	// Saturate the entire cache with documents and split a two-passage parent
	// at the document boundary. Memories must still have their own budget.
	limit := passageLimits(2)["document"]

	exec(`INSERT INTO ai.knowledge_jobs (source,id,content_version,generation,ready_at,digest)
 SELECT 'document',gen_random_uuid(),1,1,NULL,sha256('doc') FROM generate_series(1,$1)`, maxPassages+1)
	exec(`INSERT INTO ai.knowledge_jobs (source,id,content_version,generation,ready_at,digest)
 VALUES ('memory',gen_random_uuid(),1,1,NULL,sha256('note'));
INSERT INTO ai.knowledge_passages (source,id,byte_start,byte_end,embedding)
 SELECT source,id,0,2048,ARRAY[1,2] FROM ai.knowledge_jobs`)
	exec(`INSERT INTO ai.knowledge_passages (source,id,byte_start,byte_end,embedding)
 SELECT source,id,1792,3000,ARRAY[3,4] FROM ai.knowledge_jobs WHERE source='document'
 ORDER BY id OFFSET $1 LIMIT 1`, limit-1)

	refresh := func() map[string]*partition {
		t.Helper()

		if err := i.refresh(t.Context()); err != nil {
			t.Fatal(err)
		}

		return i.current.Load().sources
	}

	first := refresh()
	if len(first["document"].entries) != int(limit)-1 || len(first["memory"].entries) != 1 {
		t.Fatal("expected complete documents and a reserved memory slot")
	}

	// Changes beyond the bounded prefix must not trigger vector transfer either.
	exec(`UPDATE ai.knowledge_jobs SET content_version=2 WHERE id=(
 SELECT id FROM ai.knowledge_jobs WHERE source='document' ORDER BY id DESC LIMIT 1)`)
	withoutVectorReads(t, db, func() {
		next := refresh()
		if first["document"] != next["document"] || first["memory"] != next["memory"] {
			t.Fatal("reloaded an unchanged partition")
		}
	})

	exec(`UPDATE ai.knowledge_jobs SET digest=sha256('replacement') WHERE source='memory'`)

	next := refresh()
	if first["document"] != next["document"] || first["memory"] == next["memory"] {
		t.Fatal("expected only the changed partition to reload")
	}
}

func withoutVectorReads(t *testing.T, db *sql.DB, check func()) {
	t.Helper()

	tx, err := db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := tx.Rollback(); err != nil {
			t.Error(err)
		}
	}()

	if _, err := tx.ExecContext(
		t.Context(),
		`LOCK ai.knowledge_passages IN ACCESS EXCLUSIVE MODE`,
	); err != nil {
		t.Fatal(err)
	}

	check()
}

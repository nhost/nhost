//go:build integration

package index_test

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/go-cmp/cmp"
	"github.com/google/uuid"
	"github.com/nhost/nhost/internal/lib/pgmigrate"
	"github.com/nhost/nhost/services/ai/knowledge/index"
	"github.com/nhost/nhost/services/ai/knowledge/knowledgetest"
)

// Keep provider requests in flight across actual concurrent database writes.
type request struct {
	input      string
	model      string
	dimensions int64
	answer     chan []float64
}

type provider chan request

func (calls provider) EmbeddingsGenerate(
	ctx context.Context,
	input, model string,
	dimensions *int64,
) ([]float64, error) {
	r := request{input, model, *dimensions, make(chan []float64, 1)}
	select {
	case calls <- r:
	case <-ctx.Done():
		return nil, fmt.Errorf("provider canceled: %w", ctx.Err())
	}

	select {
	case v := <-r.answer:
		if v == nil {
			return nil, io.ErrUnexpectedEOF
		}

		return v, nil
	case <-ctx.Done():
		return nil, fmt.Errorf("provider canceled: %w", ctx.Err())
	}
}

func (calls provider) next(t *testing.T, model string) request {
	t.Helper()

	select {
	case r := <-calls:
		if r.model != model || r.dimensions != 2 || !utf8.ValidString(r.input) ||
			len(r.input) > 2048 {
			t.Fatalf(
				"unexpected provider call: model %q, dimensions %d, bytes %d",
				r.model,
				r.dimensions,
				len(r.input),
			)
		}

		return r
	case <-time.After(6 * time.Second):
		t.Fatal("expected provider call")
		return request{}
	}
}

type logSink chan string

func (s logSink) Write(line []byte) (int, error) {
	select {
	case s <- string(line):
	default:
	}

	return len(line), nil
}

func (calls provider) start(
	t *testing.T,
	db *sql.DB,
	model string,
	logs io.Writer,
) (*index.Index, func()) {
	t.Helper()

	i, err := index.New(db, calls, index.Config{Provider: "test", Model: model, Dimensions: 2}, "")
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(t.Context())

	done := make(chan struct{})
	go func() {
		defer close(done)

		i.Run(ctx, slog.New(slog.NewTextHandler(logs, nil)))
	}()

	stop := func() {
		cancel()

		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Error("worker did not shut down")
		}
	}
	t.Cleanup(stop)

	return i, stop
}

func execute(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()

	if _, err := db.ExecContext(t.Context(), query, args...); err != nil {
		t.Fatal(err)
	}
}

func eventually(t *testing.T, condition func() bool) {
	t.Helper()

	deadline := time.After(8 * time.Second)

	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()

	for !condition() {
		select {
		case <-tick.C:
		case <-deadline:
			t.Fatal("expected index state not reached")
		}
	}
}

func waitSQL(t *testing.T, db *sql.DB, query string) {
	t.Helper()
	eventually(t, func() bool {
		var ok bool
		if err := db.QueryRowContext(t.Context(), query).Scan(&ok); err != nil {
			t.Fatal(err)
		}

		return ok
	})
}

func migrateIndex(t *testing.T, db *sql.DB) {
	t.Helper()
	execute(
		t,
		db,
		`CREATE SCHEMA ai; CREATE SCHEMA auth; CREATE TABLE auth.users(id uuid PRIMARY KEY)`,
	)

	if err := pgmigrate.Migrate(
		t.Context(),
		slog.New(slog.DiscardHandler),
		db,
		os.DirFS("../../migrations"),
		"postgres",
		"ai",
	); err != nil {
		t.Fatal(err)
	}
}

func TestKnowledgeIndex(t *testing.T) {
	t.Parallel()
	db := knowledgetest.New(t).DB
	migrateIndex(t, db)

	// The same ID in each source must be independent.
	id := uuid.NewString()
	text := strings.Repeat("a€🌍", 400) + "☃"
	execute(t, db, `INSERT INTO ai.knowledge_documents(id,content) VALUES ($1,$2)`, id, text)

	calls := make(provider)
	want := calls.checkReplicas(t, db, id, text)
	calls.checkGenerationSwitch(t, db, id, text, want)
	calls.checkRecovery(t, db, id)
}

func (calls provider) checkReplicas(t *testing.T, db *sql.DB, id, text string) []index.Passage {
	t.Helper()
	first, stopFirst := calls.start(t, db, "a", io.Discard)

	held := calls.next(t, "a")
	if !strings.HasPrefix(text, held.input) || len(held.input) != 2048 {
		t.Fatal("expected first document window")
	}

	execute(t, db, `WITH u AS (INSERT INTO auth.users VALUES (gen_random_uuid()) RETURNING id)
INSERT INTO ai.knowledge_memories(id, user_id, content) SELECT $1,id,'remember' FROM u`, id)
	second, stopSecond := calls.start(t, db, "a", io.Discard)

	memory := calls.next(t, "a")
	if memory.input != "remember" {
		t.Fatal("second worker stole a live lease")
	}

	memory.answer <- []float64{1, 2}

	waitSQL(t, db, `SELECT ready_at IS NULL FROM ai.knowledge_jobs WHERE source='memory'`)

	// Simulate the first process stalling beyond its lease. The old response
	// cannot publish or advance the replacement worker's cursor.
	execute(t, db, `UPDATE ai.knowledge_jobs SET ready_at=now() WHERE source='document'`)

	reclaimed := calls.next(t, "a")
	if reclaimed.input != held.input {
		t.Fatal("reclaimed wrong window")
	}

	held.answer <- []float64{42, 42}

	reclaimed.answer <- nil

	waitSQL(t, db, `SELECT failures=1 AND lease IS NULL AND ready_at>now() AND byte_start=0
 AND NOT EXISTS (SELECT FROM ai.knowledge_passages WHERE source='document')
 FROM ai.knowledge_jobs WHERE source='document'`)

	retry := calls.next(t, "a")
	if retry.input != held.input {
		t.Fatal("retry skipped failed passage")
	}

	retry.answer <- []float64{3, 4}

	tail := calls.next(t, "a")
	if tail.input != text[1792:] {
		t.Fatal("expected final overlapping window")
	}

	tail.answer <- []float64{5, 6}

	want := []index.Passage{
		{Start: 0, End: 2048, Vector: []float32{3, 4}},
		{Start: 1792, End: len(text), Vector: []float32{5, 6}},
	}

	digest := sha256.Sum256([]byte(text))
	for _, replica := range []*index.Index{first, second} {
		eventually(
			t,
			func() bool { return cmp.Equal(want, replica.Lookup("document", id, 1, digest)) },
		)

		if replica.Lookup("document", id, 2, digest) != nil ||
			replica.Lookup("memory", id, 1, digest) != nil ||
			replica.Lookup("document", id, 1, sha256.Sum256(nil)) != nil ||
			len(replica.Lookup("memory", id, 1, sha256.Sum256([]byte("remember")))) != 1 {
			t.Fatal("snapshot key mismatch")
		}

		replica.Lookup("document", id, 1, digest)[0].Vector[0] = 100
		if !cmp.Equal(want, replica.Lookup("document", id, 1, digest)) {
			t.Fatal("lookup mutated shared snapshot")
		}
	}

	stopFirst()
	stopSecond()

	return want
}

func (calls provider) checkQuery(t *testing.T, replica *index.Index, id, text string) *index.Query {
	t.Helper()

	query := replica.Query("refund")
	if !query.Current() {
		t.Fatal("expected active generation")
	}

	// No provider call should start for a stale version, a masked field,
	// or another parent with the same ID.
	for _, tc := range []struct {
		source  string
		version int64
		content string
	}{
		{"document", 2, text},
		{"document", 1, text[:len(text)-3]},
		{"memory", 1, text},
	} {
		if _, _, _, ok := query.Best(t.Context(), tc.source, id, tc.version, tc.content); ok {
			t.Fatal("stale or masked result")
		}
	}

	// Only the first eligible parent may trigger the request's embedding.
	done := make(chan struct{})
	go func() {
		defer close(done)

		for range 2 {
			start, end, _, ok := query.Best(t.Context(), "document", id, 1, text)
			if !ok || start != 1792 || end != len(text) {
				t.Error("expected the last passage to rank first")
			}
		}
	}()

	r := calls.next(t, "a")
	if r.input != "refund" {
		t.Fatal("expected the query, not parent content")
	}

	r.answer <- []float64{5, 6}

	<-done

	return query
}

func (calls provider) checkGenerationSwitch(
	t *testing.T,
	db *sql.DB,
	id, text string,
	want []index.Passage,
) {
	t.Helper()

	digest := sha256.Sum256([]byte(text))
	logs := make(logSink, 4)
	restarted, stop := calls.start(t, db, "a", logs)
	eventually(
		t,
		func() bool { return cmp.Equal(want, restarted.Lookup("document", id, 1, digest)) },
	)

	query := calls.checkQuery(t, restarted, id, text)

	execute(t, db, `DELETE FROM auth.users; UPDATE ai.knowledge_documents SET content='edit'`)

	edited := calls.next(t, "a")
	if edited.input != "edit" {
		t.Fatal("restart re-embedded unchanged rows")
	}

	waitSQL(
		t,
		db,
		`SELECT NOT EXISTS(SELECT FROM ai.knowledge_passages) AND NOT EXISTS(SELECT FROM ai.knowledge_jobs WHERE source='memory')`,
	)
	execute(t, db, `UPDATE ai.knowledge_documents SET content='new'`)

	edited.answer <- []float64{7, 8}

	newer := calls.next(t, "a")
	if newer.input != "new" {
		t.Fatal("edit did not revoke in-flight lease")
	}

	// A generation change takes over immediately, without waiting for the old
	// worker or letting it publish, even with identical output dimensions.
	var original []byte
	if err := db.QueryRowContext(t.Context(), `SELECT fingerprint FROM ai.knowledge_generation`).
		Scan(&original); err != nil {
		t.Fatal(err)
	}

	_, stopReplacement := calls.start(t, db, "b", io.Discard)
	replacement := calls.next(t, "b")

	newer.answer <- []float64{9, 9}

	replacement.answer <- []float64{10, 11}

	waitSQL(t, db, `SELECT count(*)=1 AND bool_and(embedding=ARRAY[10,11]::real[])
 FROM ai.knowledge_passages JOIN ai.knowledge_jobs USING(source,id) WHERE content_version=3 AND generation=2`)
	stopReplacement()
	calls.checkReactivation(t, db, id, restarted, logs, original)

	if query.Current() || restarted.Lookup("document", id, 1, digest) != nil {
		t.Fatal("replica retained a snapshot from a previous generation")
	}

	stop()
}

func (calls provider) checkReactivation(
	t *testing.T,
	db *sql.DB,
	id string,
	replica *index.Index,
	logs logSink,
	original []byte,
) {
	t.Helper()

	select {
	case message := <-logs:
		if !strings.Contains(message, "level=WARN") ||
			!strings.Contains(message, "configuration mismatch") {
			t.Fatal("expected configuration mismatch warning")
		}
	case <-time.After(8 * time.Second):
		t.Fatal("replica did not warn after a generation switch")
	}

	// Simulate restoring the original configuration after an aborted rollout.
	// Only the existing replica is running; it must not select a generation itself.
	waitSQL(t, db, `SELECT generation=2 FROM ai.knowledge_generation`)
	execute(t, db, `UPDATE ai.knowledge_generation SET fingerprint=$1, generation=3`, original)

	rebuilt := calls.next(t, "a")
	if rebuilt.input != "new" {
		t.Fatal("replica rebuilt stale content")
	}

	rebuilt.answer <- []float64{12, 14}

	digest := sha256.Sum256([]byte("new"))
	want := []index.Passage{{Start: 0, End: 3, Vector: []float32{12, 14}}}
	eventually(t, func() bool { return cmp.Equal(want, replica.Lookup("document", id, 3, digest)) })
	waitSQL(t, db, `SELECT generation=3 FROM ai.knowledge_generation`)
}

func (calls provider) checkRecovery(t *testing.T, db *sql.DB, id string) {
	t.Helper()
	// Rebuild already completed rows and delete during the provider call.
	_, stopThird := calls.start(t, db, "c", io.Discard)
	latest := calls.next(t, "c")
	waitSQL(t, db, `SELECT NOT EXISTS (SELECT FROM ai.knowledge_passages)`)
	execute(t, db, `DELETE FROM ai.knowledge_documents`)

	latest.answer <- []float64{12, 13}

	execute(t, db, `INSERT INTO ai.knowledge_documents(id,content)
 VALUES ($1, repeat('x', 2048) || repeat('y', 1048576-2048))`, id)

	reused := calls.next(t, "c")
	if reused.input != strings.Repeat("x", 2048) {
		t.Fatal("unexpected reused ID text")
	}

	waitSQL(t, db, `SELECT NOT EXISTS (SELECT FROM ai.knowledge_passages)`)

	reused.answer <- []float64{1, 2}

	interrupted := calls.next(t, "c")

	stopThird()

	// A crash costs at most one passage, even for the largest document.
	execute(t, db, `UPDATE ai.knowledge_jobs SET ready_at=now() WHERE lease IS NOT NULL`)
	_, stopResumed := calls.start(t, db, "c", io.Discard)

	resumed := calls.next(t, "c")
	if resumed.input != interrupted.input || !strings.HasSuffix(resumed.input, "y") {
		t.Fatal("restart lost in-progress passage or repeated completed work")
	}

	waitSQL(t, db, `SELECT count(*)=1 AND bool_and(byte_start=0 AND byte_end=2048)
 FROM ai.knowledge_passages`)
	stopResumed()
}

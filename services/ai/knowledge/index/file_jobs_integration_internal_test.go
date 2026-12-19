//go:build integration

package index

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"
	"github.com/nhost/nhost/internal/lib/pgmigrate"
	"github.com/nhost/nhost/services/ai/knowledge/knowledgetest"
)

type fileResponse func(*http.Request) (*http.Response, error)

func (r fileResponse) Do(req *http.Request) (*http.Response, error) {
	return r(req)
}

func TestKnowledgeFilePermissionsPool(t *testing.T) {
	t.Parallel()

	// Hold the only connection so Stats counts each verification reaching SQL.
	db := knowledgetest.New(t).DB
	db.SetMaxOpenConns(1)

	conn, err := db.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	worker, err := NewFiles(db, "https://storage.invalid", "worker")
	if err != nil {
		t.Fatal(err)
	}

	synctest.Test(t, func(t *testing.T) {
		const body = "hello"

		v := FileVersion{
			ID: uuid.NewString(), Uploaded: true, Size: len(body), Updated: time.Now(),
			ETag: fileETag([]byte(body)), MIME: "text/plain",
		}
		reader := worker.Reader()
		downloads := make(chan struct{}, 3)
		reader.http = fileResponse(func(*http.Request) (*http.Response, error) {
			downloads <- struct{}{}

			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Etag": {v.ETag}, "Content-Type": {v.MIME}},
				Body:       io.NopCloser(strings.NewReader(body)),
			}, nil
		})

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		for range cap(downloads) {
			go func() {
				text, err := reader.Read(ctx, nil, v)
				if text != "" || !errors.Is(err, errFileDownload) {
					t.Error("canceled verification did not fail closed")
				}
			}()
		}

		synctest.Wait()

		if len(downloads) != 3 || db.Stats().WaitCount != 2 {
			t.Error("expected three downloads but only two database checks")
		}

		cancel()
		synctest.Wait()

		if len(reader.checks) != 0 {
			t.Error("canceled checks held verification slots")
		}
	})
}

func TestKnowledgeFileLifecycle(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db := knowledgetest.New(t).DB
	exec := func(query string, args ...any) {
		t.Helper()

		if _, err := db.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	check := func(query string) {
		t.Helper()

		var ok bool
		if err := db.QueryRowContext(ctx, query).Scan(&ok); err != nil || !ok {
			t.Fatalf("%s: %v", query, err)
		}
	}

	exec(`CREATE SCHEMA ai; CREATE SCHEMA auth; CREATE TABLE auth.users(id uuid PRIMARY KEY)`)

	if err := pgmigrate.Migrate(ctx, slog.New(slog.DiscardHandler), db,
		os.DirFS("../../migrations"), "postgres", "ai"); err != nil {
		t.Fatal(err)
	}

	const original = "first"

	body := original

	var duringGET func()

	worker := &Files{db: db, endpoint: "https://storage.invalid/v1", secret: "test"}
	worker.http = fileResponse(func(req *http.Request) (*http.Response, error) {
		if req.Header.Get("X-Hasura-Admin-Secret") != worker.secret ||
			req.Method != http.MethodGet {
			t.Fatal("unexpected download request")
		}

		if duringGET != nil {
			before := duringGET
			duringGET = nil

			before()
		}

		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(body)),
			Header: http.Header{
				"Etag":         {req.Header.Get("If-Match")},
				"Content-Type": {"text/markdown"},
			},
		}, nil
	})
	activate := func(f *Files) {
		t.Helper()

		if err := f.activate(ctx); err != nil {
			t.Fatal(err)
		}
	}
	scan := func() {
		t.Helper()

		if err := worker.reconcile(ctx); err != nil {
			t.Fatal(err)
		}
	}
	step := func(wantWork bool, wantErr error) {
		t.Helper()

		if worked, err := worker.step(ctx); worked != wantWork || !errors.Is(err, wantErr) {
			t.Fatalf("work=%t error=%v", worked, err)
		}
	}

	activate(worker)
	exec(`CREATE SCHEMA storage;
CREATE TABLE storage.files (id uuid PRIMARY KEY DEFAULT gen_random_uuid(), updated_at timestamptz DEFAULT now(),
  etag text, mime_type text DEFAULT 'text/markdown', size integer DEFAULT 5, is_uploaded boolean DEFAULT true);
INSERT INTO storage.files (is_uploaded) VALUES (false)`)
	scan()
	check(`SELECT NOT EXISTS (SELECT FROM ai.knowledge_file_jobs)`)
	exec(`UPDATE storage.files SET is_uploaded=true, etag=$1`, fileETag([]byte(original)))
	scan()

	// A replacement can change the object before Storage updates its metadata.
	body = "other"

	step(true, errFileChecksum)
	check(
		`SELECT failures=1 AND ready_at>now() AND lease IS NULL AND content IS NULL FROM ai.knowledge_file_jobs`,
	)
	scan()
	step(false, nil)
	exec(`UPDATE ai.knowledge_file_jobs SET ready_at=now()`)

	// Never rely on the poller noticing the edit before the download finishes.
	body = original
	duringGET = func() { exec(`UPDATE storage.files SET etag=$1`, fileETag([]byte("other"))) }

	step(true, nil)
	check(`SELECT content IS NULL FROM ai.knowledge_file_jobs`)
	scan()

	body = "other"
	duringGET = func() {
		step(false, nil) // A second replica cannot take a live lease.
		exec(`UPDATE ai.knowledge_file_jobs SET ready_at=now()`)

		body = original

		step(true, errFileChecksum)

		body = "other"
	}

	step(true, nil)
	// The expired download succeeded but cannot overwrite its successor's retry.
	check(`SELECT content IS NULL AND failures=1 AND lease IS NULL FROM ai.knowledge_file_jobs`)
	exec(`UPDATE ai.knowledge_file_jobs SET ready_at=now()`)
	step(true, nil)
	check(`SELECT content='other' AND failures=0 AND ready_at IS NULL FROM ai.knowledge_file_jobs`)

	// Restart, switch generation while leased, then restart on the new endpoint.
	activate(worker)
	scan()
	step(false, nil)
	exec(`UPDATE storage.files SET updated_at=clock_timestamp()`)
	scan()

	replacement := *worker
	replacement.fingerprint[0]++
	duringGET = func() { activate(&replacement) }

	step(true, nil)
	check(`SELECT content IS NULL FROM ai.knowledge_file_jobs`)
	scan()
	step(false, nil)

	worker = &replacement

	scan()
	step(true, nil)
	check(`SELECT content='other' AND generation=2 FROM ai.knowledge_file_jobs`)

	exec(`UPDATE ai.knowledge_file_generation SET extractor=0`)
	activate(worker)
	scan()
	check(`SELECT content IS NULL AND generation=3 FROM ai.knowledge_file_jobs`)

	duringGET = func() { exec(`UPDATE storage.files SET is_uploaded=false`) }

	step(true, nil)
	check(`SELECT content IS NULL FROM ai.knowledge_file_jobs`)
	scan()
	check(`SELECT NOT EXISTS (SELECT FROM ai.knowledge_file_jobs)`)
	exec(`UPDATE storage.files SET is_uploaded=true`)
	scan()

	duringGET = func() { exec(`DELETE FROM storage.files`) }

	step(true, nil)
	check(`SELECT content IS NULL FROM ai.knowledge_file_jobs`)
	scan()
	check(`SELECT NOT EXISTS (SELECT FROM ai.knowledge_file_jobs)`)

	exec(`INSERT INTO storage.files (etag,mime_type,size) VALUES
  (NULL,'text/plain',5), ('opaque','text/plain',5), ($1,'application/pdf',5),
  ($1,'text/plain',0), ($1,'text/plain',1048577)`, fileETag([]byte(body)))
	scan()
	check(`SELECT NOT EXISTS (SELECT FROM ai.knowledge_file_jobs)`)
	exec(
		`INSERT INTO storage.files (etag) SELECT $1 FROM generate_series(1,150)`,
		fileETag([]byte(body)),
	)
	scan()
	check(`SELECT count(*) BETWEEN 1 AND 128 FROM ai.knowledge_file_jobs`)
	scan()
	check(`SELECT count(*)=150 FROM ai.knowledge_file_jobs`)
	exec(`TRUNCATE storage.files`)
	scan()
	scan()
	check(`SELECT NOT EXISTS (SELECT FROM ai.knowledge_file_jobs)`)

	// A prolonged outage must not exhaust the budget for complete downloads.
	exec(`INSERT INTO storage.files (etag) VALUES ($1)`, fileETag([]byte(original)))
	scan()

	download := worker.http
	worker.http = fileResponse(func(*http.Request) (*http.Response, error) {
		return nil, io.ErrUnexpectedEOF
	})

	for range maxFileMismatches + 1 {
		step(true, errFileDownload)
		check(`SELECT mismatches=0 AND ready_at>now() AND content IS NULL AND digest IS NULL
FROM ai.knowledge_file_jobs`)
		exec(`UPDATE ai.knowledge_file_jobs SET ready_at=now()`)
	}

	worker.http = download
	exhaust := func() {
		t.Helper()

		for range maxFileMismatches {
			step(true, errFileChecksum)
			exec(`UPDATE ai.knowledge_file_jobs SET ready_at=now() WHERE ready_at IS NOT NULL`)
		}

		activate(worker)
		scan()
		step(false, nil)
		check(`SELECT ready_at IS NULL AND lease IS NULL AND content IS NULL AND digest IS NULL
FROM ai.knowledge_file_jobs`)
	}
	exhaust()
	exec(`UPDATE storage.files SET etag=$1`, fileETag([]byte(body)))
	scan()
	check(`SELECT mismatches=0 AND failures=0 FROM ai.knowledge_file_jobs`)
	step(true, nil)
	check(`SELECT content='other' FROM ai.knowledge_file_jobs`)

	body = original

	exec(`UPDATE storage.files SET updated_at=clock_timestamp()`)
	scan()
	exhaust()
	exec(`UPDATE ai.knowledge_file_generation SET extractor=0`)
	activate(worker)
	scan()
	check(`SELECT mismatches=0 AND failures=0 FROM ai.knowledge_file_jobs`)

	body = "other"

	step(true, nil)
	check(`SELECT content='other' FROM ai.knowledge_file_jobs`)
}

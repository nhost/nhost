//go:build integration

package index_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/nhost/nhost/services/ai/knowledge/index"
	"github.com/nhost/nhost/services/ai/knowledge/knowledgetest"
)

// Storage owns its default Hasura source. Mirror just this run's upload into
// the disposable database so the real worker never indexes other local files.
func TestKnowledgeFileLifecycleStorage(t *testing.T) {
	t.Parallel()
	fixture := knowledgetest.New(t)
	db := fixture.DB
	migrateIndex(t, db)
	execute(t, db, `CREATE SCHEMA storage;
CREATE TABLE storage.files (id uuid PRIMARY KEY, updated_at timestamptz NOT NULL,
  etag text, mime_type text, size integer, is_uploaded boolean)`)

	headers := fixture.AdminHeaders()
	file := fixture.UploadText(t, "sample text")
	execute(t, db, `INSERT INTO storage.files VALUES ($1,$2,$3,$4,$5,$6)`,
		file.ID, file.UpdatedAt, file.ETag, file.MIME, file.Size, file.Uploaded)

	worker, err := index.NewFiles(
		db,
		knowledgetest.StorageAPI+"/",
		headers.Get("X-Hasura-Admin-Secret"),
	)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(t.Context())

	done := make(chan struct{})
	go func() {
		defer close(done)

		worker.Run(ctx, slog.New(slog.DiscardHandler))
	}()

	defer func() {
		cancel()

		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Error("file worker failed to shut down")
		}
	}()

	waitSQL(t, db, `SELECT count(*)=1 AND bool_and(content='sample text' AND
  digest=sha256(convert_to(content,'UTF8')) AND ready_at IS NULL AND lease IS NULL)
FROM ai.knowledge_file_jobs WHERE content IS NOT NULL`)
	execute(t, db, `DELETE FROM storage.files`)
	waitSQL(t, db, `SELECT NOT EXISTS (SELECT FROM ai.knowledge_file_jobs)`)
}

// Change the authoritative row or generation after Storage has checked access,
// before its successful response reaches the caller's verification query.
func TestKnowledgeFilePermissionsRace(t *testing.T) {
	t.Parallel()
	db := knowledgetest.New(t).DB
	migrateIndex(t, db)
	execute(t, db, `CREATE SCHEMA storage;
CREATE TABLE storage.files (id uuid PRIMARY KEY, updated_at timestamptz NOT NULL,
  etag text, mime_type text, size integer, is_uploaded boolean)`)

	v := helloVersion()
	changes := map[string]string{
		"current":    "SELECT 1",
		"pending":    "UPDATE storage.files SET is_uploaded=false",
		"replaced":   "UPDATE storage.files SET updated_at=updated_at+interval '1 second'",
		"deleted":    "DELETE FROM storage.files",
		"generation": "UPDATE ai.knowledge_file_generation SET generation=generation+1",
		"digest":     "UPDATE ai.knowledge_file_jobs SET digest=sha256('wrong')",
		"text":       "UPDATE ai.knowledge_file_jobs SET content='other'",
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := db.ExecContext(
			r.Context(),
			changes[r.Header.Get("X-Hasura-Role")],
		); err != nil {
			t.Error(err)
		}

		w.Header().Set("ETag", v.ETag)
		w.Header().Set("Content-Type", v.MIME)

		if _, err := io.WriteString(w, "hello"); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()

	files, err := index.NewFiles(db, server.URL, "worker")
	if err != nil {
		t.Fatal(err)
	}

	reader := files.Reader()

	fingerprint := sha256.Sum256([]byte(server.URL))
	for name := range changes {
		execute(t, db, `TRUNCATE storage.files,ai.knowledge_file_generation,ai.knowledge_file_jobs`)
		execute(
			t,
			db,
			`INSERT INTO ai.knowledge_file_generation(extractor,endpoint) VALUES (1,$1)`,
			fingerprint[:],
		)
		execute(
			t,
			db,
			`INSERT INTO storage.files VALUES ($1,$2,$3,$4,$5,true)`,
			v.ID,
			v.Updated,
			v.ETag,
			v.MIME,
			v.Size,
		)
		execute(
			t,
			db,
			`INSERT INTO ai.knowledge_file_jobs(id,generation,updated_at,etag,mime_type,size,content,digest,ready_at)
SELECT id,1,updated_at,etag,mime_type,size,'hello',sha256('hello'),NULL FROM storage.files`,
		)

		got, err := reader.Read(t.Context(), http.Header{"X-Hasura-Role": {name}}, v)
		if name == "current" {
			if got != "hello" || err != nil {
				t.Fatalf("current version rejected: %v", err)
			}
		} else if got != "" || !errors.Is(err, index.ErrFilePending) {
			t.Fatalf("%s: stale version not rejected: %v", name, err)
		}
	}
}

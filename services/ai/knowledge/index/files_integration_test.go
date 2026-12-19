//go:build integration

package index_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/nhost/nhost/services/ai/knowledge/index"
	"github.com/nhost/nhost/services/ai/knowledge/knowledgetest"
)

const storageAPI = "http://127.0.0.1:8000/v1"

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
	file := uploadText(t, headers)
	execute(t, db, `INSERT INTO storage.files VALUES ($1,$2,$3,$4,$5,$6)`,
		file.ID, file.UpdatedAt, file.ETag, file.MIME, file.Size, file.Uploaded)

	worker, err := index.NewFiles(db, storageAPI+"/", headers.Get("X-Hasura-Admin-Secret"))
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

type uploadedFile struct {
	ID        uuid.UUID `json:"id"`
	UpdatedAt time.Time `json:"updatedAt"`
	ETag      string    `json:"etag"`
	MIME      string    `json:"mimeType"`
	Size      int       `json:"size"`
	Uploaded  bool      `json:"isUploaded"`
}

func uploadText(t *testing.T, headers http.Header) uploadedFile {
	t.Helper()

	var body bytes.Buffer

	form := multipart.NewWriter(&body)

	part, err := form.CreateFormFile("file[]", "sample.txt")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := io.WriteString(part, "sample text"); err != nil {
		t.Fatal(err)
	}

	if err := form.Close(); err != nil {
		t.Fatal(err)
	}

	client := &http.Client{
		Timeout:       10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}

	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, storageAPI+"/files", &body)
	if err != nil {
		t.Fatal(err)
	}

	req.Header = headers.Clone()
	req.Header.Set("Content-Type", form.FormDataContentType())

	resp, err := client.Do(req)
	if err != nil {
		t.Fatal("connecting to ai-dev Storage")
	}
	defer resp.Body.Close()

	var upload struct {
		Files []uploadedFile `json:"processedFiles"`
	}
	if resp.StatusCode != http.StatusCreated || json.NewDecoder(resp.Body).Decode(&upload) != nil ||
		len(upload.Files) != 1 || upload.Files[0].ID == uuid.Nil {
		t.Fatalf("ai-dev upload failed (HTTP %d); check Storage and MinIO", resp.StatusCode)
	}

	file := upload.Files[0]
	t.Cleanup(func() {
		req, err := http.NewRequestWithContext(
			context.WithoutCancel(t.Context()),
			http.MethodDelete,
			storageAPI+"/files/"+file.ID.String(),
			nil,
		)
		if err != nil {
			t.Error(err)
			return
		}

		req.Header = headers.Clone()

		res, err := client.Do(req)
		if err != nil {
			t.Error("removing ai-dev upload")
			return
		}
		defer res.Body.Close()

		if res.StatusCode != http.StatusNoContent {
			t.Errorf("deleting ai-dev upload: HTTP %d", res.StatusCode)
		}
	})

	return file
}

//go:build integration

package knowledgetest

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
)

// StorageAPI is the local ai-dev service, never an ambient Storage endpoint.
const StorageAPI = "http://127.0.0.1:8000/v1"

// Upload holds metadata for one test-owned Storage object.
type Upload struct {
	ID        uuid.UUID `json:"id"`
	UpdatedAt time.Time `json:"updatedAt"`
	ETag      string    `json:"etag"`
	MIME      string    `json:"mimeType"`
	Size      int       `json:"size"`
	Uploaded  bool      `json:"isUploaded"`
	deleted   bool
}

// StorageRequest sends a bounded request to ai-dev; the caller closes the body.
func StorageRequest(
	t *testing.T,
	headers http.Header,
	method, path string,
	body io.Reader,
) *http.Response {
	t.Helper()

	client := &http.Client{
		Transport:     http.DefaultTransport,
		Jar:           nil,
		Timeout:       fixtureTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}

	req, err := http.NewRequestWithContext(
		context.WithoutCancel(t.Context()),
		method,
		StorageAPI+path,
		body,
	)
	if err != nil {
		t.Fatal(err)
	}

	req.Header = headers.Clone()

	resp, err := client.Do(req)
	if err != nil {
		t.Fatal("connecting to ai-dev Storage")
	}

	return resp
}

func (f *Fixture) upload(t *testing.T, id uuid.UUID, text string) *http.Response {
	t.Helper()

	field, method, path := "file[]", http.MethodPost, "/files"
	if id != uuid.Nil {
		field, method, path = "file", http.MethodPut, "/files/"+id.String()
	}

	var body bytes.Buffer

	form := multipart.NewWriter(&body)

	part, err := form.CreateFormFile(field, "sample.txt")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := io.WriteString(part, text); err != nil {
		t.Fatal(err)
	}

	if err := form.Close(); err != nil {
		t.Fatal(err)
	}

	h := f.AdminHeaders()
	h.Set("Content-Type", form.FormDataContentType())

	return StorageRequest(t, h, method, path, &body)
}

// UploadText creates a file and removes it before the fixture releases the metadata lock.
func (f *Fixture) UploadText(t *testing.T, text string) *Upload {
	t.Helper()

	resp := f.upload(t, uuid.Nil, text)
	defer resp.Body.Close()

	var upload struct {
		Files []Upload `json:"processedFiles"`
	}
	if resp.StatusCode != http.StatusCreated || json.NewDecoder(resp.Body).Decode(&upload) != nil ||
		len(upload.Files) != 1 ||
		upload.Files[0].ID == uuid.Nil {
		t.Fatalf("ai-dev upload failed (HTTP %d); check Storage and MinIO", resp.StatusCode)
	}

	file := &upload.Files[0]
	t.Cleanup(func() {
		if !file.deleted {
			f.DeleteFile(t, file)
		}
	})

	return file
}

// ReplaceText replaces an existing upload through Storage.
func (f *Fixture) ReplaceText(t *testing.T, file *Upload, text string) {
	t.Helper()

	resp := f.upload(t, file.ID, text)
	defer resp.Body.Close()

	var replacement Upload
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&replacement) != nil ||
		replacement.ID != file.ID {
		t.Fatalf("ai-dev replacement failed (HTTP %d)", resp.StatusCode)
	}

	*file = replacement
}

// DeleteFile removes a test upload before automatic cleanup.
func (f *Fixture) DeleteFile(t *testing.T, file *Upload) {
	t.Helper()

	res := StorageRequest(t, f.AdminHeaders(), http.MethodDelete, "/files/"+file.ID.String(), nil)
	defer res.Body.Close()

	if res.StatusCode != http.StatusNoContent {
		t.Errorf("deleting ai-dev upload: HTTP %d", res.StatusCode)
		return
	}

	file.deleted = true
}

package index

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"net/http"
	"regexp"
	"time"

	"github.com/google/uuid"
	"github.com/nhost/nhost/services/ai/internal/callerheaders"
)

// ErrFilePending means a caller-authorized download lacks a matching extraction.
var ErrFilePending = errors.New("current file extraction unavailable")

// FileVersion is the caller-visible Storage metadata needed to pin a download.
type FileVersion struct {
	ID       string    `json:"id"`
	Updated  time.Time `json:"updatedAt"`
	ETag     string    `json:"etag"`
	MIME     string    `json:"mimeType"`
	Size     int       `json:"size"`
	Uploaded bool      `json:"isUploaded"`
}

// FileMIMEPattern is the case-insensitive predicate shared by Hasura, the worker and the reader.
const FileMIMEPattern = `^text/(plain|markdown)(; *charset=utf-8)?$`

var (
	textMIME    = regexp.MustCompile(`(?i)` + FileMIMEPattern)
	contentETag = regexp.MustCompile(`^"[0-9a-f]{32}"$`)
)

// Eligible mirrors the reconciliation filter. Masked fields fail closed.
func (v FileVersion) Eligible() bool {
	const maxMIME = 64

	id, err := uuid.Parse(v.ID)

	return err == nil && id.String() == v.ID && v.Uploaded && !v.Updated.IsZero() &&
		v.Size > 0 && v.Size <= maxFileBytes && contentETag.MatchString(v.ETag) &&
		len(v.MIME) <= maxMIME && textMIME.MatchString(v.MIME)
}

// FileReader has its own transport and no worker credentials.
type FileReader struct {
	db          database
	http        fileHTTP
	checks      chan struct{}
	endpoint    string
	fingerprint [sha256.Size]byte
}

// Reader creates a caller-only reader bound to this worker's trusted origin.
func (f *Files) Reader() *FileReader {
	const (
		connections = 4
		maxChecks   = 2 // Leave two DB connections for reconciliation and extraction.
	)

	return &FileReader{
		db:          f.db,
		http:        fileClient(connections),
		checks:      make(chan struct{}, maxChecks),
		endpoint:    f.endpoint,
		fingerprint: f.fingerprint,
	}
}

// Check the live row and generation *after* the GET. A replacement can change
// either the object bytes or the metadata while Storage streams the response.
const verifiedFileSQL = `SELECT j.content FROM ai.knowledge_file_jobs j
JOIN storage.files s ON ` + currentFile + `
JOIN ai.knowledge_file_generation g ON g.generation = j.generation
WHERE g.extractor = $1 AND g.endpoint = $2 AND j.id = $3 AND j.updated_at = $4
  AND j.etag = $5 AND j.mime_type = $6 AND j.size = $7 AND j.digest = $8`

// Read returns verified text, or empty text for an unsupported or hidden file.
// Never look up a private extraction without a successful full caller download.
func (f *FileReader) Read(ctx context.Context, headers http.Header, v FileVersion) (string, error) {
	if !v.Eligible() {
		return "", nil
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.endpoint+"/files/"+v.ID, nil)
	if err != nil {
		return "", errFileDownload
	}

	callerheaders.Forward(req.Header, headers)
	req.Header.Set("If-Match", v.ETag)
	req.Header.Set("Cache-Control", "no-cache, no-store")

	resp, err := f.http.Do(req)
	if err != nil {
		return "", errFileDownload
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusUnauthorized,
		http.StatusForbidden,
		http.StatusNotFound,
		http.StatusPreconditionFailed:
		return "", nil
	}

	job := fileJob{id: v.ID, lease: "", etag: v.ETag, mime: v.MIME, size: v.Size}

	text, err := job.text(resp)
	if err != nil || text == "" {
		return "", err
	}

	digest := sha256.Sum256([]byte(text))

	select {
	case f.checks <- struct{}{}:
		defer func() { <-f.checks }()
	case <-ctx.Done():
		return "", errFileDownload
	}

	var extraction string

	err = f.db.QueryRowContext(ctx, verifiedFileSQL, fileExtractor, f.fingerprint[:],
		v.ID, v.Updated, v.ETag, v.MIME, v.Size, digest[:]).Scan(&extraction)
	if errors.Is(err, sql.ErrNoRows) || err == nil && extraction != text {
		return "", ErrFilePending
	}

	if err != nil {
		return "", errFileDownload
	}

	return text, nil
}

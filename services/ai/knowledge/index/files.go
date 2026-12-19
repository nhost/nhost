package index

import (
	"bytes"
	"context"
	"crypto/md5" //nolint:gosec // Single-part S3 ETag compatibility, not a security primitive.
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	fileExtractor   = 1
	maxFileBytes    = 1 << 20
	fileTimeout     = 10 * time.Second
	fileHeaderBytes = 64 << 10
)

var (
	errFileConfig   = errors.New("invalid KNOWLEDGE_STORAGE_URL or missing Hasura admin secret")
	errFileDownload = errors.New("could not verify Storage download")
	errFileChecksum = errors.New("downloaded content does not match the Storage ETag")
)

//go:generate mockgen -package mock -destination mock/file_http.go . fileHTTP
type fileHTTP interface {
	Do(req *http.Request) (*http.Response, error)
}

// Files prepares private text for completed Storage uploads. It is independent
// of embedding providers and must never serve downloads on behalf of callers.
type Files struct {
	db          database
	http        fileHTTP
	endpoint    string
	fingerprint [sha256.Size]byte
	secret      string
}

// NewFiles binds a background worker to the operator's trusted Storage API.
func NewFiles(db database, endpoint, secret string) (*Files, error) {
	u, err := url.Parse(endpoint)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" ||
		u.User != nil || strings.ContainsAny(endpoint, "?#") || db == nil || strings.TrimSpace(secret) == "" {
		return nil, errFileConfig
	}

	endpoint = strings.TrimRight(endpoint, "/")

	return &Files{
		db: db, endpoint: endpoint, fingerprint: sha256.Sum256([]byte(endpoint)), secret: secret,
		http: fileClient(1),
	}, nil
}

func fileClient(connections int) *http.Client {
	return &http.Client{ //nolint:exhaustruct // No cookie jar or ambient proxy.
		Timeout: fileTimeout,
		Transport: &http.Transport{ //nolint:exhaustruct // Connect directly to the trusted origin.
			DisableCompression:     true,
			MaxConnsPerHost:        connections,
			MaxResponseHeaderBytes: fileHeaderBytes,
			IdleConnTimeout:        fileTimeout,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// Run reconciles metadata independently so a slow download or a large backlog
// cannot delay cleanup. Only startup may select a new extraction generation.
func (f *Files) Run(ctx context.Context, logger *slog.Logger) {
	for ctx.Err() == nil {
		if err := f.activate(ctx); err == nil {
			break
		}

		logger.WarnContext(ctx, "Knowledge file index activation unavailable")
		wait(ctx, pollInterval)
	}

	var wg sync.WaitGroup
	wg.Go(func() {
		for ctx.Err() == nil {
			if err := f.reconcile(ctx); err != nil {
				logger.WarnContext(ctx, "Knowledge file reconciliation unavailable")
			}

			wait(ctx, pollInterval)
		}
	})

	for ctx.Err() == nil {
		worked, err := f.step(ctx)
		if err != nil {
			logger.WarnContext(ctx, "Knowledge file indexing failed")
		}

		if !worked || err != nil {
			wait(ctx, pollInterval)
		}
	}

	wg.Wait()
}

func (f *Files) download(ctx context.Context, j fileJob) (string, error) {
	if j.size < 1 || j.size > maxFileBytes {
		return "", errFileDownload
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.endpoint+"/files/"+j.id, nil)
	if err != nil {
		return "", errFileDownload
	}

	req.Header.Set("X-Hasura-Admin-Secret", f.secret)
	req.Header.Set("If-Match", j.etag)
	req.Header.Set("Cache-Control", "no-cache")

	resp, err := f.http.Do(req)
	if err != nil {
		return "", errFileDownload
	}
	defer resp.Body.Close()

	return j.text(resp)
}

func (j fileJob) text(resp *http.Response) (string, error) {
	if !j.matches(resp) {
		return "", errFileDownload
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, int64(j.size)+1))
	if err != nil || len(body) != j.size {
		return "", errFileDownload
	}

	if fileETag(body) != j.etag {
		return "", errFileChecksum
	}

	// A verified non-text object cannot become valid by retrying the same bytes.
	if !utf8.Valid(body) || bytes.IndexByte(body, 0) >= 0 {
		return "", nil
	}

	return string(body), nil
}

func (j fileJob) matches(resp *http.Response) bool {
	return resp.StatusCode == http.StatusOK && resp.ContentLength <= int64(j.size) &&
		len(resp.Header.Values("ETag")) == 1 && resp.Header.Get("ETag") == j.etag &&
		len(resp.Header.Values("Content-Type")) == 1 && resp.Header.Get("Content-Type") == j.mime &&
		len(resp.Header.Values("Content-Encoding")) == 0
}

// Storage returns the metadata ETag, not the ETag of the S3 GET. During
// replacement those can differ. Accept only single-part content checksums;
// the index separately records SHA-256 for comparison with caller-visible bytes.
func fileETag(body []byte) string {
	checksum := md5.New() //nolint:gosec // S3 checksum only.
	if _, err := checksum.Write(body); err != nil {
		// FIPS-only mode rejects the write and would panic on Sum.
		return ""
	}

	return fmt.Sprintf(`"%x"`, checksum.Sum(nil))
}

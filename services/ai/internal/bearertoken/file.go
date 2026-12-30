// Package bearertoken authenticates provider requests with rotating file-backed tokens.
package bearertoken

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const maxFileSize = 16 << 10

var (
	// ErrTokenFile never includes a file name, token, or underlying filesystem error.
	ErrTokenFile = errors.New("bearer_token_file is unreadable or contains an invalid token")

	errRelativePath = errors.New("bearer_token_file must be an absolute path")
	// RFC 6750 section 2.1. The token need not be a JWT.
	validToken = regexp.MustCompile(`^[a-zA-Z0-9._~+/-]+=*$`)
)

// File identifies a token by path, not by an open file descriptor or a cached value.
type File struct {
	dir  fs.FS
	name string
}

// NewFile verifies the configured file before the provider is published.
func NewFile(path string) (*File, error) {
	if !filepath.IsAbs(path) {
		return nil, errRelativePath
	}

	dir, name := filepath.Split(path)
	file := &File{dir: os.DirFS(dir), name: name}

	if _, err := file.read(); err != nil {
		return nil, err
	}

	return file, nil
}

func (f *File) read() (string, error) {
	file, err := f.dir.Open(f.name)
	if err != nil {
		return "", ErrTokenFile
	}

	data, readErr := io.ReadAll(io.LimitReader(file, maxFileSize+1))
	if closeErr := file.Close(); readErr != nil || closeErr != nil || len(data) > maxFileSize {
		return "", ErrTokenFile
	}

	token := strings.TrimSpace(string(data))
	if !validToken.MatchString(token) {
		return "", ErrTokenFile
	}

	return token, nil
}

// Wrap adds bearer authentication to base, or to the default transport if base is nil.
func (f *File) Wrap(base http.RoundTripper) http.RoundTripper {
	if base == nil {
		base = http.DefaultTransport
	}

	return &transport{file: f, base: base}
}

type transport struct {
	file *File
	base http.RoundTripper
}

func (t *transport) RoundTrip(req *http.Request) (*http.Response, error) {
	// Kubernetes rotates projected tokens by replacing a symlink. Reopen the
	// configured path on every attempt, including SDK retries.
	token, err := t.file.read()
	if err != nil {
		if req.Body != nil {
			if closeErr := req.Body.Close(); closeErr != nil {
				return nil, fmt.Errorf("%w; failed to close request body", err)
			}
		}

		return nil, err
	}

	out := req.Clone(req.Context())
	if out.Header == nil {
		out.Header = make(http.Header)
	}

	out.Header.Set("Authorization", "Bearer "+token)

	resp, err := t.base.RoundTrip(out)
	if err != nil {
		return nil, fmt.Errorf("sending authenticated provider request: %w", err)
	}

	// Keep the injected credential out of SDK request dumps and errors.
	resp.Request = req

	return resp, nil
}

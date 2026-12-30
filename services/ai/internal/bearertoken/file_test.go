package bearertoken_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/nhost/nhost/services/ai/internal/bearertoken"
)

func TestNewFileRejectsInvalidTokens(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		data string
	}{
		{name: "empty", data: ""},
		{name: "blank", data: " \r\n\t"},
		{name: "scheme included", data: "Bearer secret-marker"},
		{name: "multiple lines", data: "secret-marker\r\nX-Header: value"},
		{name: "control character", data: "secret-marker\x00"},
		{name: "too large", data: strings.Repeat("a", 16*1024+1)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			path := filepath.Join(t.TempDir(), "secret-path")
			if err := os.WriteFile(path, []byte(tt.data), 0o600); err != nil {
				t.Fatal(err)
			}

			file, err := bearertoken.NewFile(path)
			if file != nil || !errors.Is(err, bearertoken.ErrTokenFile) {
				t.Fatalf("NewFile() = %v, %v; want token file error", file, err)
			}

			if strings.Contains(err.Error(), "secret-") {
				t.Errorf("error exposed token or path: %v", err)
			}
		})
	}
}

type captureTransport struct {
	authorizations [][]string
}

func (c *captureTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	c.authorizations = append(c.authorizations, req.Header.Values("Authorization"))

	return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody, Request: req}, nil
}

func TestFileWrapFollowsProjectedVolumeRotation(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()

	path := filepath.Join(dir, "token")
	if err := os.Symlink("..data/token", path); err != nil {
		t.Fatal(err)
	}

	// The projected token symlink stays in place. Kubernetes swaps ..data.
	project := func(version, token string) {
		t.Helper()

		if err := os.Mkdir(filepath.Join(dir, version), 0o700); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(
			filepath.Join(dir, version, "token"),
			[]byte(token),
			0o600,
		); err != nil {
			t.Fatal(err)
		}

		link := filepath.Join(dir, "..next")
		if err := os.Symlink(version, link); err != nil {
			t.Fatal(err)
		}

		if err := os.Rename(link, filepath.Join(dir, "..data")); err != nil {
			t.Fatal(err)
		}
	}

	project("first", " token.one-1\r\n")

	file, err := bearertoken.NewFile(path)
	if err != nil {
		t.Fatal(err)
	}

	base := &captureTransport{}
	transport := file.Wrap(base)
	req := httptest.NewRequest(http.MethodGet, "https://example.com", nil)

	send := func(wantErr error) {
		t.Helper()

		resp, err := transport.RoundTrip(req)
		if resp != nil {
			if err := resp.Body.Close(); err != nil {
				t.Fatal(err)
			}

			if resp.Request.Header.Get("Authorization") != "" {
				t.Error("response exposed the injected token")
			}
		}

		if !errors.Is(err, wantErr) {
			t.Fatalf("RoundTrip() error = %v, want %v", err, wantErr)
		}
	}

	send(nil)
	project("invalid", "\n")
	send(bearertoken.ErrTokenFile)

	if err := os.Remove(filepath.Join(dir, "..data")); err != nil {
		t.Fatal(err)
	}

	send(bearertoken.ErrTokenFile)
	project("second", "token_two+/==")
	send(nil)

	if req.Header.Get("Authorization") != "" {
		t.Error("transport modified the caller's request")
	}

	want := [][]string{{"Bearer token.one-1"}, {"Bearer token_two+/=="}}
	if diff := cmp.Diff(want, base.authorizations); diff != "" {
		t.Errorf("sent credentials (-want +got):\n%s", diff)
	}
}

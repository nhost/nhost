package index

import (
	"database/sql"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestKnowledgeFileDownload(t *testing.T) {
	t.Parallel()

	const text = "café"

	tests := []struct {
		name        string
		body        string
		response    string
		modify      func(http.Header)
		streamExtra bool
		redirect    bool
		want        string
		wantErr     error
	}{
		{name: "UTF-8", body: text, want: text},
		{
			name: "limit",
			body: strings.Repeat("a", maxFileBytes),
			want: strings.Repeat("a", maxFileBytes),
		},
		{name: "NUL", body: "a\x00b"},
		{name: "invalid UTF-8", body: "a\xff"},
		{
			name:    "missing tag",
			body:    text,
			modify:  func(h http.Header) { h.Del("ETag") },
			wantErr: errFileDownload,
		},
		{
			name:    "changed tag",
			body:    text,
			modify:  func(h http.Header) { h.Set("ETag", `"other"`) },
			wantErr: errFileDownload,
		},
		{
			name:    "ambiguous tag",
			body:    text,
			modify:  func(h http.Header) { h.Add("ETag", `"other"`) },
			wantErr: errFileDownload,
		},
		{
			name:    "changed type",
			body:    text,
			modify:  func(h http.Header) { h.Set("Content-Type", "image/png") },
			wantErr: errFileDownload,
		},
		{
			name:    "encoded",
			body:    text,
			modify:  func(h http.Header) { h.Set("Content-Encoding", "gzip") },
			wantErr: errFileDownload,
		},
		{name: "short stream", body: text, response: "caf", wantErr: errFileDownload},
		{name: "wrong checksum", body: text, response: "other", wantErr: errFileChecksum},
		{name: "long stream", body: text, streamExtra: true, wantErr: errFileDownload},
		{name: "redirect", body: text, redirect: true, wantErr: errFileDownload},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			j := fileJob{
				id:   uuid.NewString(),
				size: len(tt.body),
				mime: "text/plain",
				etag: fileETag([]byte(tt.body)),
			}

			srv := httptest.NewServer(
				http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path != "/v1/files/"+j.id || r.Header.Get("If-Match") != j.etag ||
						r.Header.Get(
							"X-Hasura-Admin-Secret",
						) != "fixture" || r.Header.Get("Authorization") != "" {
						t.Error("unexpected request or followed redirect")
						return
					}

					if tt.redirect {
						http.Redirect(w, r, "/other", http.StatusFound)
						return
					}

					w.Header().Set("ETag", j.etag)
					w.Header().Set("Content-Type", j.mime)

					if tt.modify != nil {
						tt.modify(w.Header())
					}

					body := tt.body
					if tt.response != "" {
						body = tt.response
					}

					if tt.streamExtra {
						w.Header().Set("Transfer-Encoding", "chunked")

						body += "extra"
					}

					if _, err := io.WriteString(w, body); err != nil {
						t.Error(err)
					}
				}),
			)
			defer srv.Close()

			f, err := NewFiles(&sql.DB{}, srv.URL+"/v1", "fixture")
			if err != nil {
				t.Fatal(err)
			}

			got, err := f.download(t.Context(), j)
			if got != tt.want || !errors.Is(err, tt.wantErr) {
				t.Fatalf("got %d bytes, err=%v", len(got), err)
			}
		})
	}
}

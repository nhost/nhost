package index_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/nhost/nhost/services/ai/knowledge/index"
	"github.com/nhost/nhost/services/ai/knowledge/index/mock"
	"go.uber.org/mock/gomock"
)

func helloVersion() index.FileVersion {
	return index.FileVersion{
		ID: uuid.NewString(), Uploaded: true, Size: 5,
		Updated: time.Now().UTC().Truncate(time.Microsecond), MIME: "text/plain",
		ETag: `"5d41402abc4b2a76b9719d911017c592"`,
	}
}

func TestFileEligibility(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		edit func(*index.FileVersion)
		want bool
	}{
		{"markdown", func(v *index.FileVersion) { v.MIME = "text/markdown; charset=UTF-8" }, true},
		{"limit", func(v *index.FileVersion) { v.Size = 1 << 20 }, true},
		{"oversized", func(v *index.FileVersion) { v.Size = 1<<20 + 1 }, false},
		{"pending", func(v *index.FileVersion) { v.Uploaded = false }, false},
		{"masked", func(v *index.FileVersion) { v.Updated = time.Time{} }, false},
		{"not text", func(v *index.FileVersion) { v.MIME = "image/png" }, false},
		{"opaque", func(v *index.FileVersion) { v.ETag = `"opaque"` }, false},
		{"URL injection", func(v *index.FileVersion) { v.ID += "?signature=link" }, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			v := helloVersion()
			tt.edit(&v)

			if v.Eligible() != tt.want {
				t.Fatal("wrong eligibility")
			}
		})
	}
}

func TestCallerFileDownload(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		status  int
		wantErr bool
	}{
		{"denied", 403, false},
		{"absent", 404, false},
		{"replaced", 412, false},
		{"redirect", 302, true},
		{"outage", 500, true},
		{"partial", 206, true},
		{"wrong bytes", 200, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			v := helloVersion()

			server := httptest.NewServer(
				http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.Method != http.MethodGet || r.URL.RequestURI() != "/v1/files/"+v.ID ||
						r.Header.Get("Authorization") != "Bearer caller" ||
						r.Header.Get("X-Hasura-Role") != "member" ||
						r.Header.Get("X-Hasura-Admin-Secret") != "" ||
						r.Header.Get("If-Match") != v.ETag ||
						r.Header.Get("Cookie") != "" || r.Header.Get("Range") != "" {
						t.Error("wrong caller request or followed redirect")
						return
					}

					w.Header().Set("Location", "/presigned")
					w.Header().Set("ETag", v.ETag)
					w.Header().Set("Content-Type", v.MIME)
					w.WriteHeader(tt.status)

					if _, err := io.WriteString(w, "other"); err != nil {
						t.Error(err)
					}
				}),
			)
			defer server.Close()
			// No call to the private database is allowed in any of these cases.
			files, err := index.NewFiles(
				mock.NewMockdatabase(gomock.NewController(t)),
				server.URL+"/v1",
				"worker",
			)
			if err != nil {
				t.Fatal(err)
			}

			h := http.Header{
				"Authorization": {"Bearer caller"},
				"X-Hasura-Role": {"member"},
				"Cookie":        {"session"},
				"Range":         {"bytes=1-2"},
			}

			text, err := files.Reader().Read(t.Context(), h, v)
			if text != "" || (err != nil) != tt.wantErr {
				t.Fatalf("unexpected result: %d bytes, %v", len(text), err)
			}
		})
	}
}

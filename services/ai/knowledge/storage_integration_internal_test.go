//go:build integration

package knowledge

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/nhost/nhost/services/ai/knowledge/index"
	"github.com/nhost/nhost/services/ai/knowledge/knowledgetest"
)

// Storage owns its default source. Grant a random fixture role only this test's
// two uploads. Mirror their versions into the isolated, migrated worker DB.
func grantFiles(
	t *testing.T,
	f *knowledgetest.Fixture,
	private, shared *knowledgetest.Upload,
) func() {
	t.Helper()

	role := f.Source + "_member"
	table := map[string]string{"schema": "storage", "name": "files"}
	f.Metadata(t, "pg_create_select_permission", map[string]any{
		"source": "default", "table": table, "role": role,
		"permission": map[string]any{
			"columns": "*", "limit": 1,
			"filter": map[string]any{"_or": []any{
				map[string]any{"id": map[string]any{"_eq": shared.ID}},
				map[string]any{
					"id": map[string]any{"_eq": "X-Hasura-User-Id", "_in": []uuid.UUID{private.ID}},
				},
			}},
		},
	})

	active := true
	drop := func() {
		if active {
			f.Metadata(
				t,
				"pg_drop_select_permission",
				map[string]any{"source": "default", "table": table, "role": role},
			)

			active = false
		}
	}
	t.Cleanup(drop)

	return drop
}

func indexFiles(
	t *testing.T,
	f *knowledgetest.Fixture,
	files ...*knowledgetest.Upload,
) *index.FileReader {
	t.Helper()

	for _, v := range files {
		if _, err := f.DB.ExecContext(
			t.Context(),
			`INSERT INTO storage.files VALUES ($1,$2,$3,$4,$5,$6)
ON CONFLICT(id) DO UPDATE SET updated_at=$2,etag=$3,mime_type=$4,size=$5,is_uploaded=$6`,
			v.ID,
			v.UpdatedAt,
			v.ETag,
			v.MIME,
			v.Size,
			v.Uploaded,
		); err != nil {
			t.Fatal(err)
		}
	}

	worker, err := index.NewFiles(
		f.DB,
		knowledgetest.StorageAPI,
		f.AdminHeaders().Get("X-Hasura-Admin-Secret"),
	)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)

	done := make(chan struct{})
	go func() {
		defer close(done)

		worker.Run(ctx, slog.New(slog.DiscardHandler))
	}()

	defer func() {
		cancel()
		<-done
	}()

	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()

	for {
		var ready bool
		if err := f.DB.QueryRowContext(ctx, `SELECT count(*)=$1 FROM storage.files s JOIN ai.knowledge_file_jobs j
ON j.id=s.id AND j.updated_at=s.updated_at AND j.etag=s.etag AND j.content IS NOT NULL`, len(files)).
			Scan(&ready); err != nil {
			t.Fatal(err)
		}

		if ready {
			return worker.Reader()
		}

		select {
		case <-tick.C:
		case <-ctx.Done():
			t.Fatal("file extraction timeout")
		}
	}
}

func checkDownload(t *testing.T, headers http.Header, file *knowledgetest.Upload, want string) {
	t.Helper()

	r := knowledgetest.StorageRequest(t, headers, http.MethodGet, "/files/"+file.ID.String(), nil)
	defer r.Body.Close()

	if want == "" {
		if r.StatusCode != http.StatusNotFound && r.StatusCode != http.StatusForbidden {
			t.Fatalf("expected denied direct download; got HTTP %d", r.StatusCode)
		}

		return
	}

	data, err := io.ReadAll(io.LimitReader(r.Body, 1024))
	if err != nil || r.StatusCode != http.StatusOK || string(data) != want ||
		r.Header.Get("ETag") != file.ETag {
		t.Fatalf("unexpected direct download (HTTP %d)", r.StatusCode)
	}
}

func fileSearch(t *testing.T, s *Service, h http.Header, args string, want int) []searchResult {
	t.Helper()

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequestWithContext(
		t.Context(),
		http.MethodPost,
		"/v1/knowledge/search",
		strings.NewReader(args),
	)
	c.Request.Header = h.Clone()
	s.HandleSearch(c)

	var response searchResponse
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &response) != nil ||
		response.Partial ||
		len(response.Results) != want {
		t.Fatalf(
			"unexpected search (HTTP %d, partial %t, %d results; want %d)",
			w.Code,
			response.Partial,
			len(response.Results),
			want,
		)
	}

	ops, err := s.Operations(t.Context(), h, uuid.NewString())
	if err != nil || ops.Search == nil || ops.Read == nil {
		t.Fatal("missing file operations")
	}

	got, err := ops.Search(t.Context(), args)
	if err != nil || got != w.Body.String() {
		t.Fatal("application/tool search mismatch")
	}

	return response.Results
}

func TestKnowledgeFilePermissions(t *testing.T) {
	t.Parallel()
	f := knowledgetest.New(t)

	s, err := NewService(knowledgetest.GraphQLURL, nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	s.tables = semanticTables(t, f)
	if _, err := f.DB.ExecContext(t.Context(), `CREATE SCHEMA storage;
CREATE TABLE storage.files(id uuid PRIMARY KEY, updated_at timestamptz NOT NULL,
  etag text, mime_type text, size integer, is_uploaded boolean)`); err != nil {
		t.Fatal(err)
	}

	const (
		privateText = "refund private 🔵"
		sharedText  = "refund shared"
		query       = `{"query":"refund","source_types":["storage"]}`
	)

	private, shared := f.UploadText(t, privateText), f.UploadText(t, sharedText)
	revoke := grantFiles(t, f, private, shared)
	alice := f.JWT(t, private.ID.String(), f.Source+"_member")
	bob := f.JWT(t, uuid.NewString(), f.Source+"_member")
	checkDownload(t, alice, private, privateText)
	checkDownload(t, bob, private, "")
	checkDownload(t, bob, shared, sharedText)
	fileSearch(t, s, alice, query, 0) // Disabled even with a readable schema.
	s.SetFileReader(indexFiles(t, f, private, shared))

	if _, err := f.DB.ExecContext(
		t.Context(),
		`INSERT INTO auth.users VALUES ($1)`,
		private.ID,
	); err != nil {
		t.Fatal(err)
	}

	if _, err := f.DB.ExecContext(
		t.Context(),
		`INSERT INTO ai.knowledge_documents(user_id,content) VALUES ($1,'refund policy')`,
		private.ID,
	); err != nil {
		t.Fatal(err)
	}

	mixed := fileSearch(t, s, alice, `{"query":"refund"}`, 3)
	if mixed[0].Source != document {
		t.Fatal("missing document in mixed search")
	}

	visible := fileSearch(t, s, bob, query, 1)[0]
	if visible.Ref.ID != shared.ID.String() || visible.Excerpt != sharedText {
		t.Fatal("wrong shared citation")
	}

	results := fileSearch(t, s, alice, query, 2)

	var ref reference
	for _, item := range results {
		if item.Ref.ID == private.ID.String() && item.Excerpt == privateText {
			ref = item.Ref
		}
	}

	if !ref.valid() || ref.Source != storage {
		t.Fatal("missing private file citation")
	}

	read := readRequest{Ref: ref, Offset: 7, Limit: 7}
	if _, err := s.read(t.Context(), bob, read); !errors.Is(err, errNotFound) {
		t.Fatal("borrowed citation granted access")
	}

	window, err := s.read(t.Context(), alice, read)
	if err != nil || window.Content != "private" || window.Changed || window.Next != 14 {
		t.Fatal("wrong file window")
	}

	ops, err := s.Operations(t.Context(), alice, uuid.NewString())
	if err != nil || ops.Read == nil {
		t.Fatal("missing file read operation")
	}

	args, err := json.Marshal(read)
	if err != nil {
		t.Fatal(err)
	}

	var toolWindow readResponse

	got, err := ops.Read(t.Context(), string(args))
	if err != nil || json.Unmarshal([]byte(got), &toolWindow) != nil || toolWindow != *window {
		t.Fatal("application/tool read mismatch")
	}

	checkFileChanges(t, f, s, alice, private, shared, read)
	revoke()
	checkDownload(t, alice, private, "")

	if _, err := s.read(t.Context(), alice, read); !errors.Is(err, errNotFound) {
		t.Fatal("revoked reference remained usable")
	}

	if _, err := ops.Read(t.Context(), string(args)); !errors.Is(err, errNotFound) {
		t.Fatal("previously discovered tool retained access")
	}

	fileSearch(t, s, alice, query, 0)
}

func checkFileChanges(
	t *testing.T,
	f *knowledgetest.Fixture,
	s *Service,
	h http.Header,
	private, shared *knowledgetest.Upload,
	read readRequest,
) {
	t.Helper()

	const replacement = "refund updated 🔵"
	f.ReplaceText(t, private, replacement)
	checkDownload(t, h, private, replacement)

	if _, err := s.read(t.Context(), h, read); !errors.Is(err, errNotFound) {
		t.Fatal("served stale extraction")
	}

	q := searchRequest{Query: "refund", Sources: []string{storage}, Limit: 5}

	out, err := s.search(t.Context(), h, q)
	if err != nil || !out.Partial || len(out.Results) != 1 ||
		out.Results[0].Ref.ID != shared.ID.String() {
		t.Fatal("unindexed replacement ranked")
	}

	s.SetFileReader(indexFiles(t, f, private, shared))

	window, err := s.read(t.Context(), h, read)
	if err != nil || !window.Changed || window.Start != 0 || window.Content != "refund " ||
		window.Ref == read.Ref {
		t.Fatal("replacement didn't restart read")
	}

	f.DeleteFile(t, shared)
	checkDownload(t, h, shared, "")

	read.Ref = out.Results[0].Ref
	if _, err := s.read(t.Context(), h, read); !errors.Is(err, errNotFound) {
		t.Fatal("deleted reference remained usable")
	}

	fileSearch(t, s, h, `{"query":"refund","source_types":["storage"]}`, 1)
}

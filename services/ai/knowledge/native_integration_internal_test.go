//go:build integration

package knowledge

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/google/go-cmp/cmp"
	"github.com/google/uuid"
	"github.com/nhost/nhost/services/ai/knowledge/knowledgetest"
)

// The default source already owns the production names. Track equivalent
// fields on a disposable source, without granting anything on the default.
func nativeFixture(t *testing.T, f *knowledgetest.Fixture) *Service {
	t.Helper()

	client, err := newGraphQLClient(knowledgetest.GraphQLURL)
	if err != nil {
		t.Fatal(err)
	}

	s := &Service{client: client, tables: map[string]table{
		document: {list: "nativeKnowledgeDocuments", one: "nativeKnowledgeDocument"},
		memory:   {list: "nativeKnowledgeMemories", one: "nativeKnowledgeMemory"},
	}}

	if _, err := f.DB.ExecContext(t.Context(), `
CREATE TABLE native_document (id uuid PRIMARY KEY, content text NOT NULL, title text,
  "createdAt" timestamptz DEFAULT now(), "updatedAt" timestamptz DEFAULT now());
CREATE TABLE native_memory (id uuid PRIMARY KEY DEFAULT gen_random_uuid(), content text NOT NULL,
  owner uuid NOT NULL, "alwaysPresent" boolean DEFAULT false, "sessionID" uuid);`); err != nil {
		t.Fatal(err)
	}

	for source, table := range s.tables {
		suffix := strings.ToUpper(table.list[:1]) + table.list[1:]
		f.Metadata(t, "pg_track_table", map[string]any{
			"source": f.Source, "table": nativeTable(source),
			"configuration": map[string]any{
				"custom_name": table.list,
				"custom_root_fields": map[string]any{
					"select": table.list, "select_by_pk": table.one, "insert": "insert" + suffix,
					"update": "update" + suffix, "delete": "delete" + suffix,
				},
			},
		})
	}

	nativeGrants(t, f)

	return s
}

func nativeTable(source string) map[string]string {
	return map[string]string{"schema": "public", "name": "native_" + source}
}

func nativeGrants(t *testing.T, f *knowledgetest.Fixture) {
	t.Helper()

	grant := func(source, suffix, verb string, permission map[string]any) {
		t.Helper()
		f.Metadata(t, "pg_create_"+verb+"_permission", map[string]any{
			"source":     f.Source,
			"table":      nativeTable(source),
			"role":       f.Source + suffix,
			"permission": permission,
		})
	}
	visible := map[string]any{"content": map[string]string{"_nilike": "confidential%"}}
	grant(document, "_member", "select", map[string]any{
		"columns": []string{"id", "content", "title", "createdAt", "updatedAt"}, "filter": visible,
	})
	grant(document, "_basic", "select", map[string]any{
		"columns": []string{
			"id",
			"content",
		},
		"filter":            visible,
		"query_root_fields": []string{"select"},
	})
	grant(document, "_partial", "select", map[string]any{
		"columns": []string{"id", "content"}, "filter": visible,
	})
	// The caller can see the root but lacks a session variable the memory
	// row predicate needs. Only that source's query should fail.
	grant(memory, "_partial", "select", map[string]any{
		"columns": []string{"id", "content"},
		"filter":  map[string]any{"owner": map[string]string{"_eq": "X-Hasura-Organization-Id"}},
	})
	grant(document, "_ids", "select", map[string]any{
		"columns": []string{"id"}, "filter": map[string]any{},
	})

	owner := map[string]any{"owner": map[string]string{"_eq": "X-Hasura-User-Id"}}
	grant(memory, "_member", "select", map[string]any{
		"columns": []string{"id", "content"}, "filter": owner, "limit": 2,
	})
	grant(memory, "_member", "update", map[string]any{
		"columns": []string{"alwaysPresent"}, "filter": owner,
	})
	grant(memory, "_member", "delete", map[string]any{"filter": owner})
	grant(memory, "_writer", "insert", map[string]any{
		"columns": []string{
			"content",
			"sessionID",
		},
		"check": owner,
		"set":   map[string]string{"owner": "X-Hasura-User-Id"},
	})

	role := f.Source + "_masked"
	f.Metadata(t, "add_inherited_role", map[string]any{
		"role_name": role, "role_set": []string{f.Source + "_member", f.Source + "_ids"},
	})
	t.Cleanup(func() { f.Metadata(t, "drop_inherited_role", map[string]any{"role_name": role}) })
}

//nolint:paralleltest // Metadata, row edits and permission revocation are ordered.
func TestKnowledgeNative(t *testing.T) {
	f := knowledgetest.New(t)
	s := nativeFixture(t, f)
	alice, bob := uuid.NewString(), uuid.NewString()
	member := f.JWT(t, alice, f.Source+"_member")
	other := f.JWT(t, bob, f.Source+"_member")
	basic := f.JWT(t, alice, f.Source+"_basic")
	masked := f.JWT(t, alice, f.Source+"_masked")
	writer := f.JWT(t, alice, f.Source+"_writer")
	ids := f.JWT(t, alice, f.Source+"_ids")
	checkNativeCapabilities(t, s, member, basic, writer, ids)

	doc, hidden, note := uuid.NewString(), uuid.NewString(), uuid.NewString()

	content := strings.Repeat("🔵", 45) + `Refund Exception %_\` + strings.Repeat("\u6f22", 230)
	if _, err := f.DB.ExecContext(t.Context(), `INSERT INTO native_document VALUES
 ($1,$2,'A guide'), ($3,'confidential refund exception','Private')`, doc, content, hidden); err != nil {
		t.Fatal(err)
	}

	if _, err := f.DB.ExecContext(t.Context(), `INSERT INTO native_memory(id,content,owner) VALUES
 ($1,'refund exception for Alice',$2),(gen_random_uuid(),'refund exception for Bob',$3)`, note, alice, bob); err != nil {
		t.Fatal(err)
	}

	checkDirectMask(t, masked, hidden)

	query := searchRequest{Query: "refund exception", Sources: []string{memory, document}, Limit: 5}

	both, err := s.search(t.Context(), member, query)
	if err != nil || both.Partial || len(both.Results) != 2 {
		t.Fatalf("mixed results: %+v, %v", both, err)
	}

	guide, personal := both.Results[0], both.Results[1]
	if guide.Ref.ID != doc || guide.Title != "A guide" || guide.Created == "" ||
		guide.Updated == "" ||
		guide.Start == 0 ||
		guide.Excerpt != content[guide.Start:guide.End] ||
		!utf8.ValidString(guide.Excerpt) ||
		personal.Ref.ID != note {
		t.Fatalf("bad citations: %+v", both)
	}

	checkNativeCallers(t, s, query, doc, other, masked, basic, ids, writer)
	checkNativeFailure(t, s, query, f.JWT(t, alice, f.Source+"_partial"), guide.Ref)

	query.Query = `%_\`

	literal, err := s.search(t.Context(), member, query)
	if err != nil || literal.Partial || len(literal.Results) != 1 ||
		literal.Results[0].Ref != guide.Ref {
		t.Fatalf("literal query: %+v, %v", literal, err)
	}

	query.Query = "refund exception"
	query.Sources = []string{memory}

	filtered, err := s.search(t.Context(), member, query)
	if err != nil || filtered.Partial || len(filtered.Results) != 1 ||
		filtered.Results[0].Ref != personal.Ref {
		t.Fatalf("memory filter: %+v, %v", filtered, err)
	}

	checkNativeReads(t, f, s, guide, personal, hidden, member, basic, masked, other, ids)
	checkNativeLimits(t, f, s, member, alice)
	f.Metadata(
		t,
		"pg_drop_select_permission",
		map[string]any{
			"source": f.Source,
			"table":  nativeTable(memory),
			"role":   f.Source + "_member",
		},
	)

	if _, err := s.read(
		t.Context(),
		member,
		readRequest{Ref: personal.Ref, Limit: 32},
	); !errors.Is(
		err,
		errNotFound,
	) {
		t.Fatalf("revoked role: %v", err)
	}
}

func checkDirectMask(t *testing.T, masked http.Header, hidden string) {
	t.Helper()

	var direct struct {
		Data struct {
			Rows []struct {
				ID      string  `json:"id"`
				Content *string `json:"content"`
			} `json:"rows"`
		} `json:"data"`
	}

	err := directCaller(
		masked,
	).RawQuery(t.Context(), `{rows:nativeKnowledgeDocuments {id content}}`, nil, &direct)
	if err != nil || len(direct.Data.Rows) != 2 {
		t.Fatalf("direct masked rows: error %T, count %d", err, len(direct.Data.Rows))
	}

	for _, r := range direct.Data.Rows {
		if (r.ID == hidden) != (r.Content == nil) {
			t.Fatal("expected actual conditional redaction")
		}
	}
}

func checkNativeCallers(
	t *testing.T,
	s *Service,
	query searchRequest,
	doc string,
	other, masked, basic, ids, writer http.Header,
) {
	t.Helper()

	for _, tc := range []struct {
		name   string
		caller http.Header
		want   []string
	}{
		{"other", other, []string{"document", "Bob"}},
		{"conditional masking", masked, []string{"document", "Alice"}},
		{"id and content only", basic, []string{"document"}},
		{"id only", ids, nil},
		{"insert only", writer, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := s.search(t.Context(), tc.caller, query)
			if err != nil || got.Partial {
				t.Fatalf("search failed: %v, %+v", err, got)
			}

			var names []string
			for _, r := range got.Results {
				if r.Ref.ID == doc {
					names = append(names, document)
				} else {
					names = append(names, strings.TrimPrefix(r.Excerpt, "refund exception for "))
				}

				if tc.name == "id and content only" &&
					(r.Created != "" || r.Title != "" || r.Updated != "") {
					t.Fatal("unexpected optional fields")
				}
			}

			if diff := cmp.Diff(tc.want, names); diff != "" {
				t.Fatal(diff)
			}
		})
	}
}

func checkNativeFailure(
	t *testing.T,
	s *Service,
	query searchRequest,
	caller http.Header,
	doc reference,
) {
	t.Helper()

	mixed, err := s.search(t.Context(), caller, query)
	if err != nil || !mixed.Partial || len(mixed.Results) != 1 || mixed.Results[0].Ref != doc {
		t.Fatalf("one source down: %+v, %v", mixed, err)
	}

	query.Sources = []string{memory}
	if _, err := s.search(t.Context(), caller, query); !errors.Is(err, errGraphQLUnavailable) {
		t.Fatalf("only source down: %v", err)
	}

	invalid := http.Header{"Authorization": {"Bearer invalid"}}
	if _, err := s.search(t.Context(), invalid, query); !errors.Is(err, errCredentials) {
		t.Fatalf("invalid credentials: %v", err)
	}
}

func checkNativeReads(
	t *testing.T,
	f *knowledgetest.Fixture,
	s *Service,
	guide, personal searchResult,
	hidden string,
	member, basic, masked, other, ids http.Header,
) {
	t.Helper()

	doc, note := guide.Ref.ID, personal.Ref.ID
	read := readRequest{Ref: guide.Ref, Offset: 4, Limit: 7}

	window, err := s.read(t.Context(), basic, read)
	if err != nil || window.Content != "🔵" || window.Start != 4 || window.End != 8 ||
		window.Next != 8 ||
		window.Changed ||
		window.Title != "" {
		t.Fatalf("list-only read: %+v, %v", window, err)
	}

	for _, tc := range []struct {
		name   string
		caller http.Header
		ref    reference
		id     string
	}{
		{"forged", masked, guide.Ref, hidden},
		{"unknown", member, guide.Ref, uuid.NewString()},
		{"other owner", other, personal.Ref, note},
		{"no content", ids, guide.Ref, doc},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.ref.ID = tc.id

			got, err := s.read(t.Context(), tc.caller, readRequest{Ref: tc.ref, Limit: 50})
			if !errors.Is(err, errNotFound) || got != nil {
				t.Fatalf("forbidden read: %+v, %v", got, err)
			}
		})
	}

	if _, err := f.DB.ExecContext(
		t.Context(),
		`UPDATE native_document SET content='edited' WHERE id=$1`,
		doc,
	); err != nil {
		t.Fatal(err)
	}

	window, err = s.read(t.Context(), member, read)
	if err != nil || window.Content != "edited" || window.Start != 0 || window.Next != 0 ||
		!window.Changed ||
		window.Ref == read.Ref ||
		window.Title != "A guide" {
		t.Fatalf("edited: %+v, %v", window, err)
	}

	if _, err := f.DB.ExecContext(
		t.Context(),
		`UPDATE native_document SET content='confidential edited' WHERE id=$1`,
		doc,
	); err != nil {
		t.Fatal(err)
	}

	if _, err := s.read(t.Context(), member, read); !errors.Is(err, errNotFound) {
		t.Fatalf("revoked by content change: %v", err)
	}

	if _, err := f.DB.ExecContext(
		t.Context(),
		`DELETE FROM native_document WHERE id=$1`,
		doc,
	); err != nil {
		t.Fatal(err)
	}

	if _, err := s.read(t.Context(), member, read); !errors.Is(err, errNotFound) {
		t.Fatalf("deleted document: %v", err)
	}
}

func checkNativeCapabilities(t *testing.T, s *Service, member, basic, writer, ids http.Header) {
	t.Helper()

	caps, err := s.discover(t.Context(), member, false)
	if err != nil || !caps.sources[document].search || !caps.sources[memory].byPK ||
		caps.insert != nil ||
		!caps.update.scalar("alwaysPresent", "Boolean") ||
		caps.update.scalar("content", "String") ||
		!caps.delete {
		t.Fatalf("member capabilities: %+v, %v", caps, err)
	}

	caps, err = s.discover(t.Context(), writer, false)
	if err != nil || caps.sources[memory].search || !caps.insert.scalar("content", "String") ||
		!caps.insert.scalar("sessionID", "uuid") ||
		caps.insert.scalar("owner", "uuid") ||
		caps.update != nil ||
		caps.delete {
		t.Fatalf("insert-only capabilities: %+v, %v", caps, err)
	}

	caps, err = s.discover(t.Context(), basic, false)
	if err != nil || !caps.sources[document].search || caps.sources[document].byPK ||
		caps.sources[document].title {
		t.Fatalf("list-only capabilities: %+v, %v", caps, err)
	}

	caps, err = s.discover(t.Context(), ids, false)
	if err != nil || caps.sources[document].search || caps.sources[document].byPK {
		t.Fatalf("id-only capabilities: %+v, %v", caps, err)
	}
}

func checkNativeLimits(
	t *testing.T,
	f *knowledgetest.Fixture,
	s *Service,
	member http.Header,
	owner string,
) {
	t.Helper()

	if _, err := f.DB.ExecContext(t.Context(), `INSERT INTO native_document VALUES
 (gen_random_uuid(),'batch batch',repeat('x',255)||'🔵'),
 (gen_random_uuid(),'batch','Second'),
 (gen_random_uuid(),'huge'||repeat(chr(1),1048572),repeat('x',9000000))`); err != nil {
		t.Fatal(err)
	}

	q := searchRequest{Query: "batch", Sources: []string{document}, Limit: 2}

	batch, err := s.search(t.Context(), member, q)
	if err != nil || batch.Partial || len(batch.Results) != 2 ||
		batch.Results[0].Title != strings.Repeat("x", 255) ||
		batch.Results[1].Title != "Second" {
		t.Fatalf("batched provenance or title truncation: %+v, %v", batch, err)
	}

	q.Query = "huge"

	large, err := s.search(t.Context(), member, q)
	if err != nil || large.Partial || len(large.Results) != 1 || large.Results[0].Title != "" {
		t.Fatalf("escaped document with oversized title: %+v, %v", large, err)
	}

	window, err := s.read(
		t.Context(),
		member,
		readRequest{Ref: large.Results[0].Ref, Limit: maxWindow},
	)
	if err != nil || len(window.Content) != maxWindow || window.Next != maxWindow ||
		window.Changed ||
		window.Title != "" {
		t.Fatalf("large read failed: %v", err)
	}

	if _, err := f.DB.ExecContext(
		t.Context(),
		`INSERT INTO native_memory(owner,content) SELECT $1,'paged '||i FROM generate_series(1,130)i`,
		owner,
	); err != nil {
		t.Fatal(err)
	}

	q = searchRequest{Query: "paged", Sources: []string{memory}, Limit: 4}

	page, err := s.search(t.Context(), member, q)
	if err != nil || !page.Partial || len(page.Results) != 4 {
		t.Fatalf("keyset under role limit: %+v, %v", page, err)
	}
}

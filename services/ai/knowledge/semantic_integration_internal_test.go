//go:build integration

package knowledge

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/nhost/nhost/internal/lib/pgmigrate"
	"github.com/nhost/nhost/services/ai/knowledge/index"
	"github.com/nhost/nhost/services/ai/knowledge/knowledgetest"
)

const (
	semanticID   = "ffffffff-ffff-4fff-8fff-ffffffffffff"
	semanticNote = "I prefer a credit to the original card"
	paraphrase   = "money back"
)

var errPrivateProvider = errors.New("PRIVATE_PROVIDER_ERROR")

type semanticProvider struct {
	queries atomic.Int32
	down    atomic.Bool
}

func (p *semanticProvider) EmbeddingsGenerate(
	ctx context.Context,
	input, model string,
	dimensions *int64,
) ([]float64, error) {
	if model != "local" || dimensions == nil || *dimensions != 2 {
		return nil, errInvalid
	}

	switch input {
	case paraphrase, "reimbursement":
		p.queries.Add(1)

		if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > 2*time.Second ||
			p.down.Load() {
			return nil, errPrivateProvider
		}

		return []float64{1, 0}, nil
	case semanticNote:
		return []float64{3, 4}, nil
	default:
		if p.down.Load() {
			return nil, errPrivateProvider
		}

		if strings.HasPrefix(input, "hidden") {
			return []float64{1, 0}, nil // Closer than any authorized passage.
		}

		if strings.Contains(input, "reimbursement") {
			return []float64{4, 3}, nil
		}

		return []float64{0, 1}, nil
	}
}

func semanticTables(t *testing.T, f *knowledgetest.Fixture) map[string]table {
	t.Helper()

	if _, err := f.DB.ExecContext(t.Context(), `CREATE SCHEMA ai; CREATE SCHEMA auth;
CREATE TABLE auth.users(id uuid PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}

	if err := pgmigrate.Migrate(t.Context(), slog.New(slog.DiscardHandler), f.DB,
		os.DirFS("../migrations"), "postgres", "ai"); err != nil {
		t.Fatal(err)
	}

	tables := map[string]table{
		document: {list: "semanticDocuments", one: "semanticDocument"},
		memory:   {list: "semanticMemories", one: "semanticMemory"},
	}
	for source, names := range tables {
		name := map[string]string{document: "knowledge_documents", memory: "knowledge_memories"}[source]
		entity := map[string]string{"schema": "ai", "name": name}
		f.Metadata(t, "pg_track_table", map[string]any{
			"source": f.Source, "table": entity,
			"configuration": map[string]any{
				"custom_name": names.list,
				"custom_root_fields": map[string]string{
					"select":       names.list,
					"select_by_pk": names.one,
				},
				"column_config": map[string]any{
					"content_version": map[string]string{"custom_name": "contentVersion"},
				},
			},
		})

		grant := func(role string, columns []string, filter map[string]any) {
			t.Helper()
			f.Metadata(t, "pg_create_select_permission", map[string]any{
				"source": f.Source, "table": entity, "role": f.Source + role,
				"permission": map[string]any{"columns": columns, "filter": filter},
			})
		}
		owner := map[string]any{"user_id": map[string]string{"_eq": "X-Hasura-User-Id"}}

		columns := []string{"id", "content", "content_version"}
		if source == document {
			columns = append(columns, "title")

			grant("_versions", []string{"id", "content_version"}, map[string]any{})
			grant("_text", []string{"id", "content"}, map[string]any{})
		}

		grant("_member", columns, owner)
	}

	for _, suffix := range []string{"_text", "_versions"} {
		role := f.Source + "_inherited" + suffix
		f.Metadata(t, "add_inherited_role", map[string]any{
			"role_name": role, "role_set": []string{f.Source + "_member", f.Source + suffix},
		})
		t.Cleanup(
			func() { f.Metadata(t, "drop_inherited_role", map[string]any{"role_name": role}) },
		)
	}

	return tables
}

func checkSemanticSchema(t *testing.T, f *knowledgetest.Fixture) {
	t.Helper()

	var response struct {
		Data struct {
			Schema struct {
				Query schemaType `json:"queryType"`
			} `json:"__schema"`
			Docs  schemaType `json:"docs"`
			Notes schemaType `json:"notes"`
		} `json:"data"`
	}
	if err := directCaller(f.AdminHeaders()).RawQuery(t.Context(), `{
  __schema { queryType { fields { name } } }
  docs: __type(name:"semanticDocuments") { fields { name } }
  notes: __type(name:"semanticMemories") { fields { name } }
}`, nil, &response); err != nil {
		t.Fatalf("checking GraphQL schema: %T", err)
	}

	for _, fs := range []fields{response.Data.Schema.Query.Fields, response.Data.Docs.Fields, response.Data.Notes.Fields} {
		if len(fs) == 0 {
			t.Fatal("missing schema fields")
		}

		for _, field := range fs {
			n := strings.ToLower(strings.ReplaceAll(field.Name, "_", ""))
			if strings.Contains(n, "knowledgepassage") || strings.Contains(n, "knowledgejob") ||
				strings.Contains(
					n,
					"knowledgegeneration",
				) || n == "score" || n == "embedding" || n == "chunks" {
				t.Fatalf("private index exposed through GraphQL: %s", field.Name)
			}
		}
	}
}

func startSemanticReplica(t *testing.T, i *index.Index, content string) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())

	done := make(chan struct{})
	go func() {
		defer close(done)

		i.Run(ctx, slog.New(slog.DiscardHandler))
	}()

	t.Cleanup(func() {
		cancel()
		<-done
	})

	deadline := time.After(15 * time.Second)

	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()

	digest := sha256.Sum256([]byte(content))

	note := sha256.Sum256([]byte(semanticNote))
	for len(i.Lookup(document, semanticID, 1, digest)) != 2 || len(i.Lookup(memory, semanticID, 1, note)) != 1 {
		select {
		case <-tick.C:
		case <-deadline:
			t.Fatal("replica did not load indexed parents")
		}
	}
}

func (p *semanticProvider) search(
	t *testing.T,
	s *Service,
	headers http.Header,
	query string,
	sources []string,
	wantCalls int32,
	partial bool,
	want ...string,
) []searchResult {
	t.Helper()

	payload, err := json.Marshal(searchRequest{Query: query, Sources: sources, Limit: 5})
	if err != nil {
		t.Fatal(err)
	}

	before := p.queries.Load()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequestWithContext(
		t.Context(),
		http.MethodPost,
		"/v1/knowledge/search",
		strings.NewReader(string(payload)),
	)
	c.Request.Header = headers.Clone()
	s.HandleSearch(c)

	var out searchResponse
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &out) != nil ||
		out.Partial != partial ||
		len(out.Results) != len(want) ||
		p.queries.Load()-before != wantCalls {
		t.Fatalf(
			"search: status %d, partial %t, %d results, %d provider calls; want partial %t, %v, %d calls",
			w.Code,
			out.Partial,
			len(out.Results),
			p.queries.Load()-before,
			partial,
			want,
			wantCalls,
		)
	}

	for i, source := range want {
		if r := out.Results[i]; r.Source != source || r.Ref.ID != semanticID || !r.Ref.valid() {
			t.Fatalf("unexpected result %d: %s %s", i, r.Source, r.Ref.ID)
		}
	}

	for _, private := range []string{"PRIVATE_PROVIDER_ERROR", "hidden", `"score"`, `"vector"`, `"contentVersion"`} {
		if strings.Contains(w.Body.String(), private) {
			t.Fatal("private data in HTTP response")
		}
	}

	return out.Results
}

func TestKnowledgeSemantic(t *testing.T) {
	t.Parallel()
	f := knowledgetest.New(t)
	tables := semanticTables(t, f)
	checkSemanticSchema(t, f)

	alice, bob := uuid.NewString(), uuid.NewString()
	member := f.JWT(t, alice, f.Source+"_member")
	content := strings.Repeat("🔵", 512) + "Ask for reimbursement in 14 days."
	exec := func(sql string, args ...any) {
		t.Helper()

		if _, err := f.DB.ExecContext(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO auth.users VALUES ($1),($2)`, alice, bob)
	exec(`INSERT INTO ai.knowledge_documents(id,user_id,content)
 SELECT md5(i::text)::uuid,$1,'hidden '||i FROM generate_series(1,150)i`, bob)
	exec(
		`INSERT INTO ai.knowledge_documents(id,user_id,content,title) VALUES ($1,$2,$3,'Policy')`,
		semanticID,
		alice,
		content,
	)
	exec(
		`INSERT INTO ai.knowledge_memories(id,user_id,content) VALUES ($1,$2,$3)`,
		semanticID,
		alice,
		semanticNote,
	)

	var provider semanticProvider

	service := func(enabled bool) *Service {
		t.Helper()

		var managed *index.Index
		if enabled {
			var err error

			managed, err = index.New(
				f.DB,
				&provider,
				index.Config{Provider: "test", Model: "local", Dimensions: 2},
				"",
			)
			if err != nil {
				t.Fatal(err)
			}
		}

		s, err := NewService(knowledgetest.GraphQLURL, managed, nil)
		if err != nil {
			t.Fatal(err)
		}

		s.tables = tables

		return s
	}

	both, docs := []string{document, memory}, []string{document}
	disabled := service(false)
	provider.search(t, disabled, member, paraphrase, both, 0, false)
	provider.search(t, disabled, member, "reimbursement", both, 0, false, document)

	first, second := service(true), service(true)
	provider.search(t, first, member, "reimbursement", both, 0, true, document)
	startSemanticReplica(t, first.managed, content)
	startSemanticReplica(t, second.managed, content)

	var ref reference
	for _, s := range []*Service{first, second} {
		results := provider.search(t, s, member, paraphrase, both, 1, false, document, memory)

		doc := results[0]
		if doc.Title != "Policy" || doc.Start == 0 ||
			!strings.Contains(doc.Excerpt, "reimbursement") ||
			doc.Excerpt != content[doc.Start:doc.End] ||
			results[1].Excerpt != semanticNote {
			t.Fatal("expected the winning passage, permitted title and memory text")
		}

		ref = doc.Ref
	}

	provider.search(t, first, member, "reimbursement", both, 1, false, document, memory)
	provider.search(t, first, member, paraphrase, []string{memory}, 1, false, memory)

	for _, suffix := range []string{"_inherited_versions", "_inherited_text"} {
		caller := f.JWT(t, alice, f.Source+suffix)

		var direct struct {
			Data struct {
				Rows []row `json:"rows"`
			} `json:"data"`
		}

		err := directCaller(caller).RawQuery(t.Context(), `{
  rows: semanticDocuments(order_by:{id:asc},limit:1) { id content contentVersion }
}`, nil, &direct)
		if err != nil || len(direct.Data.Rows) != 1 {
			t.Fatalf("expected a conditionally masked parent: %T", err)
		}

		masked := direct.Data.Rows[0]
		if masked.ID == semanticID || (masked.Content == "") != (suffix == "_inherited_versions") ||
			(masked.Version == nil) != (suffix == "_inherited_text") {
			t.Fatal("unexpected direct Hasura mask")
		}

		provider.search(t, first, caller, paraphrase, docs, 1, false, document)
	}

	for _, suffix := range []string{"_inherited_versions", "_inherited_text", "_member", "_versions", "_none"} {
		stranger := f.JWT(t, uuid.NewString(), f.Source+suffix)
		provider.search(t, first, stranger, paraphrase, docs, 0, false)
	}

	textOnly := f.JWT(t, alice, f.Source+"_text")
	provider.search(t, first, textOnly, "reimbursement", docs, 0, false, document)

	provider.down.Store(true)
	provider.search(t, first, member, "reimbursement", both, 1, true, document)
	provider.down.Store(false)

	// Changing only the row predicate must revoke access on both replicas
	// without changing the indexed version or digest.
	exec(`UPDATE ai.knowledge_documents SET user_id=NULL WHERE id=$1`, semanticID)

	for _, s := range []*Service{first, second} {
		provider.search(t, s, member, paraphrase, docs, 0, false)

		_, err := s.read(t.Context(), member, readRequest{Ref: ref, Limit: 32})
		if !errors.Is(err, errNotFound) {
			t.Fatalf("read after revocation: %v", err)
		}
	}

	// Keep the new job pending to observe stale-vector fallback.
	provider.down.Store(true)
	exec(
		`UPDATE ai.knowledge_documents SET user_id=$1,content='reimbursement changed' WHERE id=$2`,
		alice,
		semanticID,
	)
	provider.search(t, first, member, "reimbursement", docs, 0, true, document)
	provider.search(t, first, member, paraphrase, docs, 0, true)
}

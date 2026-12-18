//go:build integration

package knowledge

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/nhost/nhost/services/ai/autoai/embeddings"
	"github.com/nhost/nhost/services/ai/hasura"
	"github.com/nhost/nhost/services/ai/knowledge/index"
	"github.com/nhost/nhost/services/ai/knowledge/knowledgetest"
)

func trackProducts(t *testing.T, f *knowledgetest.Fixture) {
	t.Helper()

	table := map[string]string{"schema": "public", "name": "products"}
	f.Metadata(t, "pg_track_table", map[string]any{
		"source": f.Source, "table": table, "configuration": map[string]any{
			"custom_name":        "Product",
			"custom_root_fields": map[string]string{"select": "items", "update_by_pk": "saveItem"},
			"column_config": map[string]any{
				"sku":         map[string]string{"custom_name": "productID"},
				"description": map[string]string{"custom_name": "detail"},
			},
		},
	})

	for role, columns := range map[string][]string{
		"_member":   {"sku", "title", "description", "embedding", "outdated"},
		"_noinput":  {"sku", "title", "embedding", "outdated"},
		"_novector": {"sku", "title", "description", "outdated"},
		"_nokey":    {"title", "description", "embedding", "outdated"},
	} {
		filter := map[string]any{}
		if role == "_member" {
			filter["owner"] = map[string]string{"_eq": "X-Hasura-User-Id"}
		}

		f.Metadata(t, "pg_create_select_permission", map[string]any{
			"source": f.Source, "table": table, "role": f.Source + role,
			"permission": map[string]any{"columns": columns, "filter": filter},
		})
	}

	for _, suffix := range []string{"_noinput", "_novector", "_nokey"} {
		role := f.Source + "_mixed" + suffix
		f.Metadata(
			t,
			"add_inherited_role",
			map[string]any{
				"role_name": role,
				"role_set":  []string{f.Source + "_member", f.Source + suffix},
			},
		)
		t.Cleanup(
			func() { f.Metadata(t, "drop_inherited_role", map[string]any{"role_name": role}) },
		)
	}
}

func embeddingHTTP(t *testing.T, s *Service, h http.Header, body string) searchResponse {
	t.Helper()

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequestWithContext(
		t.Context(),
		http.MethodPost,
		"/v1/knowledge/search",
		strings.NewReader(body),
	)
	c.Request.Header = h.Clone()
	s.HandleSearch(c)

	var resp searchResponse
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &resp) != nil {
		t.Fatalf("unexpected search status %d", w.Code)
	}

	for _, private := range []string{"workerAlias", "private_provider", "hidden", `"score"`, `"vector"`, "PRIVATE_PROVIDER_ERROR"} {
		if strings.Contains(w.Body.String(), private) {
			t.Fatal("private data in Knowledge result")
		}
	}

	return resp
}

//nolint:paralleltest // Ordered changes to live permissions, data and inventory.
func TestKnowledgeEmbedding(t *testing.T) {
	f := knowledgetest.New(t)
	tables := semanticTables(t, f)
	exec := func(query string, args ...any) {
		t.Helper()

		if _, err := f.DB.ExecContext(t.Context(), query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(
		`CREATE TABLE products(sku integer PRIMARY KEY, title text, description text, owner uuid, embedding vector(2), outdated boolean DEFAULT false);
 INSERT INTO ai.auto_embeddings_configuration(name,schema_name,table_name,column_name,query,mutation,provider,model,dimensions)
 VALUES ('private_worker','public','products','embedding',
 '{items(where:{outdated:{_eq:true}}){id:productID workerAlias:title detail}}',
 'mutation Save($id:Int!, $embeddings:vector){saveItem(pk_columns:{productID:$id},_set:{embedding:$embeddings}){__typename}}',
 'private_provider','local',2)`,
	)
	trackProducts(t, f)

	alice, bob := uuid.NewString(), uuid.NewString()
	member := f.JWT(t, alice, f.Source+"_member", f.Source+"_noinput", f.Source+"_nokey")
	exec(`INSERT INTO auth.users VALUES ($1),($2)`, alice, bob)

	doc := strings.Repeat("🔵", 512) + "reimbursement rules"
	exec(
		`INSERT INTO ai.knowledge_documents(id,user_id,content) VALUES ($1,$2,$3)`,
		semanticID,
		alice,
		doc,
	)
	exec(
		`INSERT INTO ai.knowledge_memories(id,user_id,content) VALUES ($1,$2,$3)`,
		semanticID,
		alice,
		semanticNote,
	)
	exec(
		`INSERT INTO products SELECT i,'unrelated','hidden',$1,'[1,0]',false FROM generate_series(1,500)i`,
		bob,
	)
	exec(
		`INSERT INTO products SELECT i,'unrelated','more',$1,'[0,1]',false FROM generate_series(501,600)i`,
		alice,
	)
	exec(`INSERT INTO products VALUES (900,'Reimbursement','credit 🔵',$1,'[3,4]',false)`, alice)

	var provider semanticProvider

	managed, err := index.New(
		f.DB,
		&provider,
		index.Config{Provider: "private_provider", Model: "local", Dimensions: 2},
		"",
	)
	if err != nil {
		t.Fatal(err)
	}

	s, err := NewService(
		knowledgetest.GraphQLURL,
		managed,
		map[string]embeddings.EmbeddingsGenerator{"private_provider": &provider},
	)
	if err != nil {
		t.Fatal(err)
	}

	s.tables = tables
	admin := hasura.NewClient(
		&http.Client{Timeout: inventoryTimeout},
		knowledgetest.GraphQLURL,
		nil,
		hasura.WithAdminSecret(f.AdminHeaders().Get("X-Hasura-Admin-Secret")),
	)
	refresh := func() {
		s.auto.refresh(
			t.Context(),
			fixtureInventory{admin: admin, source: f.Source},
			slog.New(slog.DiscardHandler),
		)
	}
	refresh()
	startSemanticReplica(t, managed, doc)

	const filter = `{"query":"reimbursement","source_types":["auto_embeddings"]}`

	ref := checkProductSearch(t, s, member, &provider, filter)

	read := func(h http.Header, offset int, want string, changed bool) {
		t.Helper()

		got, err := s.read(t.Context(), h, readRequest{Ref: ref, Limit: 100, Offset: offset})
		if want == "" && errors.Is(err, errNotFound) {
			return
		}

		if err != nil || got.Content != want || got.Changed != changed {
			t.Fatalf("unexpected authorized window: %v", err)
		}
	}
	read(member, 14, "credit 🔵", false)
	switched := member.Clone()
	switched.Set("X-Hasura-Role", f.Source+"_noinput")
	read(switched, 14, "Reimbursement", true)
	switched.Set("X-Hasura-Role", f.Source+"_nokey")
	read(switched, 0, "", false)
	checkProductMasks(t, f, s, &provider)

	provider.down.Store(true)

	fallback := embeddingHTTP(t, s, member, filter)
	if !fallback.Partial || len(fallback.Results) != 1 || provider.queries.Load() != 3 {
		t.Fatal("provider failure lost keyword result or retried")
	}

	provider.down.Store(false)
	exec(`UPDATE products SET owner=NULL WHERE sku<900`)
	exec(`UPDATE products SET description='changed',outdated=true WHERE sku=900`)
	read(member, 16, "Reimbursement\nchanged", true)

	if stale := embeddingHTTP(
		t,
		s,
		member,
		`{"query":"money back","source_types":["auto_embeddings"]}`,
	); !stale.Partial ||
		len(stale.Results) != 0 {
		t.Fatal("stale vector ranked")
	}

	exec(`UPDATE products SET embedding=NULL,outdated=false WHERE sku=900`)

	if got := embeddingHTTP(
		t,
		s,
		member,
		filter,
	); len(got.Results) != 1 ||
		provider.queries.Load() != 3 {
		t.Fatal("missing vector broke keyword retrieval")
	}

	exec(`UPDATE products SET owner=$1 WHERE sku=900`, bob)
	read(member, 0, "", false)
	exec(`UPDATE products SET owner=$1 WHERE sku=900`, alice)
	checkLateProducts(t, f, s, member, alice)
	s.InvalidateAutoEmbeddings()

	if _, err := s.read(
		t.Context(),
		member,
		readRequest{Ref: ref, Limit: 100},
	); !errors.Is(
		err,
		errGraphQLUnavailable,
	) {
		t.Fatal("invalidated inventory used for read")
	}

	if got := embeddingHTTP(
		t,
		s,
		member,
		`{"query":"money back"}`,
	); !got.Partial ||
		len(got.Results) != 2 {
		t.Fatal("inventory outage broke managed search")
	}

	exec(`UPDATE ai.auto_embeddings_configuration SET query='{items{id:productID nested{title}}}'`)
	refresh()
	read(member, 0, "", false)
	exec(`DELETE FROM ai.auto_embeddings_configuration`)
	refresh()
	read(member, 0, "", false)

	if got := embeddingHTTP(t, s, member, filter); got.Partial || len(got.Results) != 0 {
		t.Fatal("removed source still searchable")
	}
}

func checkLateProducts(
	t *testing.T,
	f *knowledgetest.Fixture,
	s *Service,
	member http.Header,
	alice string,
) {
	t.Helper()

	// More than a full scan of visible rows. An unescaped '_' or '%' would
	// spend the entire prefilter on decoys before reaching the detail match.
	if _, err := f.DB.ExecContext(t.Context(), `INSERT INTO products
	SELECT i, CASE WHEN i%2=0 THEN $2 ELSE $3 END, 'ordinary', $1,
	       CASE WHEN i=1000 THEN '[1,0]'::vector END, false
	FROM generate_series(1000,2100)i`, alice, `saleX%\today`, `sale_20\today`); err != nil {
		t.Fatal(err)
	}

	if _, err := f.DB.ExecContext(t.Context(), `INSERT INTO products VALUES
	(2200,'late',$2,$1,NULL,false)`, alice, `Reimbursement SALE_%\today`); err != nil {
		t.Fatal(err)
	}

	// Earlier title, later detail and semantic-only row all survive together.
	mixed := embeddingHTTP(
		t,
		s,
		member,
		`{"query":"reimbursement","source_types":["auto_embeddings"]}`,
	)

	ids := make(map[string]bool)
	for _, result := range mixed.Results {
		ids[result.Ref.ID] = true
	}

	if !mixed.Partial || len(mixed.Results) != 3 || !ids["900"] || !ids["1000"] || !ids["2200"] {
		t.Fatal("expected both keyword matches and the semantic result, without duplicates")
	}

	const literal = `{"query":"sale_%\\today","source_types":["auto_embeddings"]}`

	got := embeddingHTTP(t, s, member, literal)
	if !got.Partial || len(got.Results) != 1 || got.Results[0].Ref.ID != "2200" {
		t.Fatal("missed literal beyond the ordered scan window")
	}

	// Hasura exposes the same detail column to this inherited role, but
	// returns null on this particular row. The filter is not authorization.
	masked := f.JWT(t, uuid.NewString(), f.Source+"_mixed_noinput")

	var direct struct {
		Data struct {
			Rows []autoRow `json:"rows"`
		} `json:"data"`
	}

	const query = `{rows:items(where:{productID:{_eq:2200}}){detail}}`

	err := directCaller(masked).RawQuery(t.Context(), query, nil, &direct)
	if err != nil || len(direct.Data.Rows) != 1 || string(direct.Data.Rows[0]["detail"]) != "null" {
		t.Fatal("expected conditional detail mask")
	}

	if hidden := embeddingHTTP(t, s, masked, literal); !hidden.Partial || len(hidden.Results) != 0 {
		t.Fatal("keyword search exposed a masked match")
	}
}

func checkProductMasks(t *testing.T, f *knowledgetest.Fixture, s *Service, p *semanticProvider) {
	t.Helper()

	tests := []struct{ role, masked string }{
		{"_mixed_noinput", "detail"},
		{"_mixed_novector", "embedding"},
		{"_mixed_nokey", "productID"},
		{"_noinput", ""},
		{"_novector", ""},
		{"_nokey", ""},
	}
	for _, tt := range tests {
		caller := f.JWT(t, uuid.NewString(), f.Source+tt.role)
		if tt.masked != "" {
			var direct struct {
				Data struct {
					Rows []autoRow `json:"rows"`
				} `json:"data"`
			}

			err := directCaller(
				caller,
			).RawQuery(t.Context(), `{rows:items(limit:1){productID title detail embedding outdated}}`, nil, &direct)
			if err != nil || len(direct.Data.Rows) != 1 ||
				string(direct.Data.Rows[0][tt.masked]) != "null" {
				t.Fatalf("expected Hasura mask for %s: %T", tt.masked, err)
			}
		}

		got := embeddingHTTP(
			t,
			s,
			caller,
			`{"query":"money back","source_types":["auto_embeddings"]}`,
		)
		if got.Partial || len(got.Results) != 0 || p.queries.Load() != 2 {
			t.Fatalf("used a masked vector input for %s", tt.role)
		}
	}
}

func checkProductSearch(
	t *testing.T,
	s *Service,
	member http.Header,
	provider *semanticProvider,
	filter string,
) reference {
	t.Helper()
	// All three sources share a single query embedding, even across pages.
	mixed := embeddingHTTP(t, s, member, `{"query":"money back"}`)
	if mixed.Partial || len(mixed.Results) != 3 || mixed.Results[0].Source != autoEmbeddings ||
		mixed.Results[1].Source != document ||
		mixed.Results[2].Source != memory ||
		provider.queries.Load() != 1 {
		t.Fatalf(
			"mixed search: %d results, partial %t, %d calls",
			len(mixed.Results),
			mixed.Partial,
			provider.queries.Load(),
		)
	}

	ref := mixed.Results[0].Ref
	if !ref.valid() || ref.ID != "900" || ref.Root != "items" || ref.KeyType != "Int" ||
		mixed.Results[0].Excerpt != "Reimbursement\ncredit 🔵" {
		t.Fatal("wrong visible product or citation")
	}

	only := embeddingHTTP(t, s, member, filter)
	if only.Partial || len(only.Results) != 1 || only.Results[0].Ref != ref ||
		provider.queries.Load() != 2 {
		t.Fatal("duplicate or missing lexical/semantic match")
	}

	return ref
}

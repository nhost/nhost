package knowledge_test

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/go-cmp/cmp"
	"github.com/nhost/nhost/services/ai/knowledge"
)

const (
	docID  = "10000000-0000-0000-0000-000000000001"
	memID  = "10000000-0000-0000-0000-000000000002"
	marker = "PRIVATE_UPSTREAM_TEXT"
)

func call(t *testing.T, svc *knowledge.Service, operation, role, body string, status int) string {
	t.Helper()

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(
		http.MethodPost,
		"/knowledge/"+operation,
		strings.NewReader(body),
	)
	c.Request.Header.Set("Authorization", "Bearer caller")
	c.Request.Header.Set("X-Hasura-Role", role)

	if operation == "search" {
		svc.HandleSearch(c)
	} else {
		svc.HandleRead(c)
	}

	if w.Code != status || w.Header().Get("Cache-Control") != "no-store" || len(c.Errors) != 0 ||
		strings.Contains(w.Body.String(), marker) {
		t.Fatalf(
			"unsafe or unexpected %s response: status %d, want %d (size %d)",
			operation,
			w.Code,
			status,
			w.Body.Len(),
		)
	}

	return w.Body.String()
}

func ref(digest string) string {
	return fmt.Sprintf(`{"version":1,"source_type":"document","id":%q,"digest":%q}`, docID, digest)
}

func TestKnowledgeInvalidRequests(t *testing.T) {
	t.Parallel()

	if svc, err := knowledge.NewService(
		"https://hasura.invalid/?secret="+marker, nil, nil,
	); svc != nil || err == nil ||
		strings.Contains(err.Error(), marker) {
		t.Fatal("unsafe GraphQL URL accepted or exposed")
	}

	server := httptest.NewServer(
		http.HandlerFunc(
			func(http.ResponseWriter, *http.Request) { t.Error("invalid request reached Hasura") },
		),
	)
	t.Cleanup(server.Close)

	svc, err := knowledge.NewService(server.URL, nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	valid := ref(strings.Repeat("a", 64))

	tests := []struct {
		name, op, body string
		status         int
	}{
		{"blank", "search", `{"query":"   "}`, 400},
		{"null filter", "search", `{"query":"x","source_types":null}`, 400},
		{"empty filter", "search", `{"query":"x","source_types":[]}`, 400},
		{"duplicate source", "search", `{"query":"x","source_types":["memory","memory"]}`, 400},
		{"unknown source", "search", `{"query":"x","source_types":["document","other"]}`, 400},
		{"unknown field", "search", `{"query":"x","role":"admin"}`, 400},
		{"duplicate key", "search", `{"query":"x","query":"y"}`, 400},
		{"trailing", "search", `{"query":"x"}{}`, 400},
		{"invalid UTF-8", "search", "{\"query\":\"\xff\"}", 400},
		{"zero limit", "search", `{"query":"x","limit":0}`, 400},
		{"limit cap", "search", `{"query":"x","limit":21}`, 400},
		{"null limit", "search", `{"query":"x","limit":null}`, 400},
		{"postgres nul", "search", `{"query":"x\u0000"}`, 400},
		{"long term", "search", `{"query":"` + strings.Repeat("a", 257) + `"}`, 400},
		{"oversized", "search", `{"query":"` + strings.Repeat("a", 1<<16) + `"}`, 413},
		{"oversized read", "read", strings.Repeat(" ", 1<<16) + `{}`, 413},
		{"missing ref", "read", `{}`, 400},
		{
			"version",
			"read",
			`{"ref":` + strings.Replace(valid, `"version":1`, `"version":2`, 1) + `}`,
			400,
		},
		{"source", "read", `{"ref":` + strings.Replace(valid, "document", "other", 1) + `}`, 400},
		{"id", "read", `{"ref":` + strings.Replace(valid, docID, "not-a-uuid", 1) + `}`, 400},
		{"digest", "read", `{"ref":` + ref("not-a-digest") + `}`, 400},
		{"offset", "read", `{"ref":` + valid + `,"byte_offset":-1}`, 400},
		{"oversized window", "read", `{"ref":` + valid + `,"byte_limit":32769}`, 400},
		{"empty window", "read", `{"ref":` + valid + `,"byte_limit":0}`, 400},
	}
	for _, tt := range tests {
		t.Run(
			tt.name,
			func(t *testing.T) { t.Parallel(); call(t, svc, tt.op, "member", tt.body, tt.status) },
		)
	}
}

// Model the actual Hasura type names; the live tests additionally exercise
// nullable fields, non-null wrappers, by-PK reads and write-only schemas.
func discoveryData() map[string]any {
	type obj = map[string]any

	field := func(name, kind, typ string) obj {
		base := obj{"kind": kind, "name": strings.TrimPrefix(typ, "[]")}
		if strings.HasPrefix(typ, "[]") {
			base = obj{"kind": "LIST", "ofType": base}
		}

		return obj{"name": name, "type": base}
	}
	data := obj{
		"key": obj{
			"inputFields": []obj{field("_eq", "SCALAR", "uuid"), field("_gt", "SCALAR", "uuid")},
		},
		"text":      obj{"inputFields": []obj{field("_ilike", "SCALAR", "String")}},
		"direction": obj{"enumValues": []obj{{"name": "asc"}}},
	}

	roots := make([]obj, 0, 2)
	for _, source := range []struct{ name, alias, prefix string }{
		{"aiKnowledgeDocuments", "documents", "doc"}, {"aiKnowledgeMemories", "memories", "mem"},
	} {
		root := field(source.name, "OBJECT", "[]"+source.name)
		root["args"] = []obj{
			field("limit", "SCALAR", "Int"),
			field("where", "INPUT_OBJECT", source.name+"_bool_exp"),
			field("order_by", "INPUT_OBJECT", "[]"+source.name+"_order_by"),
		}
		roots = append(roots, root)
		data[source.alias] = obj{
			"fields": []obj{field("id", "SCALAR", "uuid"), field("content", "SCALAR", "String")},
		}
		data[source.prefix+"Filter"] = obj{
			"inputFields": []obj{
				field("id", "INPUT_OBJECT", "uuid_comparison_exp"),
				field("content", "INPUT_OBJECT", "String_comparison_exp"),
			},
		}
		data[source.prefix+"Order"] = obj{"inputFields": []obj{field("id", "ENUM", "order_by")}}
	}

	data["__schema"] = obj{"queryType": obj{"fields": roots}}

	return data
}

func respondDiscovery(role string, send func(any), fail func(string)) {
	data := discoveryData()
	switch role {
	case "bad-jwt":
		fail("invalid-jwt")
		return
	case "blocked":
		fail("validation-failed")
		return
	case "stripped":
		delete(data, "__schema")
	case "stripped-fields":
		delete(data, "documents")
	case "no-grants":
		data["__schema"] = map[string]any{
			"queryType": map[string]any{
				"fields": []any{map[string]string{"name": "unrelated"}},
			},
		}
	case "no-predicate":
		data["text"] = map[string]any{"inputFields": []any{}}
	case "no-order":
		data["direction"] = map[string]any{"enumValues": []any{}}
	}

	send(data)
}

func fakeService(t *testing.T, content string) *knowledge.Service {
	t.Helper()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		role := r.Header.Get("X-Hasura-Role")
		if role == "" || r.Header.Get("Authorization") != "Bearer caller" ||
			r.Header.Get("X-Hasura-Admin-Secret") != "" {
			t.Error("wrong caller headers")
		}

		var request struct {
			Query     string `json:"query"`
			Variables struct {
				Where struct {
					ID      map[string]string `json:"id"`
					Content map[string]string `json:"content"`
				} `json:"where"`
				ID string `json:"id"`
			} `json:"variables"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			return
		}

		send := func(v any) {
			if err := json.NewEncoder(w).Encode(map[string]any{"data": v}); err != nil {
				t.Error(err)
			}
		}

		fail := func(code string) {
			if _, err := io.WriteString(
				w,
				`{"data":{"rows":[{"id":"`+docID+`","content":"refund `+marker+`"}]},"errors":[{"message":"`+marker+`","extensions":{"code":"`+code+`"}}]}`,
			); err != nil {
				t.Error(err)
			}
		}
		if strings.Contains(request.Query, "__schema") {
			respondDiscovery(role, send, fail)
			return
		}

		isDoc := strings.Contains(request.Query, "aiKnowledgeDocuments")
		if role == "reject" || role == "doc-down" && isDoc {
			fail("validation-failed")
			return
		}

		if role == "expired" && isDoc {
			fail("invalid-jwt")
			return
		}

		if strings.Contains(request.Query, "title") ||
			strings.Contains(request.Query, "createdAt") ||
			strings.Contains(request.Query, "contentVersion") ||
			strings.Contains(request.Query, "userID") {
			t.Error("unexpected projection")
		}

		empty := map[string]any{"rows": []any{}}
		if role == "invisible" {
			send(empty)
			return
		}

		if request.Variables.ID != "" {
			if request.Variables.ID != docID || !isDoc {
				t.Error("wrong lookup")
			}

			send(map[string]any{"rows": []any{map[string]string{"id": docID, "content": content}}})

			return
		}

		if request.Variables.Where.Content["_ilike"] != "%refund%" ||
			strings.Contains(request.Query, "refund") {
			t.Error("keyword must be a variable")
		}

		if request.Variables.Where.ID["_gt"] != "" {
			if role == "page-down" {
				fail("unexpected")
				return
			}

			send(empty)

			return
		}

		row := map[string]string{"id": memID, "content": "refund note"}
		if isDoc {
			row = map[string]string{"id": docID, "content": content}
		}

		send(map[string]any{"rows": []any{row}})
	}))
	t.Cleanup(server.Close)

	svc, err := knowledge.NewService(server.URL, nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	return svc
}

func TestKnowledgeSearchHTTP(t *testing.T) {
	t.Parallel()
	svc := fakeService(t, "refund guide")
	both := []string{"document", "memory"}

	tests := []struct {
		name, role, extra string
		status            int
		partial           bool
		sources           []string
	}{
		{"default", "ok", "", 200, false, both},
		{"filtered", "ok", `,"source_types":["memory"]`, 200, false, []string{"memory"}},
		{
			"final limit",
			"ok",
			`,"source_types":["memory","document"],"limit":1`,
			200,
			false,
			[]string{"document"},
		},
		{"anonymous schema", "no-grants", "", 200, false, nil},
		{"missing predicate", "no-predicate", "", 200, false, nil},
		{"missing order direction", "no-order", "", 200, false, nil},
		{"no matches", "invisible", "", 200, false, nil},
		{"discovery blocked", "blocked", "", 503, false, nil},
		{"discovery missing", "stripped", "", 503, false, nil},
		{"column discovery missing", "stripped-fields", "", 503, false, nil},
		{"allowlist", "reject", "", 503, false, nil},
		{"filtered failure", "doc-down", `,"source_types":["document"]`, 503, false, nil},
		{"one down", "doc-down", "", 200, true, []string{"memory"}},
		{"later pages fail", "page-down", "", 200, true, both},
		{"invalid token", "bad-jwt", "", 401, false, nil},
		{"token expired during scan", "expired", "", 401, false, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			body := call(t, svc, "search", tt.role, `{"query":" refund "`+tt.extra+`}`, tt.status)
			if tt.status != 200 {
				return
			}

			var result struct {
				Results []struct {
					Source string `json:"source_type"`
				} `json:"results"`
				Partial *bool `json:"partial"`
			}
			if err := json.Unmarshal(
				[]byte(body),
				&result,
			); err != nil || result.Partial == nil || *result.Partial != tt.partial ||
				result.Results == nil {
				t.Fatalf("unexpected result %s", body)
			}

			var sources []string
			for _, r := range result.Results {
				sources = append(sources, r.Source)
			}

			if diff := cmp.Diff(tt.sources, sources); diff != "" {
				t.Fatal(diff)
			}
		})
	}
}

func TestKnowledgeReadHTTP(t *testing.T) {
	t.Parallel()

	text := "🔵refund" + strings.Repeat("x", 8200)
	svc := fakeService(t, text)
	valid := ref(fmt.Sprintf("%x", sha256.Sum256([]byte(text))))

	found := call(t, svc, "search", "ok", `{"query":"refund","source_types":["document"]}`, 200)
	if !strings.Contains(found, `"ref":`+valid) ||
		!strings.Contains(found, `"byte_start":0,"byte_end":512`) {
		t.Fatalf("invalid citation %s", found)
	}

	stale := ref(strings.Repeat("a", 64))

	tests := []struct {
		name, role, ref, extra string
		status, next           int
		content                string
		changed                bool
	}{
		{"default window", "ok", valid, "", 200, 8192, text[:8192], false},
		{"utf8 boundary", "ok", valid, `,"byte_limit":4`, 200, 4, "🔵", false},
		{"continuation", "ok", valid, `,"byte_offset":8192`, 200, 0, text[8192:], false},
		{"offset inside rune", "ok", valid, `,"byte_offset":2`, 400, 0, "", false},
		{"too small", "ok", valid, `,"byte_limit":2`, 400, 0, "", false},
		{"beyond end", "ok", valid, `,"byte_offset":9999999`, 400, 0, "", false},
		{"edit restarts", "ok", stale, `,"byte_offset":9999999,"byte_limit":4`, 200, 4, "🔵", true},
		{"lookup failed", "reject", valid, "", 503, 0, "", false},
		{"unauthorized", "bad-jwt", valid, "", 401, 0, "", false},
		{"row invisible", "invisible", valid, "", 404, 0, "", false},
		{"no root", "no-grants", valid, "", 404, 0, "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			body := call(t, svc, "read", tt.role, `{"ref":`+tt.ref+tt.extra+`}`, tt.status)
			if tt.status == 404 && body != `{"error":"knowledge entry not found"}` {
				t.Fatalf("inconsistent not found: %s", body)
			}

			if tt.status != 200 {
				return
			}

			var result struct {
				Content string `json:"content"`
				Next    int    `json:"next_byte_offset"`
				Changed *bool  `json:"changed"`
			}
			if err := json.Unmarshal(
				[]byte(body),
				&result,
			); err != nil || result.Content != tt.content || result.Next != tt.next || result.Changed == nil || *result.Changed != tt.changed ||
				!strings.Contains(body, valid) {
				t.Fatal("invalid read window or reference")
			}
		})
	}
}

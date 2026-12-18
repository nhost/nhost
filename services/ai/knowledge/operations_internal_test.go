package knowledge

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestMemoryMutation(t *testing.T) {
	t.Parallel()

	const (
		id      = "10000000-0000-0000-0000-000000000001"
		key     = `"id":"` + id + `"`
		edit    = `{` + key + `,"content":"new"}`
		success = `{"data":{"result":{"affected_rows":1}}}`
	)

	columns := fields{
		{Name: "content", Type: typeRef{Kind: "SCALAR", Name: "String"}},
		{Name: "alwaysPresent", Type: typeRef{Kind: "SCALAR", Name: "Boolean"}},
		{Name: "sessionID", Type: typeRef{Kind: "SCALAR", Name: "uuid"}},
		{Name: "userID", Type: typeRef{Kind: "SCALAR", Name: "uuid"}},
	}

	tests := []struct {
		name, verb, input, response string
		variables                   map[string]any
		wantErr                     error
	}{
		{
			"create",
			"insert",
			`{"content":"new"}`,
			success,
			map[string]any{"values": map[string]any{"content": "new", "sessionID": id}},
			nil,
		},
		{
			"edit",
			"update",
			edit,
			success,
			map[string]any{"id": id, "values": map[string]any{"content": "new"}},
			nil,
		},
		{
			"explicit false",
			"update",
			`{` + key + `,"always_present":false}`,
			success,
			map[string]any{"id": id, "values": map[string]any{"alwaysPresent": false}},
			nil,
		},
		{"delete", "delete", `{` + key + `}`, success, map[string]any{"id": id}, nil},
		{"duplicate", "insert", `{"content":"x","content":"new"}`, "", nil, errInvalid},
		{"blank", "insert", `{"content":" "}`, "", nil, errInvalid},
		{"long", "insert", `{"content":"` + strings.Repeat("🔵", 2049) + `"}`, "", nil, errInvalid},
		{"missing", "insert", `{"always_present":true}`, "", nil, errInvalid},
		{"owner", "insert", `{"content":"x","userID":"` + id + `"}`, "", nil, errInvalid},
		{"group", "update", `{` + key + `,"content":"x","group_id":null}`, "", nil, errInvalid},
		{"provenance", "insert", `{"content":"x","sessionID":"` + id + `"}`, "", nil, errInvalid},
		{"insert ID", "insert", `{` + key + `,"content":"x"}`, "", nil, errInvalid},
		{"no ID", "update", `{"content":"x"}`, "", nil, errInvalid},
		{"empty edit", "update", `{` + key + `}`, "", nil, errInvalid},
		{"null", "update", `{` + key + `,"always_present":null}`, "", nil, errInvalid},
		{"where", "delete", `{"where":{}}`, "", nil, errInvalid},
		{"operator", "delete", `{"id":{"_neq":null}}`, "", nil, errInvalid},
		{"malformed UUID", "delete", `{"id":"bad"}`, "", nil, errInvalid},
		{
			"rejected",
			"update",
			edit,
			`{"errors":[{"message":"sensitive","extensions":{"code":"permission-error"}}]}`,
			map[string]any{"id": id, "values": map[string]any{"content": "new"}},
			errGraphQLRejected,
		},
		{
			"partial",
			"update",
			edit,
			`{"data":{"result":{"affected_rows":1}},"errors":[{"message":"sensitive"}]}`,
			map[string]any{"id": id, "values": map[string]any{"content": "new"}},
			ErrMutationUnconfirmed,
		},
		{
			"missing count",
			"update",
			edit,
			`{"data":{"result":{}}}`,
			map[string]any{"id": id, "values": map[string]any{"content": "new"}},
			ErrMutationUnconfirmed,
		},
		{
			"transport",
			"update",
			edit,
			"",
			map[string]any{"id": id, "values": map[string]any{"content": "new"}},
			ErrMutationUnconfirmed,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			calls := 0
			s := Service{
				tables: map[string]table{memory: {list: "aiKnowledgeMemories"}},
				client: &graphqlClient{
					endpoint: "http://hasura",
					http: doFunc(func(r *http.Request) (*http.Response, error) {
						calls++

						var request struct {
							Query     string         `json:"query"`
							Variables map[string]any `json:"variables"`
						}
						if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
							t.Fatal(err)
						}

						if !strings.Contains(request.Query, tt.verb+"AiKnowledgeMemories") ||
							strings.Contains(request.Query, "returning") ||
							strings.Contains(request.Query, id) ||
							tt.verb != "insert" &&
								!strings.Contains(request.Query, "where:{id:{_eq:$id}}") {
							t.Fatal("unexpected mutation")
						}

						if diff := cmp.Diff(tt.variables, request.Variables); diff != "" {
							t.Fatal(diff)
						}

						if tt.response == "" {
							return nil, io.ErrUnexpectedEOF
						}

						return &http.Response{
							StatusCode: http.StatusOK,
							Body:       io.NopCloser(strings.NewReader(tt.response)),
						}, nil
					}),
				},
			}

			allowed, session := columns, ""
			switch tt.verb {
			case "insert":
				session = id
			case "delete":
				allowed = nil
			}

			got, err := s.memoryWrite(nil, tt.verb, allowed, session)(t.Context(), tt.input)
			if !errors.Is(err, tt.wantErr) ||
				err != nil && (got != "" || strings.Contains(err.Error(), "sensitive")) ||
				err == nil && got != `{"affected_rows":1}` {
				t.Fatal("unexpected mutation outcome")
			}

			if calls > 1 || (calls == 0) != (tt.variables == nil) {
				t.Fatalf("unexpected dispatch count: %d", calls)
			}
		})
	}
}

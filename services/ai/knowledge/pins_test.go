package knowledge_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/nhost/nhost/services/ai/knowledge"
)

func TestKnowledgePinsAdminGuard(t *testing.T) {
	t.Parallel()

	svc := fakeService(t, "")

	tests := []struct {
		name       string
		roles      []string
		skipBearer bool
	}{
		{"absent", nil, false},
		{"empty", []string{" "}, false},
		{"admin", []string{"admin"}, true},
		{"normalized", []string{" AdMiN "}, true},
		{"ambiguous", []string{"member", "admin"}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			bearer := http.Header{"Authorization": {"Bearer caller"}, "X-Hasura-Role": tt.roles}
			if skipped := svc.PinnedMemories(bearer) == nil; skipped != tt.skipBearer {
				t.Fatalf("bearer reader skipped: got %t, want %t", skipped, tt.skipBearer)
			}

			for _, key := range []string{"X-Hasura-Admin-Secret", "X-Hasura-Access-Key"} {
				h := http.Header{key: {"fixture"}, "X-Hasura-Role": tt.roles}
				if svc.PinnedMemories(h) != nil {
					t.Fatal("allowed automatic administrator context")
				}
			}
		})
	}
}

func TestKnowledgePinsReader(t *testing.T) {
	t.Parallel()

	const row = `{"content":"note","alwaysPresent":true}`

	tests := []struct {
		name, response string
		want           []string
	}{
		{
			"masked",
			`{"data":{"rows":[{"alwaysPresent":true,"content":null},` + row + `,{"content":"masked","alwaysPresent":null},{"content":"off","alwaysPresent":false}]}}`,
			[]string{"note"},
		},
		{"partial", `{"data":{"rows":[` + row + `]},"errors":[{"message":"sensitive"}]}`, nil},
		{"oversized", `{"data":{"rows":[` + strings.Repeat(row+",", 20) + row + `]}}`, nil},
		{"invalid", `{"data":{"rows":{}}}`, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			srv := httptest.NewServer(
				http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.Header.Get("Authorization") != "Bearer caller" ||
						r.Header.Get("X-Hasura-Role") != "member" {
						t.Error("wrong caller")
					}

					var request struct {
						Query string `json:"query"`
					}
					if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
						t.Error(err)
						return
					}

					if strings.Contains(request.Query, "__schema") {
						// Neither ID access nor an explicit search tool is necessary.
						data := discoveryData()
						data["memories"] = json.RawMessage(
							`{"fields":[{"name":"content","type":{"kind":"SCALAR","name":"String"}},{"name":"alwaysPresent","type":{"kind":"SCALAR","name":"Boolean"}}]}`,
						)
						data["memFilter"] = json.RawMessage(
							`{"inputFields":[{"name":"content","type":{"kind":"INPUT_OBJECT","name":"String_comparison_exp"}},{"name":"alwaysPresent","type":{"kind":"INPUT_OBJECT","name":"Boolean_comparison_exp"}}]}`,
						)
						data["memOrder"] = json.RawMessage(
							`{"inputFields":[{"name":"content","type":{"kind":"ENUM","name":"order_by"}}]}`,
						)
						data["text"] = json.RawMessage(
							`{"inputFields":[{"name":"_is_null","type":{"kind":"SCALAR","name":"Boolean"}}]}`,
						)

						data["boolean"] = json.RawMessage(
							`{"inputFields":[{"name":"_eq","type":{"kind":"SCALAR","name":"Boolean"}}]}`,
						)
						if err := json.NewEncoder(w).
							Encode(map[string]any{"data": data}); err != nil {
							t.Error(err)
						}

						return
					}

					for _, clause := range []string{"alwaysPresent:{_eq:true}", "order_by:[{content:asc}]", "limit:20"} {
						if !strings.Contains(request.Query, clause) {
							t.Errorf("missing clause %q", clause)
						}
					}

					if _, err := io.WriteString(w, tt.response); err != nil {
						t.Error(err)
					}
				}),
			)
			t.Cleanup(srv.Close)

			s, err := knowledge.NewService(srv.URL, nil, nil)
			if err != nil {
				t.Fatal(err)
			}

			h := http.Header{"Authorization": {"Bearer caller"}, "X-Hasura-Role": {"member"}}
			read := s.PinnedMemories(h)
			h.Set("X-Hasura-Role", "admin")

			if diff := cmp.Diff(tt.want, read(t.Context())); diff != "" {
				t.Fatal(diff)
			}
		})
	}
}

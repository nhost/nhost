package knowledge_test

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestKnowledgeOperations(t *testing.T) {
	t.Parallel()

	svc := fakeService(t, "refund guide")

	tests := []struct {
		role                      string
		search, read, unavailable bool
	}{
		{"member", true, true, false},
		{"no-grants", false, false, false},
		{"no-order", false, true, false},
		{"blocked", false, false, true},
		{"bad-jwt", false, false, true},
	}
	for _, tt := range tests {
		t.Run(tt.role, func(t *testing.T) {
			t.Parallel()

			h := http.Header{"Authorization": {"Bearer caller"}, "X-Hasura-Role": {tt.role}}

			ops, err := svc.Operations(t.Context(), h, "session")
			if (err != nil) != tt.unavailable || (ops.Search != nil) != tt.search ||
				(ops.Read != nil) != tt.read ||
				ops.Create != nil ||
				ops.Update != nil ||
				ops.Delete != nil {
				t.Fatalf("unexpected operations for %s", tt.role)
			}

			if !tt.search {
				return
			}

			h.Set("X-Hasura-Role", "blocked")

			for _, invalid := range []string{`{"query":"refund","source_types":[]}`, `{"query":"refund","source_types":null}`, `{"query":"refund","source_types":["other"]}`, `{"query":"refund","source_types":["memory"],"source_types":["document"]}`, `{"query":"refund","role":"admin"}`} {
				if got, err := ops.Search(t.Context(), invalid); got != "" || err == nil {
					t.Fatal("invalid filter was accepted")
				}
			}

			const search = `{"query":"refund","source_types":["document"]}`

			got, err := ops.Search(t.Context(), search)
			if err != nil {
				t.Fatal(err)
			}

			if diff := cmp.Diff(call(t, svc, "search", tt.role, search, 200), got); diff != "" {
				t.Fatal(diff)
			}

			read := `{"ref":` + ref(fmt.Sprintf("%x", sha256.Sum256([]byte("refund guide")))) + `}`

			got, err = ops.Read(t.Context(), read)
			if err != nil {
				t.Fatal(err)
			}

			if diff := cmp.Diff(call(t, svc, "read", tt.role, read, 200), got); diff != "" {
				t.Fatal(diff)
			}
		})
	}
}

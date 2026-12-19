package knowledge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
)

func TestDiscoveryDeadline(t *testing.T) {
	t.Parallel()

	client := &graphqlClient{
		endpoint: "http://hasura",
		http: doFunc(func(r *http.Request) (*http.Response, error) {
			deadline, ok := r.Context().Deadline()
			if !ok || time.Until(deadline) > 2*time.Second || time.Until(deadline) <= 0 {
				t.Fatal("discovery deadline not bounded")
			}

			return nil, context.DeadlineExceeded
		}),
	}

	s := Service{
		client: client,
		tables: map[string]table{document: {list: "docs"}, memory: {list: "notes"}},
	}
	if caps, err := s.discover(
		t.Context(),
		nil, autoEmbeddings,
	); caps != nil ||
		!errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("unexpected capabilities or timeout: %+v, %v", caps, err)
	}
}

// Apply the requested Hasura keyset and limit to the caller's visible rows.
func documentResponse(t *testing.T, r *http.Request, docs []map[string]string) (int, []byte) {
	t.Helper()

	var req struct {
		Variables struct {
			Where map[string]map[string]string `json:"where"`
			Limit int                          `json:"limit"`
		} `json:"variables"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		t.Fatal(err)
	}

	after := req.Variables.Where["id"]["_gt"]
	for len(docs) > 0 && docs[0]["id"] <= after {
		docs = docs[1:]
	}

	limit := req.Variables.Limit
	rows := docs[:min(limit, len(docs))]

	body, err := json.Marshal(map[string]any{"data": map[string]any{"rows": rows}})
	if err != nil {
		t.Fatal(err)
	}

	return limit, body
}

func TestDocumentPages(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		count     int
		largeFrom int
		padding   string
		limits    []int
	}{
		{"100 small documents", 100, 100, "", []int{16, 16, 16, 16, 16, 16, 16, 16}},
		{"shrink after first page", 26, 16, strings.Repeat("x", 64<<10), []int{16, 16, 4, 4, 4, 4}},
		{
			"escaped 1 MiB document",
			1,
			0,
			strings.Repeat("\x01", 1<<20-len("match")),
			[]int{16, 4, 1, 1},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			docs := make([]map[string]string, tt.count)
			for i := range docs {
				id := fmt.Sprintf("10000000-0000-0000-0000-%012d", i+1)

				content := "match" + strings.Repeat("x", 1024)
				if i >= tt.largeFrom {
					content = "match" + tt.padding
				}

				if tt.count > 1 && i == tt.count-1 {
					content += " match"
				}

				docs[i] = map[string]string{"id": id, "content": content}
			}

			var limits []int

			remaining := int64(graphqlResponseLimit)
			client := graphqlClient{
				endpoint: "http://hasura",
				http: doFunc(func(r *http.Request) (*http.Response, error) {
					limit, body := documentResponse(t, r, docs)
					limits = append(limits, limit)

					charged := len(body)
					if limit > 1 {
						charged = min(charged, documentPageBytes+1)
					}

					remaining -= int64(charged)

					return &http.Response{
						StatusCode: http.StatusOK,
						Body:       io.NopCloser(bytes.NewReader(body)),
					}, nil
				}),
			}
			n := nativeSource{table: table{list: "docs"}, transfer: client.transfer(nil)}

			rank := n.scan(t.Context(), document, searchRequest{Query: "match", Limit: 1})
			if rank.err != nil || rank.partial || len(rank.matches) != 1 ||
				rank.matches[0].result.Ref.ID != docs[tt.count-1]["id"] {
				t.Fatalf(
					"missing best match: %v, partial=%t, pages=%v",
					rank.err,
					rank.partial,
					limits,
				)
			}

			if diff := cmp.Diff(tt.limits, limits); diff != "" {
				t.Fatalf("page sizes (-want +got): %s", diff)
			}

			if n.transfer.remaining != remaining || remaining < 0 {
				t.Fatalf("budget after retries: %d, want %d", n.transfer.remaining, remaining)
			}
		})
	}
}

func TestDocumentPageFailure(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		body         string
		transportErr error
		want         error
	}{
		{"denied", `{"errors":[{"extensions":{"code":"invalid-jwt"}}]}`, nil, errCredentials},
		{
			"query failed",
			`{"data":{"rows":[]},"errors":[{"message":"blocked"}]}`,
			nil,
			errGraphQLUnavailable,
		},
		{"bad page", `{"data":{"rows":null}}`, nil, errGraphQLUnavailable},
		{"timeout", "", context.DeadlineExceeded, context.DeadlineExceeded},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			calls := 0
			client := graphqlClient{
				endpoint: "http://hasura",
				http: doFunc(func(*http.Request) (*http.Response, error) {
					calls++

					if tt.transportErr != nil {
						return nil, tt.transportErr
					}

					return &http.Response{
						StatusCode: http.StatusOK,
						Body:       io.NopCloser(strings.NewReader(tt.body)),
					}, nil
				}),
			}
			n := nativeSource{table: table{list: "docs"}, transfer: client.transfer(nil)}

			rank := n.scan(t.Context(), document, searchRequest{Query: "match", Limit: 1})
			if !errors.Is(rank.err, tt.want) || calls != 1 {
				t.Fatalf("got %v in %d calls, want %v in one call", rank.err, calls, tt.want)
			}
		})
	}
}

func TestCumulativeSourceBudget(t *testing.T) {
	t.Parallel()

	const body = `{"data":{"rows":[{"id":"00000000-0000-0000-0000-000000000001","content":"visible"}]}}`

	calls := 0
	client := graphqlClient{
		endpoint: "http://hasura",
		http: doFunc(func(*http.Request) (*http.Response, error) {
			calls++

			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(body)),
			}, nil
		}),
	}
	n := nativeSource{table: table{list: "docs"}, transfer: client.transfer(nil)}
	n.transfer.remaining = int64(2*len(body) - 1)

	rank := n.scan(t.Context(), document, searchRequest{Query: "visible", Limit: 5})
	if rank.err != nil || !rank.partial || len(rank.matches) != 1 || calls != 2 ||
		n.transfer.remaining >= 0 {
		t.Fatalf("cumulative transfer limit: %+v, calls=%d", rank, calls)
	}

	if _, err := n.transfer.execute(
		t.Context(),
		"{unused}",
		nil,
	); !errors.Is(err, errGraphQLLimit) ||
		calls != 2 {
		t.Fatal("issued a request after budget exhaustion")
	}
}

func TestReciprocalRankMerge(t *testing.T) {
	t.Parallel()

	literal := regexp.MustCompile(`(?i)word`)

	var docs, memories ranking
	docs.add(document, row{ID: "a", Content: "word"}, literal)
	docs.add(document, row{ID: "b", Content: "word WORD"}, literal)
	docs.add(document, row{ID: "c", Content: "not a match"}, literal)
	memories.add(memory, row{ID: "d", Content: "word"}, literal)
	sortMatches(docs.matches)

	if len(docs.matches) != 2 || docs.matches[0].result.Ref.ID != "b" {
		t.Fatal("only visible keyword occurrences should rank")
	}

	shared := ranking{matches: []match{docs.matches[1]}}

	tests := []struct {
		name  string
		ranks []ranking
		want  []string
	}{
		{"source order", []ranking{docs, memories}, []string{"b", "d", "a"}},
		{"reverse order", []ranking{memories, docs}, []string{"b", "d", "a"}},
		{
			"same citation in two rankings",
			[]ranking{memories, docs, shared},
			[]string{"a", "b", "d"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			result, err := merge(tt.ranks, 10)
			if err != nil || result.Partial {
				t.Fatalf("merge: %+v, %v", result, err)
			}

			var got []string
			for _, r := range result.Results {
				got = append(got, r.Ref.ID)
			}

			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Fatal(diff)
			}
		})
	}
}

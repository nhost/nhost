package knowledge

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"unicode/utf8"
)

type checkScorer struct {
	calls int
}

func (*checkScorer) Current() bool { return true }

func (s *checkScorer) Best(
	_ context.Context,
	source, id string,
	version int64,
	content string,
) (int, int, float64, bool) {
	s.calls++

	if source != document || !validID(id) || version != 9007199254740993 || len(content) != 600 {
		return 0, 0, 0, false
	}

	switch content[0] {
	case 'a':
		return 0, len(content), -1, true
	case 'b':
		return 0, len(content), 0.2, true
	case 'c':
		return 0, len(content), 0.9, true
	default:
		return 0, 0, 0, false
	}
}

func TestSemanticScan(t *testing.T) {
	t.Parallel()

	const id = "10000000-0000-0000-0000-00000000000"

	text := strings.Repeat("🔵", 149) + "end"
	page := fmt.Sprintf(`{"data":{"rows":[
{"id":"%s1","content":null,"contentVersion":1},
{"id":"%s2","content":"redacted version","contentVersion":null},
{"id":"%s3","content":%q,"contentVersion":"9007199254740993"},
{"id":"%s4","content":%q,"contentVersion":9007199254740993},
{"id":"%s5","content":%q,"contentVersion":9007199254740993},
{"id":"%s6","content":%q,"contentVersion":9007199254740993},
{"id":null,"content":"redacted ID","contentVersion":1}
]}}`, id, id, id, "a"+text, id, "b"+text, id, "c"+text, id, "missing")
	client := graphqlClient{
		endpoint: "http://hasura",
		http: doFunc(func(*http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(page)),
			}, nil
		}),
	}

	var scorer checkScorer

	n := nativeSource{table: table{list: "docs"}, transfer: client.transfer(nil)}

	rank := n.semanticScan(t.Context(), document, maxLimit, &scorer)
	if scorer.calls != 4 || rank.err != nil || !rank.partial || len(rank.matches) != 2 {
		t.Fatalf(
			"expected 4 candidates, 2 matches and one missing vector, got %d calls, %+v",
			scorer.calls,
			rank,
		)
	}

	for i, suffix := range []string{"5", "4"} {
		result := rank.matches[i].result
		if result.Ref.ID != id+suffix || result.End > excerptBytes ||
			!utf8.ValidString(result.Excerpt) ||
			len(result.Excerpt) != result.End ||
			result.End != 509 {
			t.Errorf("unexpected result %d: %s (%d bytes)", i, result.Ref.ID, result.End)
		}
	}
}

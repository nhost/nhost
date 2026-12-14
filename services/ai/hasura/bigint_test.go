package hasura_test

import (
	"encoding/json"
	"testing"

	"github.com/gqlgo/gqlgenc/graphqljson"
	"github.com/nhost/nhost/services/ai/hasura"
)

func TestBigIntCursors(t *testing.T) {
	t.Parallel()

	const want = 9007199254740993 // Not exactly representable as a float64.

	for _, tc := range []struct {
		name, value string
		invalid     bool
	}{
		{"number", `9007199254740993`, false},
		{"string", `"9007199254740993"`, false},
		{"overflow", `"9223372036854775808"`, true},
		{"fraction", `1.5`, true},
		{"not numeric", `"bad"`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var (
				messages   hasura.GetAgentMessages
				checkpoint hasura.GetContextCheckpoint
			)
			for _, target := range []struct {
				data string
				out  any
			}{
				{`{"aiAgentMessages":[{"seq":` + tc.value + `}]}`, &messages},
				{`{"aiAgentContextCheckpoint":{"throughSeq":` + tc.value + `}}`, &checkpoint},
			} {
				err := graphqljson.UnmarshalData([]byte(target.data), target.out)
				if (err != nil) != tc.invalid {
					t.Fatalf("decoding %s: %v", target.data, err)
				}
			}

			if tc.invalid {
				return
			}

			seq := messages.AiAgentMessages[0].Seq
			if seq != want || checkpoint.AiAgentContextCheckpoint.ThroughSeq != want {
				t.Fatal("lost cursor precision")
			}

			data, err := json.Marshal(hasura.BigintComparisonExp{Gt: &seq})
			if err != nil || string(data) != `{"_gt":9007199254740993}` {
				t.Fatalf("cursor filter: %s, %v", data, err)
			}
		})
	}
}

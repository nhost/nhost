package agents

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/nhost/nhost/services/ai/agents/mock"
	"github.com/nhost/nhost/services/ai/agents/provider"
	providermock "github.com/nhost/nhost/services/ai/agents/provider/mock"
	"github.com/nhost/nhost/services/ai/agents/tool"
	"github.com/nhost/nhost/services/ai/hasura"
	"go.uber.org/mock/gomock"
)

func TestSessionRecall(t *testing.T) {
	t.Parallel()

	records := []messageRecord{
		{id: "a", Role: "user", Content: "Find Stripe orders"},
		{
			id:   "b",
			Role: "assistant",
			ToolCalls: []provider.ToolCall{
				{
					Name:             "fetch",
					Arguments:        `{"query":"orders"}`,
					ProviderMetadata: []byte(`"secret"`),
				},
			},
		},
		{
			id:       "c",
			Role:     "tool",
			ToolName: "fetch",
			Content:  "Stripe orders: " + strings.Repeat("🔑", 500),
		},
		{id: "d", Role: "tool", ToolName: "recall", Content: "secret"},
	}
	for _, tc := range []struct {
		name, args, contains string
		invalid              bool
	}{
		{"query", `{"query":"ORDERS stripe"}`, "[c tool fetch]", false},
		{"page", `{"query":"ORDERS stripe","page":2}`, "Find Stripe", false},
		{"expand", `{"expand":["b"]}`, `fetch {"query":"orders"}`, false},
		{"range", `{"range":["a","c"],"page":2}`, "[b assistant", false},
		{"other session", `{"expand":["other"]}`, "No matching", false},
		{"no recursion", `{"expand":["d"]}`, "No matching", false},
		{"private", `{"query":"secret"}`, "No matching", false},
		{"byte range", `{"expand":["c"],"offset":15,"limit":8}`, "🔑🔑\n[next offset: 23]", false},
		{"mixed", `{"expand":["a"],"query":"a"}`, "", true},
		{"scope", `{"query":"a","session_id":"other"}`, "", true},
		{"short range", `{"range":["a"]}`, "", true},
		{"negative", `{"expand":["c"],"offset":-1}`, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			r := sessionRecall{config: recallConfig{MaxTokens: 64, MaxResults: 1}, records: records}

			got, err := r.Execute(t.Context(), tc.args, slog.Default())
			if (err != nil) != tc.invalid || !strings.Contains(got, tc.contains) ||
				strings.Contains(got, "secret") ||
				!utf8.ValidString(got) ||
				len(got) > 192 {
				t.Errorf("recall: %q, %v", got, err)
			}
		})
	}
}

func TestRecallDuringLoop(t *testing.T) {
	t.Parallel()
	ctrl := gomock.NewController(t)
	hc := mock.NewMockhasuraClient(ctrl)
	captured := captureMessages(hc, 1)
	p := providermock.NewMockProvider(ctrl)
	history := configuredHistory(
		t,
		`{"context_window":4096,"tool_results":{"max_tokens":128}}`,
		messageRecord{id: "start", Role: "user", Content: "read"},
	)
	registry := tool.NewRegistry()
	history.registerRecall(t.Context(), registry, slog.Default())

	original := strings.Repeat("x", 4000) + "last word"
	mustRegister(t, registry, &fakeTool{name: "fetch", result: original})

	var (
		ref   string
		calls int
	)
	p.EXPECT().
		StreamResponse(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, req provider.StreamRequest) <-chan provider.Event {
			calls++
			last := req.Messages[len(req.Messages)-1]

			call := &provider.ToolCall{ID: "fetch-1", Name: "fetch", Arguments: `{}`}
			switch calls {
			case 2:
				_, suffix, ok := strings.Cut(last.Content, "message ")
				if !ok {
					t.Fatalf("no reference: %s", last.Content)
				}

				ref = strings.TrimSuffix(suffix, "]")
				call = &provider.ToolCall{
					ID:        "recall-1",
					Name:      "recall",
					Arguments: fmt.Sprintf(`{"expand":["%s"],"offset":4000}`, ref),
				}
			case 3:
				if !strings.Contains(last.Content, "last word") {
					t.Fatal("in-flight tool result not available")
				}

				return eventChan(
					provider.NewContentDeltaEvent("done"),
					provider.NewCompleteEvent(provider.StopReasonEndTurn),
				)
			}

			return eventChan(
				provider.NewToolEvent(provider.EventToolUseDone, call),
				provider.NewCompleteEvent(provider.StopReasonToolUse),
			)
		}).
		Times(3)

	svc := &Service{hasura: hc}
	svc.runAndPersist(
		t.Context(),
		slog.Default(),
		&fakeWriter{},
		p,
		registry,
		history,
		newTurn("session", &hasura.GetAgent_AiAgent{Model: "test"}, nil),
		nil,
	)

	rows := *captured
	if len(rows) != 5 || deptr(rows[1].ID) != ref || deptr(rows[1].Content) != original ||
		deptr(rows[3].ToolName) != "recall" {
		t.Fatal("missing ID or altered stored result")
	}
}

func TestRecallOptOut(t *testing.T) {
	t.Parallel()

	for _, config := range []string{`{}`, `{"context_window":4096,"recall":{"enabled":false}}`} {
		t.Run(config, func(t *testing.T) {
			t.Parallel()
			h := configuredHistory(t, config)
			r := tool.NewRegistry()
			h.registerRecall(t.Context(), r, slog.Default())

			if r.Len() != 0 {
				t.Fatal("recall enabled")
			}
		})
	}
}

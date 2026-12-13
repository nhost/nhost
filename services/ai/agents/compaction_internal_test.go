package agents

import (
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/nhost/nhost/services/ai/agents/provider"
	providermock "github.com/nhost/nhost/services/ai/agents/provider/mock"
	"github.com/nhost/nhost/services/ai/agents/tool"
	"go.uber.org/mock/gomock"
)

func TestCompactionBoundaries(t *testing.T) {
	t.Parallel()

	call := provider.ToolCall{
		ID:               "id",
		Name:             "query",
		Arguments:        `{}`,
		ProviderMetadata: []byte(`"opaque"`),
	}
	records := []messageRecord{
		{id: "ask", Role: "user", Content: "Europe only"},
		{
			id:        "reply",
			Role:      "assistant",
			Content:   strings.Repeat("long answer ", 400),
			ToolCalls: []provider.ToolCall{call},
		},
		{
			id:         "result",
			Role:       "tool",
			ToolName:   "query",
			Content:    "private output",
			ToolCallID: "id",
			status:     statusDenied,
		},
		{id: "now", Role: "user", Content: "continue"},
		{
			id:   "call",
			Role: "assistant", ToolCalls: []provider.ToolCall{call},
		},
		{
			id:         "tool",
			Role:       "tool",
			ToolName:   "query",
			Content:    "latest result",
			ToolCallID: "id",
		},
	}
	h := configuredHistory(t, `{"context_window":2048}`, records...)
	reg := tool.NewRegistry()
	h.registerRecall(t.Context(), reg, slog.Default())

	req, err := h.prepare("model", "system", reg.Definitions(), nil)
	if err != nil {
		t.Fatal(err)
	}

	if len(req.Messages) != 4 || req.SystemPrompt != "system" || h.view.cut != 3 {
		t.Fatalf("unexpected view: %+v", req)
	}

	summary := req.Messages[0]
	if summary.Role != provider.RoleUser || !strings.Contains(summary.Content, "Europe only") ||
		!strings.Contains(summary.Content, "denied") ||
		!strings.Contains(summary.Content, "result tool") ||
		strings.Contains(summary.Content, "opaque") ||
		strings.Contains(summary.Content, "private output") {
		t.Errorf("unsafe or incomplete summary: %s", summary.Content)
	}

	for i, m := range req.Messages[1:] {
		if diff := cmp.Diff(records[3+i].Message, m); diff != "" {
			t.Fatal(diff)
		}
	}

	again, err := h.prepare("model", "system", reg.Definitions(), nil)
	if err != nil {
		t.Fatal(err)
	}

	if diff := cmp.Diff(req, again); diff != "" {
		t.Fatal(diff)
	}

	got, err := h.recall.Execute(t.Context(), `{"expand":["result"]}`, slog.Default())
	if err != nil || !strings.Contains(got, "private output") {
		t.Fatalf("recall after compaction: %q, %v", got, err)
	}
}

func TestContextEvents(t *testing.T) {
	t.Parallel()
	ctrl := gomock.NewController(t)
	p := providermock.NewMockProvider(ctrl)
	expectStreamResponses(
		p,
		eventChan(
			provider.NewContentDeltaEvent("done"),
			provider.NewCompleteEvent(provider.StopReasonEndTurn),
		),
	)

	w := &fakeWriter{}
	h := configuredHistory(
		t,
		`{"context_window":2048}`,
		messageRecord{
			id:   "old",
			Role: "user", Content: strings.Repeat("old", 2000),
		},
		messageRecord{id: "new", Role: "user", Content: "now"},
	)

	res, err := h.run(t.Context(), p, "model", "system", tool.NewRegistry(), w, slog.Default())
	if err != nil {
		t.Fatal(err)
	}

	if len(res.Messages) != 1 || res.Messages[0].Content != "done" || len(w.events) != 3 {
		t.Fatalf("unexpected persisted messages or events: %+v %v", res, w.events)
	}

	for i, name := range []string{"context_compacted:", "context_usage:"} {
		raw, ok := strings.CutPrefix(w.events[i], name)
		if !ok || !json.Valid([]byte(raw)) || strings.Contains(raw, "old") {
			t.Errorf("bad event %s", w.events[i])
		}
	}

	if !strings.Contains(w.events[0], `"messages_compacted":1`) ||
		!strings.Contains(w.events[1], `"reserved_output_tokens":256`) {
		t.Fatal(w.events)
	}
}

func TestCompactionLimits(t *testing.T) {
	t.Parallel()

	for _, config := range []string{`{"strategy":"unknown"}`, `{"trigger_ratio":0.3,"target_ratio":0.4}`, `{"max_summary_tokens":-1}`, `{"keep_recent_tokens":-1}`} {
		t.Run(config, func(t *testing.T) {
			t.Parallel()

			if _, err := newBudget(
				[]byte(`{"context_window":128000,"compaction":` + config + `}`),
			); err == nil {
				t.Error("invalid policy accepted")
			}
		})
	}
}

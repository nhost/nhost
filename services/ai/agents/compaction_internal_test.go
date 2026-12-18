package agents

import (
	"encoding/json"
	"errors"
	"log/slog"
	"strconv"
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
		{
			Role: provider.RoleAssistant,
			ToolCalls: []provider.ToolCall{
				{ID: "lookup", Name: recallName, Arguments: `{"query":"Europe"}`},
			},
		},
		{
			id:         "recalled",
			Role:       provider.RoleTool,
			ToolName:   recallName,
			ToolCallID: "lookup",
			Content:    "previous recall output",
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

	if len(req.Messages) != 4 || req.SystemPrompt != "system" || h.view.cut != 5 {
		t.Fatalf("unexpected view: %+v", req)
	}

	summary := req.Messages[0]
	if summary.Role != provider.RoleUser || !strings.Contains(summary.Content, "Europe only") ||
		!strings.Contains(summary.Content, "denied") ||
		!strings.Contains(summary.Content, "result tool") ||
		strings.Contains(summary.Content, "recall") ||
		strings.Contains(summary.Content, "opaque") ||
		strings.Contains(summary.Content, "private output") {
		t.Errorf("unsafe or incomplete summary: %s", summary.Content)
	}

	for i, m := range req.Messages[1:] {
		if diff := cmp.Diff(records[h.view.cut+i].Message, m); diff != "" {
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

func assertContextEvent(t *testing.T, event, name string, want map[string]int) {
	t.Helper()

	raw, ok := strings.CutPrefix(event, name+":")
	if !ok {
		t.Fatalf("expected %s, got %s", name, event)
	}

	var data map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &data); err != nil {
		t.Fatal(err)
	}

	for key, n := range want {
		if string(data[key]) != strconv.Itoa(n) {
			t.Errorf("%s.%s = %s, want %d", name, key, data[key], n)
		}
	}
}

func TestRepeatedCompaction(t *testing.T) {
	t.Parallel()

	const (
		config   = `{"context_window":2048,"compaction":{"max_summary_tokens":64}}`
		previous = "[prev assistant] \"old\"\n"
		question = "[mid user] \"ask\"\n"
		answer   = "[reply assistant] \"ok\"\n"
	)

	long := strings.Repeat("x", 300)

	medium := strings.Repeat("x", 47)
	for _, tc := range []struct {
		name, user, reply string
		want              []string
	}{
		{"earlier line fits", "ask", "ok", []string{previous, question, answer}},
		{"earlier line no longer fits", medium, "ok", []string{"[mid user] \"" + medium + "\"\n", answer}},
		{"no gap before the answer", long, "ok", []string{answer}},
		{"oversized newest line", "ask", long, []string{"[reply assistant] …\n"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			h := configuredHistory(
				t,
				config,
				messageRecord{
					id:      "first",
					Role:    provider.RoleUser,
					Content: strings.Repeat("x", 6000),
				},
				messageRecord{id: "prev", Role: provider.RoleAssistant, Content: "old"},
				messageRecord{id: "mid", Role: provider.RoleUser, Content: tc.user},
				messageRecord{id: "reply", Role: provider.RoleAssistant, Content: tc.reply},
				messageRecord{id: "current", Role: provider.RoleUser, Content: "now"},
			)

			w := &fakeWriter{}
			if _, err := h.nextRequest(t.Context(), "model", "", nil, nil, w); err != nil {
				t.Fatal(err)
			}

			if h.view.cut != 2 || len(h.view.lines) != 1 || h.view.lines[0] != previous {
				t.Fatalf("unexpected first cut: %+v", h.view)
			}

			call := provider.ToolCall{ID: "lookup", Name: "query", Arguments: "{}"}
			generated := []messageRecord{
				{Role: provider.RoleAssistant, ToolCalls: []provider.ToolCall{call}},
				toolResult(call, strings.Repeat("x", 4600), statusCompleted, nil),
			}

			req, err := h.nextRequest(t.Context(), "model", "", nil, generated, w)
			if err != nil {
				t.Fatal(err)
			}

			if h.view.cut != 4 || len(req.Messages) != 4 || messageTokens(req.Messages[0]) > 64 {
				t.Fatalf("unexpected second cut: %+v", h.view)
			}

			want := summaryHeader + strings.Join(tc.want, "")
			if diff := cmp.Diff(want, req.Messages[0].Content); diff != "" {
				t.Errorf("summary (-want +got): %s", diff)
			}

			if len(w.events) != 4 {
				t.Fatalf("unexpected events: %v", w.events)
			}

			assertContextEvent(t, w.events[2], "context_compacted", map[string]int{
				"messages_compacted": 2, "messages_retained": 3,
			})
		})
	}
}

func TestCalibratedContextEvents(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name                                 string
		estimate, reported, factor, overhead int
	}{
		{"fixed overhead", 100, 250, 1, 150},
		{"proportional", 1024, 2048, 2, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			h := configuredHistory(
				t,
				`{"context_window":4096}`,
				messageRecord{
					id:      "old",
					Role:    provider.RoleUser,
					Content: strings.Repeat("x", 12000),
				},
				messageRecord{id: "new", Role: provider.RoleUser, Content: "now"},
			)
			h.budget.lastEstimate = tc.estimate
			h.budget.observe(&provider.Usage{InputTokens: new(int64(tc.reported))})

			w := &fakeWriter{}

			req, err := h.nextRequest(t.Context(), "model", "", nil, nil, w)
			if err != nil {
				t.Fatal(err)
			}

			if len(w.events) != 2 || len(req.Messages) != 2 {
				t.Fatalf("expected one compaction and usage event: %v", w.events)
			}

			base, err := promptTokens(req.StreamRequest)
			if err != nil {
				t.Fatal(err)
			}

			base += messageTokens(h.messages[1].Message)
			before := (base+messageTokens(h.messages[0].Message))*tc.factor + tc.overhead
			after := (base+messageTokens(req.Messages[0]))*tc.factor + tc.overhead
			assertContextEvent(t, w.events[0], "context_compacted", map[string]int{
				"estimated_tokens_before": before, "estimated_tokens_after": after,
			})
			assertContextEvent(t, w.events[1], "context_usage", map[string]int{
				"context_window": 4096, "reserved_output_tokens": 512,
				"estimated_input_tokens": after, "available_tokens": 3584 - after,
			})
		})
	}
}

func TestCompactionWriteFailureStopsModelCall(t *testing.T) {
	t.Parallel()

	h := configuredHistory(t, `{"context_window":2048}`,
		messageRecord{id: "old", Role: provider.RoleUser, Content: strings.Repeat("old", 2000)},
		messageRecord{id: "new", Role: provider.RoleUser, Content: "now"},
	)
	w := &failOnEventWriter{failEvent: "context_compacted"}
	p := providermock.NewMockProvider(gomock.NewController(t))

	_, err := h.run(t.Context(), p, "model", "", tool.NewRegistry(), w, slog.Default())
	if !errors.Is(err, errEventWriteFailed) || len(w.events) != 1 {
		t.Fatalf("expected failed compaction write only, got %v, %v", w.events, err)
	}
}

func TestCompactionLimits(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		config string
		want   compactionConfig
	}{
		{
			`{"strategy":"vcc","trigger_ratio":0.85,"target_ratio":0.35,"keep_recent_tokens":24000,"max_summary_tokens":4000}`,
			compactionConfig{Strategy: "vcc", Trigger: 0.85, Target: 0.35, Keep: 24000, Summary: 4000},
		},
		{
			`{"trigger_ratio":0.9}`,
			compactionConfig{Strategy: "vcc", Trigger: 0.9, Target: 0.35, Keep: 24000, Summary: 4000},
		},
		{
			`{"target_ratio":0.5}`,
			compactionConfig{Strategy: "vcc", Trigger: 0.85, Target: 0.5, Keep: 24000, Summary: 4000},
		},
		{
			`{"trigger_ratio":1,"target_ratio":0.9,"keep_recent_tokens":1,"max_summary_tokens":64}`,
			compactionConfig{Strategy: "vcc", Trigger: 1, Target: 0.9, Keep: 1, Summary: 64},
		},
		{
			`{"keep_recent_tokens":100000000,"max_summary_tokens":32000}`,
			compactionConfig{Strategy: "vcc", Trigger: 0.85, Target: 0.35, Keep: 100000000, Summary: 32000},
		},
	} {
		t.Run(tc.config, func(t *testing.T) {
			t.Parallel()

			h := configuredHistory(t, `{"context_window":128000,"compaction":`+tc.config+`}`)
			if diff := cmp.Diff(tc.want, h.budget.compaction); diff != "" {
				t.Errorf("compaction settings (-want +got): %s", diff)
			}
		})
	}

	for _, config := range []string{
		`{"strategy":"unknown"}`,
		`{"typo":1}`,
		`{"trigger_ratio":"0.9"}`,
		`{"trigger_ratio":1.01}`,
		`{"trigger_ratio":0.35}`,
		`{"target_ratio":0}`,
		`{"target_ratio":0.9}`,
		`{"trigger_ratio":0.3,"target_ratio":0.4}`,
		`{"trigger_ratio":0.5,"target_ratio":0.5}`,
		`{"trigger_ratio":0.50000000000000001,"target_ratio":0.5}`,
		`{"keep_recent_tokens":0}`,
		`{"keep_recent_tokens":100000001}`,
		`{"keep_recent_tokens":24000.0}`,
		`{"max_summary_tokens":63}`,
		`{"max_summary_tokens":32001}`,
		`{"max_summary_tokens":4000.0}`,
	} {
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

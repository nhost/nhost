package agents

import (
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/google/go-cmp/cmp"
	"github.com/nhost/nhost/services/ai/agents/provider"
)

func TestContextBudget(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		config       string
		limit        int
		invalidField string
	}{
		{`{}`, 0, ""},
		{`{"context_window":1024}`, 896, ""},
		{`{"context_window":4096,"reserve_tokens":100}`, 3996, ""},
		{`{"context_window":1024,"tool_results":{"max_tokens":100000000,"prune_after_turns":2147483647}}`, 896, ""},
		{`{"context_window":1023}`, 0, "context_window"},
		{`{"context_window":128000.0}`, 0, "context_window"},
		{`{"context_window":1024,"reserve_tokens":0}`, 0, "reserve_tokens"},
		{`{"context_window":1024,"reserve_tokens":1024}`, 0, "reserve_tokens"},
		{`{"context_window":1024,"tool_results":{"max_tokens":-3}}`, 0, "max_tokens"},
		{`{"context_window":1024,"tool_results":{"max_tokens":100000001}}`, 0, "max_tokens"},
		{`{"context_window":1024,"tool_results":{"prune_after_turns":2147483648}}`, 0, "prune_after_turns"},
		{`{"context_window":1024,"recall":{"enabled":false}}`, 896, ""},
		{`{"context_window":1024,"recall":{"max_tokens":64,"max_results":1}}`, 896, ""},
		{`{"context_window":1024,"recall":{"max_tokens":16000,"max_results":20}}`, 896, ""},
		{`{"context_window":1024,"recall":{"max_tokens":63}}`, 0, "recall.max_tokens"},
		{`{"context_window":1024,"recall":{"max_tokens":16001}}`, 0, "recall.max_tokens"},
		{`{"context_window":1024,"recall":{"enabled":false,"max_results":0}}`, 0, "recall.max_results"},
		{`{"context_window":1024,"recall":{"max_results":21}}`, 0, "recall.max_results"},
		{`{"context_window":1024,"typo":1}`, 0, "typo"},
	} {
		t.Run(tc.config, func(t *testing.T) {
			t.Parallel()

			b, err := newBudget([]byte(tc.config))
			if tc.invalidField != "" {
				if !errors.Is(err, errContextConfig) ||
					!strings.Contains(err.Error(), tc.invalidField) {
					t.Fatalf("want context config error naming %s, got %v", tc.invalidField, err)
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if b.limit != tc.limit {
				t.Fatalf("limit = %d, want %d", b.limit, tc.limit)
			}
		})
	}
}

func configuredHistory(t *testing.T, config string, records ...messageRecord) conversation {
	t.Helper()

	b, err := newBudget([]byte(config))
	if err != nil {
		t.Fatal(err)
	}

	return conversation{messages: records, budget: b}
}

func TestContextPrunesOnlyRequestCopy(t *testing.T) {
	t.Parallel()

	call := provider.ToolCall{
		ID:               "a",
		Name:             "fetch",
		Arguments:        `{}`,
		ProviderMetadata: []byte(`"opaque"`),
	}
	original := strings.Repeat("🔑", 2000)

	turn := []messageRecord{
		{Role: "assistant", ToolCalls: []provider.ToolCall{call}},
		{
			id:         "reference",
			Role:       "tool",
			ToolCallID: "a",
			ToolName:   "fetch",
			Content:    original,
		},
	}
	for _, config := range []string{`{}`, `{"context_window":2048,"tool_results":{"max_tokens":100}}`} {
		t.Run(config, func(t *testing.T) {
			t.Parallel()
			history := configuredHistory(
				t,
				config,
				messageRecord{Role: "user", Content: "read"},
			)

			req, err := history.prepare("model", "prompt", nil, turn)
			if err != nil {
				t.Fatal(err)
			}

			if diff := cmp.Diff(turn[0].Message, req.Messages[1]); diff != "" {
				t.Fatal(diff)
			}

			result := req.Messages[2]
			if result.ToolCallID != "a" || turn[1].Content != original {
				t.Fatal("changed pairing or mutated source")
			}

			if config == `{}` {
				if result.Content != original {
					t.Fatal("pruned without opting in")
				}

				return
			}

			if !utf8.ValidString(result.Content) || len(result.Content) > 300 ||
				!strings.Contains(result.Content, "reference") {
				t.Fatal("missing bounded reference")
			}
		})
	}
}

func TestContextPruningOrder(t *testing.T) {
	t.Parallel()

	const full = 1200
	for _, tc := range []struct {
		name, config   string
		singleTurn     bool
		oldest, newest int
	}{
		{"pressure trims oldest eligible result", `{"context_window":1400,"tool_results":{"prune_after_turns":1}}`, false, 192, full},
		{"recent results below hard limit", `{"context_window":1400}`, false, full, full},
		{"hard limit trims oldest recent result", `{"context_window":1024,"reserve_tokens":324}`, true, 192, full},
		{"caps relieve pressure before age pruning", `{"context_window":1400,"tool_results":{"max_tokens":200,"prune_after_turns":1}}`, false, 600, 600},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			content := strings.Repeat("x", full)

			h := configuredHistory(t, tc.config)
			// Only the active turn is guaranteed to reach hard-limit pruning intact.
			for i, id := range []string{"old", "new"} {
				if i == 0 || !tc.singleTurn {
					h.messages = append(
						h.messages,
						messageRecord{Role: provider.RoleUser, Content: "read"},
					)
				}

				call := provider.ToolCall{ID: id, Name: "fetch", Arguments: "{}"}
				h.messages = append(
					h.messages,
					messageRecord{
						Role:      provider.RoleAssistant,
						ToolCalls: []provider.ToolCall{call},
					},
					messageRecord{
						id:         "result-" + id,
						Role:       provider.RoleTool,
						ToolCallID: id,
						ToolName:   call.Name,
						Content:    content,
					},
				)
			}

			newest := len(h.messages) - 1
			if !tc.singleTurn {
				h.messages = append(
					h.messages,
					messageRecord{Role: provider.RoleUser, Content: "next"},
				)
			}

			req, err := h.prepare("model", "", nil, nil)
			if err != nil {
				t.Fatal(err)
			}

			if len(req.Messages) != len(h.messages) {
				t.Fatal("pruning changed the number of messages")
			}

			for i, want := range map[int]int{2: tc.oldest, newest: tc.newest} {
				got, original := req.Messages[i], h.messages[i]
				if original.Content != content || got.ToolCallID != original.ToolCallID {
					t.Fatal("mutated history or changed tool pairing")
				}

				if len(got.Content) != want || (want == full && got.Content != content) ||
					(want < full && !strings.HasSuffix(got.Content, original.id+"]")) {
					t.Errorf(
						"result %s: got %d bytes, want %d with original ID if shortened",
						original.id,
						len(got.Content),
						want,
					)
				}
			}
		})
	}
}

func TestContextCalibration(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name     string
		estimate int
		reported int64
		want     int
	}{
		{"small sample adds overhead once", 46, 372, 175000 - 326},
		{"large sample scales", 1024, 2048, 87500},
		{"scale capped at three", 2000, 10000, 175000 / 3},
		{"never expand the window", 2000, 1900, 175000},
		{"overhead consumes entire budget", 46, 200000, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			h := configuredHistory(t, `{"context_window":200000,"reserve_tokens":25000}`)
			h.budget.lastEstimate = tc.estimate
			h.budget.observe(&provider.Usage{InputTokens: &tc.reported})

			if h.budget.limit != tc.want {
				t.Errorf("limit = %d, want %d", h.budget.limit, tc.want)
			}

			if tc.want == 0 {
				if _, err := h.prepare(
					"model",
					"hello",
					nil,
					nil,
				); !errors.Is(
					err,
					errContextLimit,
				) {
					t.Fatalf("zero remaining budget must not disable pruning: %v", err)
				}
			}

			h.budget.observe(&provider.Usage{InputTokens: new(int64(h.budget.lastEstimate))})

			if h.budget.limit != 175000 {
				t.Errorf("previous adjustment leaked: %d", h.budget.limit)
			}
		})
	}
}

func TestContextLimit(t *testing.T) {
	t.Parallel()
	h := configuredHistory(t, `{"context_window":1024}`)

	large := strings.Repeat("q", 3000)
	if _, err := h.prepare("model", large, nil, nil); !errors.Is(err, errContextLimit) {
		t.Errorf("oversized instructions: %v", err)
	}

	if _, err := h.prepare(
		"model",
		"",
		[]provider.ToolDefinition{{Description: large}},
		nil,
	); !errors.Is(
		err,
		errContextLimit,
	) {
		t.Errorf("oversized tools: %v", err)
	}

	if _, err := h.prepare("model", large[:1500], nil, nil); err != nil {
		t.Fatal(err)
	}

	h.budget.observe(&provider.Usage{InputTokens: new(int64(h.budget.lastEstimate * 2))})

	if _, err := h.prepare("model", large[:1500], nil, nil); !errors.Is(err, errContextLimit) {
		t.Errorf("missing calibration: %v", err)
	}
}

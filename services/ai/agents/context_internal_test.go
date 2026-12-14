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

			if tc.limit != 0 && b.limit() != tc.limit {
				t.Fatalf("limit = %d, want %d", b.limit(), tc.limit)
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

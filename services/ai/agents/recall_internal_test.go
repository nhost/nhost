package agents

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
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
		{"no recursion", `{"expand":["d"]}`, "Repeat the original lookup", false},
		{"hidden range", `{"range":["d","d"]}`, "Repeat the original lookup", false},
		{"mixed IDs", `{"expand":["d","a"]}`, "Find Stripe", false},
		{"past mixed range", `{"range":["c","d"],"page":2}`, "No matching", false},
		{"private", `{"query":"secret"}`, "No matching", false},
		{"byte range", `{"expand":["c"],"byte_offset":15,"byte_limit":8}`, "🔑🔑\n[next byte_offset: 23]", false},
		{
			"align to next rune",
			`{"expand":["c"],"byte_offset":16,"byte_limit":4}`,
			"[from byte_offset: 19]\n🔑\n[next byte_offset: 23]",
			false,
		},
		{"mixed", `{"expand":["a"],"query":"a"}`, "", true},
		{"scope", `{"query":"a","session_id":"other"}`, "", true},
		{"short range", `{"range":["a"]}`, "", true},
		{"negative", `{"expand":["c"],"byte_offset":-1}`, "", true},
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

func TestRecallPages(t *testing.T) {
	t.Parallel()

	r := sessionRecall{
		config: recallConfig{MaxTokens: 256, MaxResults: 2},
		records: []messageRecord{
			{id: "a", Role: "user", Content: "Best horror movies"},
			{id: "b", Role: "assistant", Content: "Horror 2026"},
			{id: "c", Role: "tool", ToolName: "fetch", Content: "Horror movies"},
			{id: "d", Role: "assistant", Content: "Horror horror"},
			{id: "e", Role: "user", Content: "Loved that one, anything similar?"},
			{
				id:        "f",
				Role:      "assistant",
				ToolCalls: []provider.ToolCall{{Name: "recall", Arguments: "private"}},
			},
			{id: "g", Role: "tool", ToolName: "recall", Content: "private"},
		},
	}

	const (
		a    = "[a user ]\nBest horror movies\n"
		b    = "[b assistant ]\nHorror 2026\n"
		c    = "[c tool fetch]\nHorror movies\n"
		d    = "[d assistant ]\nHorror horror\n"
		e    = "[e user ]\nLoved that one, anything similar?\n"
		more = "[more: request next page]"
	)

	for _, tc := range []struct{ name, args, want string }{
		{"rank then recency", `{"query":"best horror movies 2026 ranked list","limit":15}`, a + c + more},
		{"nested search limit", `{"query":"best horror movies 2026 ranked list","options":{"limit":15}}`, a + c + more},
		{"next score bucket", `{"query":"best horror movies 2026 ranked list","limit":15,"page":2}`, b + d},
		{"distinct terms", `{"query":"BEST best 2026"}`, b + a},
		{"one result", `{"query":"horror","limit":1,"page":2}`, c + more},
		{"recent skips recall", `{"recent":true}`, e + d + more},
		{"recent next page", `{"recent":true,"limit":2,"page":2}`, c + b + more},
		{"recent last page", `{"recent":true,"limit":1,"page":5}`, a},
		{"range is chronological", `{"range":["b","d"],"limit":1,"page":3}`, d},
		{"expand keeps order", `{"expand":["c","a"]}`, c + a},
		{"past last page", `{"query":"horror","limit":1,"page":5}`, "No matching session messages."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := r.Execute(t.Context(), tc.args, slog.Default())
			if err != nil || got != tc.want {
				t.Errorf("recall = %q, %v; want %q", got, err, tc.want)
			}
		})
	}
}

func TestRecallClippedPartialMatch(t *testing.T) {
	t.Parallel()

	padding := strings.Repeat("K", 300)
	r := sessionRecall{
		config: recallConfig{MaxTokens: 64, MaxResults: 5},
		records: []messageRecord{
			{id: "older", Role: "user", Content: "horror+"},
			{id: "newer", Role: "tool", Content: padding + "Horror+" + strings.Repeat("🔑", 300)},
		},
	}

	got, err := r.Execute(t.Context(), `{"query":"absent horror+","limit":15}`, slog.Default())
	if err != nil || len(got) > 192 || !utf8.ValidString(got) ||
		!strings.Contains(got, "[from byte_offset: 900]\nHorror+") ||
		!strings.Contains(got, "[next byte_offset:") ||
		!strings.HasSuffix(got, "[more: request next page]") {
		t.Fatalf("expected a bounded excerpt around the partial match, got %q, %v", got, err)
	}

	got, err = r.Execute(
		t.Context(),
		`{"query":"absent horror+","limit":15,"page":2}`,
		slog.Default(),
	)
	if err != nil || !strings.Contains(got, "[older user ]") {
		t.Fatalf("token cap skipped a match: %q, %v", got, err)
	}
}

func TestRecallValidationFeedback(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct{ args, hint string }{
		{`{"query":"private","session_id":"private"}`, "top-level"},
		{`{"query":{"range":["a","b"]}}`, "top-level"},
		{`{"query":"private","recent":true}`, "exactly one"},
		{`{"recent":false}`, "exactly one"},
		{`{"query":"private","limit":0}`, "positive limit"},
		{`{"query":"private","options":{"limit":1},"limit":2}`, "beside query"},
		{`{"query":"private","byte_offset":0}`, "one expand ID"},
		{`{"expand":["private"],"offset":4}`, "byte_offset and byte_limit instead of offset and limit"},
		{`{"expand":["a"],"offset":4,"limit":8}`, "instead of offset and limit"},
		{`{"expand":["a"],"offset":4,"byte_limit":8}`, "instead of offset and limit"},
		{`{"expand":["a"],"limit":1}`, "remove limit from expand"},
		{`{"expand":["a"],"byte_offset":4,"limit":1}`, "remove limit from expand"},
		{`{"expand":["a"],"limit":2,"byte_limit":5}`, "remove limit from expand"},
		{`{"expand":["a","b"],"limit":1}`, "remove limit from expand"},
		{`{"expand":["a","b"],"byte_limit":1}`, "one expand ID"},
		{`{"expand":["a"],"byte_limit":0}`, "byte_limit must be positive"},
		{`{"expand":["a"],"byte_offset":-1}`, "starts at 0"},
		{`{"range":["private"]}`, "two message IDs"},
		{`{"recent":true,"page":0}`, "page must be"},
	} {
		t.Run(tc.args, func(t *testing.T) {
			t.Parallel()

			registry := tool.NewRegistry()
			mustRegister(t, registry, &sessionRecall{})

			call := provider.ToolCall{ID: "r1", Name: "recall", Arguments: tc.args}
			writer := &fakeWriter{}

			batch := streamResult{toolCalls: []provider.ToolCall{call}}

			rows, err := batch.executeToolCalls(t.Context(), registry, writer, slog.Default())
			if err != nil || len(rows) != 1 || rows[0].status != statusFailed {
				t.Fatalf("expected a failed tool result, got %+v, %v", rows, err)
			}

			if got := rows[0].Content; !strings.Contains(got, tc.hint) ||
				strings.Contains(got, "private") {
				t.Fatalf("expected safe retry guidance, got %q", got)
			}

			if len(writer.events) != 1 || !strings.Contains(writer.events[0], tc.hint) ||
				strings.Contains(writer.events[0], "private") {
				t.Fatalf("unexpected SSE feedback: %v", writer.events)
			}
		})
	}
}

func TestRecallDefinition(t *testing.T) {
	t.Parallel()

	def := (&sessionRecall{}).Definition()

	fields, ok := def.Parameters["properties"].(map[string]any)
	if !ok {
		t.Fatal("missing recall properties")
	}

	for _, key := range []string{"query", "recent", "range", "expand", "limit", "page", "byte_offset", "byte_limit"} {
		field, _ := fields[key].(map[string]any)

		description, _ := field["description"].(string)
		if description == "" {
			t.Errorf("missing description for %s", key)
		}
	}

	if _, exists := fields["offset"]; exists {
		t.Error("legacy offset should not be advertised")
	}
}

func TestRecallPageBudget(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		config string
		want   int
	}{
		{`{"context_window":1024,"reserve_tokens":1000}`, 64},
		{`{"context_window":4096}`, 896},
		{`{"context_window":4096,"tool_results":{"max_tokens":128}}`, 128},
		{`{"context_window":4096,"recall":{"max_tokens":256}}`, 256},
		{`{"context_window":128000}`, 8000},
	} {
		t.Run(tc.config, func(t *testing.T) {
			t.Parallel()

			h := configuredHistory(t, tc.config)
			h.registerRecall(t.Context(), tool.NewRegistry(), slog.Default())

			if got := h.recall.config.MaxTokens; got != tc.want {
				t.Errorf("recall page cap = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestRecallContinuationInModelRequest(t *testing.T) {
	t.Parallel()

	const (
		id     = "00000000-0000-4000-8000-000000000001"
		expand = `{"expand":["` + id + `"],"byte_offset":20000}`
	)

	for _, tc := range []struct {
		window   int
		args     string
		wantMore bool
	}{
		{1024, expand, false},
		{4096, `{"query":"invoice","limit":1}`, true},
		{8192, expand, false},
	} {
		t.Run(strconv.Itoa(tc.window), func(t *testing.T) {
			t.Parallel()

			source := "invoice " + strings.Repeat("x", 60000)
			fetch := provider.ToolCall{ID: "f", Name: "fetch", Arguments: "{}"}
			h := configuredHistory(
				t,
				fmt.Sprintf(`{"context_window":%d}`, tc.window),
				messageRecord{Role: "user", Content: "read the invoice"},
				messageRecord{Role: "assistant", ToolCalls: []provider.ToolCall{fetch}},
				messageRecord{
					id:         id,
					Role:       "tool",
					ToolName:   fetch.Name,
					ToolCallID: fetch.ID,
					Content:    source,
				},
			)
			registry := tool.NewRegistry()
			h.registerRecall(t.Context(), registry, slog.Default())

			call := provider.ToolCall{ID: "r", Name: "recall", Arguments: tc.args}
			turn := []messageRecord{
				{Role: "assistant", ToolCalls: []provider.ToolCall{call}},
				executeTool(t.Context(), call, registry, slog.Default()),
			}

			req, err := h.prepare("model", "Read the original.", registry.Definitions(), turn)
			if err != nil {
				t.Fatal(err)
			}

			got := req.Messages[len(req.Messages)-1].Content
			if got != turn[1].Content || !strings.Contains(got, "[next byte_offset:") {
				t.Fatalf(
					"lost byte continuation in the model request (%d of %d bytes)",
					len(got),
					len(turn[1].Content),
				)
			}

			if strings.HasSuffix(got, "[more: request next page]") != tc.wantMore {
				t.Errorf("expected next page hint: %v", tc.wantMore)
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
					Arguments: fmt.Sprintf(`{"expand":["%s"],"byte_offset":4000}`, ref),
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

func TestRecallRegistration(t *testing.T) {
	t.Parallel()

	const (
		enabled  = `{"context_window":1024}`
		disabled = `{"context_window":4096,"recall":{"enabled":false}}`
	)

	for _, tc := range []struct {
		name, config string
		resume, want bool
	}{
		{"no context window", `{}`, false, false},
		{"fresh turn", enabled, false, true},
		{"fresh turn opted out", disabled, false, false},
		{"approval resume", enabled, true, true},
		{"approval resume opted out", disabled, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ctrl := gomock.NewController(t)
			hc := mock.NewMockhasuraClient(ctrl)
			expectLoadAgent(hc).ContextConfig = []byte(tc.config)

			history := &hasura.GetAgentMessages{}
			body := `{"message":"hello"}`
			handle := (*Service).HandleStreamMessage
			inserts := 2

			if tc.resume {
				history.AiAgentMessages = pendingApprovalMessages(t, "tc-1")
				body = `{"decisions":[{"tool_call_id":"tc-1","approved":false}]}`
				handle = (*Service).HandleApproveTools
				inserts = 1
			}

			if tc.config != `{}` {
				hc.EXPECT().GetContextCheckpoint(gomock.Any(), handlerTestSessionID).
					Return(checkpointResponse(0, nil), nil)
			}

			hc.EXPECT().
				GetAgentMessages(gomock.Any(), gomock.Any(), new(replayPageSize), hasura.OrderByAsc).
				Return(history, nil)
			captureMessages(hc, inserts)

			p := providermock.NewMockProvider(ctrl)
			p.EXPECT().StreamResponse(gomock.Any(), gomock.Any()).
				DoAndReturn(func(_ context.Context, req provider.StreamRequest) <-chan provider.Event {
					got := slices.ContainsFunc(req.Tools, func(def provider.ToolDefinition) bool {
						return def.Name == "recall"
					})
					if got != tc.want {
						t.Errorf("recall advertised = %v, want %v", got, tc.want)
					}

					return eventChan(
						provider.NewContentDeltaEvent("done"),
						provider.NewCompleteEvent(provider.StopReasonEndTurn),
					)
				})

			c, rec := newHandlerContext(body, handlerTestSessionID)
			handle(handlerTestService(hc, &handlerLockRecorder{}, p), c)
			assertSSE(t, rec, "done")
		})
	}
}

func TestRecallPrunesOnlyEarlierTurns(t *testing.T) {
	t.Parallel()

	content := strings.Repeat("x", 1200)

	history := configuredHistory(t, `{"context_window":4096}`)
	for _, id := range []string{"earlier", "current"} {
		call := provider.ToolCall{ID: id, Name: "recall", Arguments: `{"query":"orders"}`}
		history.messages = append(history.messages,
			messageRecord{Role: provider.RoleUser, Content: "find orders"},
			messageRecord{Role: provider.RoleAssistant, ToolCalls: []provider.ToolCall{call}},
			messageRecord{
				id:         "result-" + id,
				Role:       provider.RoleTool,
				ToolName:   call.Name,
				ToolCallID: id,
				Content:    content,
			},
		)
	}

	req, err := history.prepare("model", "", nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	if got := req.Messages[2].Content; len(got) != 64*bytesPerToken ||
		!strings.HasSuffix(got, "[Truncated recall result. Repeat the original lookup.]") {
		t.Errorf("expected a 64-token excerpt of the earlier recall result, got %q", got)
	}

	if req.Messages[5].Content != content {
		t.Error("shortened recall output from the current turn")
	}

	if history.messages[2].Content != content || history.messages[5].Content != content {
		t.Error("changed the original recall results")
	}
}

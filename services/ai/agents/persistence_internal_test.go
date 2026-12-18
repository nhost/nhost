package agents

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/uuid"
	"github.com/nhost/nhost/services/ai/agents/mock"
	"github.com/nhost/nhost/services/ai/agents/provider"
	providermock "github.com/nhost/nhost/services/ai/agents/provider/mock"
	"github.com/nhost/nhost/services/ai/agents/tool"
	"github.com/nhost/nhost/services/ai/hasura"
	"go.uber.org/mock/gomock"
)

func captureMessages(hc *mock.MockhasuraClient, times int) *[]*hasura.AiAgentMessagesInsertInput {
	var rows []*hasura.AiAgentMessagesInsertInput
	hc.EXPECT().
		InsertAgentMessages(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, objects []*hasura.AiAgentMessagesInsertInput, _ ...any) (*hasura.InsertAgentMessages, error) {
			rows = append(rows, objects...)
			return &hasura.InsertAgentMessages{}, nil
		}).
		Times(times)

	return &rows
}

func assertSavedContext(t *testing.T, body string, rows ...*hasura.AiAgentMessagesInsertInput) {
	t.Helper()

	for _, row := range rows {
		if deptr(row.Role) != provider.RoleAssistant {
			if row.ContextWindow != nil || row.EstimatedInputTokens != nil ||
				row.ReservedOutputTokens != nil || row.AvailableTokens != nil || row.ContextCompaction != nil {
				t.Fatal("non-assistant row has context metrics")
			}

			continue
		}

		before, data, ok := strings.Cut(body, "event: context_usage\ndata: ")
		if !ok {
			t.Fatal("missing context_usage")
		}

		var raw string

		raw, body, _ = strings.Cut(data, "\n")

		var want map[string]*int64
		if err := json.Unmarshal([]byte(raw), &want); err != nil {
			t.Fatal(err)
		}

		got := map[string]*int64{
			"context_window":         row.ContextWindow,
			"estimated_input_tokens": row.EstimatedInputTokens,
			"reserved_output_tokens": row.ReservedOutputTokens,
			"available_tokens":       row.AvailableTokens,
		}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("stream vs saved estimate (-want +got): %s", diff)
		}

		_, compaction, _ := strings.Cut(before, "event: context_compacted\ndata: ")

		compaction, _, _ = strings.Cut(compaction, "\n")
		if string(row.ContextCompaction) != compaction {
			t.Fatalf("compaction = %s, want %s", row.ContextCompaction, compaction)
		}
	}

	if strings.Contains(body, "event: context_usage") {
		t.Fatal("more context events than saved requests")
	}
}

func TestTurnMetricsAcrossIterations(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	hc := mock.NewMockhasuraClient(ctrl)
	agent := expectLoadAgent(hc)
	agent.ContextConfig = []byte(`{"context_window":4096,"recall":{"enabled":false}}`)

	hc.EXPECT().GetContextCheckpoint(gomock.Any(), handlerTestSessionID).
		Return(checkpointResponse(0, nil), nil)
	hc.EXPECT().
		GetAgentMessages(gomock.Any(), gomock.Any(), gomock.Any(), hasura.OrderByAsc).
		Return(&hasura.GetAgentMessages{}, nil)
	captured := captureMessages(hc, 2)
	p := providermock.NewMockProvider(ctrl)
	first := &provider.ToolCall{
		ID:               "call-1",
		Name:             "lookup",
		Arguments:        `{}`,
		ProviderMetadata: []byte(`{"private":"continuation"}`),
	}
	second := &provider.ToolCall{ID: "call-2", Name: "lookup", Arguments: `{}`}
	usage := &provider.Usage{
		ResponseID:       "private-id",
		InputTokens:      new(int64(100)),
		OutputTokens:     new(int64(15)),
		TotalTokens:      new(int64(115)),
		ReasoningTokens:  new(int64(8)),
		CacheReadTokens:  new(int64(0)),
		CacheWriteTokens: new(int64(20)),
		CostUSD:          new("0.000000123456789123"),
		Details:          map[string]int64{"input_audio_tokens": 1},
	}
	expectStreamResponses(p, eventChan(
		provider.NewToolEvent(provider.EventToolUseStart, first),
		provider.NewToolEvent(provider.EventToolUseDone, first),
		provider.NewToolEvent(provider.EventToolUseDone, second),
		provider.NewCompleteEvent(provider.StopReasonToolUse),
		provider.Event{Type: provider.EventUsage, Usage: usage},
	), eventChan(
		provider.Event{Type: provider.EventUsage, Usage: &provider.Usage{ResponseID: "resp-2"}},
		provider.NewContentDeltaEvent("done"),
		provider.Event{
			Type:  provider.EventUsage,
			Usage: &provider.Usage{ResponseID: "resp-2", OutputTokens: new(int64(2))},
		},
		provider.NewCompleteEvent(provider.StopReasonEndTurn),
	))
	svc := handlerTestService(hc, &handlerLockRecorder{}, p)
	c, rec := newHandlerContext(`{"message":"test"}`, handlerTestSessionID)
	svc.HandleStreamMessage(c)
	assertSSE(t, rec, "tool_call", "usage", "content_delta", "done")

	body := rec.Body.String()
	if strings.Count(body, "event: usage\n") != 2 ||
		!strings.Contains(body, `"cache_read_tokens":0`) ||
		!strings.Contains(body, `"cost_usd":"0.000000123456789123"`) {
		t.Errorf("unexpected usage events: %s", body)
	}

	for _, private := range []string{"private-id", "continuation", "input_audio_tokens", "resp-2"} {
		if strings.Contains(body, private) {
			t.Errorf("SSE exposed %q: %s", private, body)
		}
	}

	rows := *captured
	if len(rows) != 5 {
		t.Fatalf("got %d rows, want 5", len(rows))
	}

	assertTurnRows(t, rows)
	assertSavedContext(t, body, rows...)

	if deptr(rows[1].EstimatedInputTokens) == deptr(rows[4].EstimatedInputTokens) {
		t.Fatal("expected distinct snapshots before and after the tools")
	}

	got := rows[1]
	if deptr(got.ProviderResponseID) != "private-id" || deptr(got.StopReason) != "tool_use" ||
		deptr(got.CostSource) != "reported" ||
		deptr(got.CostUsd) != *usage.CostUSD ||
		string(got.UsageDetails) != `{"input_audio_tokens":1}` {
		t.Errorf("wrong invocation metadata: %+v", got)
	}

	counts := []*int64{
		(*int64)(got.InputTokens),
		(*int64)(got.OutputTokens),
		(*int64)(got.TotalTokens),
		(*int64)(got.CacheReadTokens),
		(*int64)(got.CacheWriteTokens),
		(*int64)(got.ReasoningTokens),
	}
	if diff := cmp.Diff(
		[]*int64{
			usage.InputTokens,
			usage.OutputTokens,
			usage.TotalTokens,
			usage.CacheReadTokens,
			usage.CacheWriteTokens,
			usage.ReasoningTokens,
		},
		counts,
	); diff != "" {
		t.Errorf("usage mismatch: %s", diff)
	}

	if !strings.Contains(string(got.ToolCalls), "continuation") ||
		strings.Contains(string(got.ToolCalls), "tokens") {
		t.Errorf("tool calls: %s", got.ToolCalls)
	}

	if deptr(rows[2].Status) != "failed" || deptr(rows[3].Status) != "failed" {
		t.Error("missing tools must have a failure status")
	}

	last := rows[4]
	if deptr(last.OutputTokens) != 2 || deptr(last.StopReason) != "end_turn" ||
		last.CostUsd != nil ||
		last.CostSource != nil ||
		last.InputTokens != nil {
		t.Errorf("usage leaked across iterations: %+v", last)
	}
}

func assertTurnRows(t *testing.T, rows []*hasura.AiAgentMessagesInsertInput) {
	t.Helper()

	id := deptr(rows[0].TurnID)
	if err := uuid.Validate(id); err != nil {
		t.Fatalf("invalid turn ID: %v", err)
	}

	for i, row := range rows {
		if deptr(row.TurnID) != id {
			t.Errorf("wrong turn ID on row %d", i)
		}

		if i != 1 && i != 4 &&
			(row.Model != nil || row.Provider != nil || row.InputTokens != nil || row.CostUsd != nil || row.TimeToFirstTokenMs != nil) {
			t.Errorf("row %d unexpectedly inherited model usage: %+v", i, row)
		}
	}

	for _, i := range []int{1, 4} {
		row := rows[i]
		if deptr(row.Model) != "test-model" || deptr(row.Provider) != "openai" ||
			deptr(row.Status) != "completed" ||
			row.DurationMs == nil ||
			row.TimeToFirstTokenMs == nil ||
			*row.TimeToFirstTokenMs > *row.DurationMs {
			t.Errorf("row %d missing identity/timing: %+v", i, row)
		}
	}
}

func assertCompactedApproval(t *testing.T, messages []provider.Message) {
	t.Helper()

	if len(messages) != 4 {
		t.Fatalf("expected summary, user, call and result, got %+v", messages)
	}

	summary := messages[0]
	if summary.Role != provider.RoleUser ||
		!strings.Contains(summary.Content, `[denial tool "lookup"] "denied; result omitted"`) ||
		!strings.Contains(summary.Content, `[legacy tool "lookup"] "result omitted"`) ||
		strings.Contains(summary.Content, "private") {
		t.Fatalf("unexpected summary of stored tool results: %s", summary.Content)
	}

	want := []provider.Message{
		{Role: provider.RoleUser, Content: "continue"},
		{Role: provider.RoleAssistant, ToolCalls: []provider.ToolCall{{
			ID: "tc-1", Name: "lookup", Arguments: "{}",
			ProviderMetadata: []byte(`{"state":"opaque"}`),
		}}},
	}
	if diff := cmp.Diff(want, messages[1:3]); diff != "" {
		t.Fatalf("resumed turn (-want +got): %s", diff)
	}
}

func TestBudgetedApprovalResult(t *testing.T) {
	t.Parallel()

	const config = `{"context_window":2048,"tool_results":{"max_tokens":100},"recall":{"enabled":false}}`

	ctrl := gomock.NewController(t)
	hc := mock.NewMockhasuraClient(ctrl)
	hc.EXPECT().GetContextCheckpoint(gomock.Any(), handlerTestSessionID).
		Return(checkpointResponse(0, nil), nil)
	hc.EXPECT().
		GetAgentMessages(gomock.Any(), gomock.Any(), new(replayPageSize), hasura.OrderByAsc).
		Return(
			&hasura.GetAgentMessages{AiAgentMessages: []*hasura.GetAgentMessages_AiAgentMessages{
				{ID: "old", Role: provider.RoleUser, Content: strings.Repeat("old", 2000)},
				{
					Role: provider.RoleAssistant,
					ToolCalls: []byte(
						`[{"id":"a","name":"lookup","arguments":"{}"},{"id":"b","name":"lookup","arguments":"{}"}]`,
					),
				},
				{
					ID: "denial", Role: provider.RoleTool, ToolName: new("lookup"),
					ToolCallID: new("a"), Status: new(statusDenied), Content: "private denial",
				},
				{
					ID: "legacy", Role: provider.RoleTool, ToolName: new("lookup"),
					ToolCallID: new("b"), Content: "private result",
				},
				{ID: "current", Role: provider.RoleUser, Content: "continue"},
				{
					ID:   "pending",
					Role: provider.RoleAssistant,
					ToolCalls: []byte(
						`[{"id":"tc-1","name":"lookup","arguments":"{}","provider_metadata":{"state":"opaque"}}]`,
					),
				},
			}}, nil,
		)
	hc.EXPECT().SaveContextCheckpoint(gomock.Any(), gomock.Any()).
		Return(&hasura.SaveContextCheckpoint{}, nil)
	captured := captureMessages(hc, 1)
	p := providermock.NewMockProvider(ctrl)
	svc := handlerTestService(hc, &handlerLockRecorder{}, p)
	agent := testAgent()
	agent.ContextConfig = []byte(config)
	c, rec := newHandlerContext("{}", handlerTestSessionID)
	decisions := []toolDecision{{ToolCallID: "tc-1", Approved: true}}
	logger := slog.New(slog.DiscardHandler)

	history, _, err := svc.loadPendingApprovals(
		c,
		logger,
		handlerTestSessionID,
		agent,
		decisions,
	)
	if err != nil {
		t.Fatal(err)
	}

	pending := history.messages[len(history.messages)-1].ToolCalls

	var sent provider.Message
	p.EXPECT().StreamResponse(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, req provider.StreamRequest) <-chan provider.Event {
			assertCompactedApproval(t, req.Messages)
			sent = req.Messages[3]

			return eventChan(
				provider.NewContentDeltaEvent("ok"),
				provider.NewCompleteEvent(provider.StopReasonEndTurn),
			)
		},
	)

	content := strings.Repeat("x", 4000)
	registry := tool.NewRegistry()
	mustRegister(t, registry, &fakeTool{name: pending[0].Name, result: content})
	setSSEHeaders(c)
	svc.resumeAfterApproval(
		c,
		logger,
		NewSSEWriter(c.Writer),
		p,
		registry,
		history,
		pending,
		decisions,
		newTurn(handlerTestSessionID, agent, nil),
	)

	assertSSE(t, rec, "tool_result", "done")

	if _, err := registry.Get(recallName); err == nil {
		t.Error("registered recall despite opt-out")
	}

	body := rec.Body.String()
	if strings.Contains(body, "opaque") {
		t.Error("SSE exposed continuation metadata")
	}

	for _, event := range []string{"tool_result", "context_compacted", "context_usage", "content_delta", "done"} {
		var found bool

		_, body, found = strings.Cut(body, "event: "+event+"\n")
		if !found {
			t.Fatalf("missing or out-of-order %s: %s", event, rec.Body.String())
		}
	}

	rows := *captured
	if len(rows) != 2 || deptr(rows[0].Content) != content ||
		deptr(rows[0].ToolCallID) != "tc-1" || deptr(rows[1].Content) != "ok" ||
		!strings.Contains(rec.Body.String(), content) {
		t.Fatal("expected the full approved result in history and SSE")
	}

	assertSavedContext(t, rec.Body.String(), rows...)

	id := deptr(rows[0].ID)
	if uuid.Validate(id) != nil || sent.ToolCallID != "tc-1" || len(sent.Content) != 300 ||
		!strings.HasSuffix(sent.Content, id+"]") {
		t.Errorf("expected a capped result referencing persisted ID %q, got %+v", id, sent)
	}

	replayed, err := convertHasuraMessages([]*hasura.GetAgentMessages_AiAgentMessages{
		{
			ID:         id,
			Role:       provider.RoleTool,
			Content:    content,
			ToolCallID: rows[0].ToolCallID,
			ToolName:   rows[0].ToolName,
		},
	})
	if err != nil || len(replayed) != 1 || replayed[0].id != id || replayed[0].Content != content {
		t.Fatalf("reload lost tool result identity or content: %v", err)
	}
}

func TestHandleApproveToolsContextLimit(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	hc := mock.NewMockhasuraClient(ctrl)
	agent := expectLoadAgent(hc)
	agent.ContextConfig = []byte(`{"context_window":1024}`)
	agent.Instructions = strings.Repeat("x", 3000)

	hc.EXPECT().GetContextCheckpoint(gomock.Any(), handlerTestSessionID).
		Return(checkpointResponse(0, nil), nil)
	hc.EXPECT().
		GetAgentMessages(gomock.Any(), gomock.Any(), new(replayPageSize), hasura.OrderByAsc).
		Return(
			&hasura.GetAgentMessages{AiAgentMessages: pendingApprovalMessages(t, "tc-1")}, nil,
		)
	svc := handlerTestService(hc, &handlerLockRecorder{}, providermock.NewMockProvider(ctrl))
	c, rec := newHandlerContext(
		`{"decisions":[{"tool_call_id":"tc-1","approved":false}]}`,
		handlerTestSessionID,
	)

	hc.EXPECT().InsertAgentMessages(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, rows []*hasura.AiAgentMessagesInsertInput, _ ...any) (*hasura.InsertAgentMessages, error) {
			if len(rows) != 1 || deptr(rows[0].Status) != statusDenied ||
				deptr(rows[0].ToolCallID) != "tc-1" {
				t.Fatal("decision was not saved on context overflow")
			}

			if strings.Contains(rec.Body.String(), "event: error") {
				t.Fatal("sent the terminal error before saving the decision")
			}

			return &hasura.InsertAgentMessages{}, nil
		},
	)

	svc.HandleApproveTools(c)

	assertSSE(t, rec, "tool_denied", "error")

	if !strings.HasSuffix(rec.Body.String(), "event: error\ndata: context budget exceeded\n\n") {
		t.Errorf("unexpected terminal event: %s", rec.Body.String())
	}
}

func TestTurnMetricsAfterApproval(t *testing.T) {
	t.Parallel()

	for _, legacy := range []bool{false, true} {
		name := "resume turn"
		if legacy {
			name = "resume legacy approval"
		}

		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ctrl := gomock.NewController(t)
			hc := mock.NewMockhasuraClient(ctrl)
			expectLoadAgent(hc)

			pending := pendingApprovalMessages(t, "tc-denied")

			id := uuid.NewString()
			if !legacy {
				pending[0].TurnID = &id
			}

			hc.EXPECT().
				GetAgentMessages(gomock.Any(), gomock.Any(), gomock.Any(), hasura.OrderByAsc).
				Return(&hasura.GetAgentMessages{AiAgentMessages: pending}, nil)
			captured := captureMessages(hc, 1)
			p := providermock.NewMockProvider(ctrl)
			expectStreamResponses(
				p,
				eventChan(
					provider.NewContentDeltaEvent("ok"),
					provider.NewCompleteEvent(provider.StopReasonEndTurn),
				),
			)
			svc := handlerTestService(hc, &handlerLockRecorder{}, p)
			c, rec := newHandlerContext(
				`{"decisions":[{"tool_call_id":"tc-denied","approved":false}]}`,
				handlerTestSessionID,
			)
			svc.HandleApproveTools(c)
			assertSSE(t, rec, "tool_denied", "done")

			rows := *captured
			if len(rows) != 2 {
				t.Fatalf("got %d rows", len(rows))
			}

			got := deptr(rows[0].TurnID)
			if uuid.Validate(got) != nil || (!legacy && got != id) || got != deptr(rows[1].TurnID) {
				t.Errorf("incorrect resumed turn: %s", got)
			}

			if deptr(rows[0].Status) != "denied" || rows[0].DurationMs != nil ||
				rows[1].OutputTokens != nil || rows[1].ContextWindow != nil ||
				rows[1].EstimatedInputTokens != nil || rows[1].ReservedOutputTokens != nil ||
				rows[1].AvailableTokens != nil || rows[1].ContextCompaction != nil ||
				strings.Contains(rec.Body.String(), "event: usage") {
				t.Errorf("unexpected metrics: %+v", rows)
			}
		})
	}
}

func TestToolExecutionMetrics(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		err    error
		status string
	}{
		{"successful", nil, "completed"},
		{"failed", errExecForTest, "failed"},
		{"cancelled", context.Canceled, "interrupted"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			if errors.Is(tt.err, context.Canceled) {
				cancel()
			}

			r := tool.NewRegistry()
			mustRegister(t, r, &fakeTool{name: "lookup", result: "ok", err: tt.err})
			msg := executeTool(
				ctx,
				provider.ToolCall{ID: "tc", Name: "lookup"},
				r,
				slog.Default(),
			)

			row, err := newTurn("session", testAgent(), nil).insertInput(msg)
			if err != nil {
				t.Fatal(err)
			}

			if deptr(row.Status) != tt.status || row.DurationMs == nil || *row.DurationMs < 0 ||
				row.TimeToFirstTokenMs != nil ||
				row.Provider != nil {
				t.Errorf("unexpected tool metrics: %+v", row)
			}
		})
	}
}

func TestFailedInvocationWithUsage(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	hc := mock.NewMockhasuraClient(ctrl)
	captured := captureMessages(hc, 1)
	p := providermock.NewMockProvider(ctrl)
	expectStreamResponses(
		p,
		eventChan(
			provider.NewToolEvent(
				provider.EventToolUseDone,
				&provider.ToolCall{ID: "tc", Name: "lookup"},
			),
			provider.Event{
				Type:  provider.EventUsage,
				Usage: &provider.Usage{InputTokens: new(int64(32))},
			},
			provider.NewErrorEvent(errProviderStreamUp),
		),
	)
	svc := handlerTestService(hc, &handlerLockRecorder{}, p)
	c, rec := newHandlerContext(`{}`, handlerTestSessionID)
	setSSEHeaders(c)
	svc.streamAndPersist(
		c,
		slog.Default(),
		p,
		conversation{},
		newTurn(handlerTestSessionID, testAgent(), nil),
	)
	assertSSE(t, rec, "error")

	rows := *captured
	if len(rows) != 1 || deptr(rows[0].Status) != "failed" || deptr(rows[0].InputTokens) != 32 ||
		rows[0].ToolCalls != nil {
		t.Fatalf("invalid partial record: %+v", rows)
	}

	history, err := convertHasuraMessages(
		[]*hasura.GetAgentMessages_AiAgentMessages{
			// Hasura returns JSON null for a SQL NULL tool_calls column.
			{Role: deptr(rows[0].Role), Content: deptr(rows[0].Content), ToolCalls: []byte("null")},
		},
	)
	if err != nil || len(history) != 0 {
		t.Errorf("usage-only record replayed: %v, %v", history, err)
	}
}

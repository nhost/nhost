package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/nhost/nhost/services/ai/agents/mock"
	"github.com/nhost/nhost/services/ai/agents/provider"
	providermock "github.com/nhost/nhost/services/ai/agents/provider/mock"
	"github.com/nhost/nhost/services/ai/agents/tool"
	toolmock "github.com/nhost/nhost/services/ai/agents/tool/mock"
	"github.com/nhost/nhost/services/ai/hasura"
	"go.uber.org/mock/gomock"
)

const (
	privateArgs   = `{"query":"private-argument"}`
	privateResult = `{"content":"private-result"}`
)

func assertNoKnowledgePayload(t *testing.T, value any) []byte {
	t.Helper()

	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}

	for _, marker := range []string{"private-argument", "private-result", "private-credential"} {
		if strings.Contains(string(data), marker) {
			t.Fatalf("%T exposed %s", value, marker)
		}
	}

	return data
}

func TestKnowledgeHistoryProjection(t *testing.T) {
	t.Parallel()

	tests := []struct{ name, status string }{
		{"knowledge_search", statusCompleted},
		{"knowledge_read", statusFailed},
		{"memory_create", statusInterrupted},
		{"memory_update", statusDenied},
		{"memory_delete", statusSkipped},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			call := provider.ToolCall{
				ID:               "provider-id",
				Name:             tt.name,
				Arguments:        privateArgs,
				ProviderMetadata: []byte(`"opaque"`),
			}
			mcp := provider.ToolCall{
				ID:        "other",
				Name:      tool.MCPToolName("https://example.test", tt.name),
				Arguments: `{"key":"ordinary"}`,
			}
			assistant := messageRecord{
				Role:      provider.RoleAssistant,
				Content:   "checking",
				ToolCalls: []provider.ToolCall{mcp, call},
			}
			result := toolResult(call, privateResult, tt.status, new(int64(7)))
			turn := newTurn("shared", testAgent(), nil)

			row, err := turn.insertInput(assistant)
			if err != nil {
				t.Fatal(err)
			}

			var calls []provider.ToolCall
			if err := json.Unmarshal(row.ToolCalls, &calls); err != nil {
				t.Fatal(err)
			}

			want := call

			want.Arguments = "{}"
			if diff := cmp.Diff([]provider.ToolCall{mcp, want}, calls); diff != "" {
				t.Fatalf("stored calls (-want +got): %s", diff)
			}

			out, err := turn.insertInput(result)
			if err != nil {
				t.Fatal(err)
			}

			assertNoKnowledgePayload(t, []*hasura.AiAgentMessagesInsertInput{row, out})
			assertNoKnowledgePayload(
				t,
				[]string{
					summaryLine(assistant),
					summaryLine(result),
					recallText(assistant),
					recallText(result),
				},
			)

			if deptr(row.Content) != "checking" || deptr(out.ToolCallID) != call.ID ||
				deptr(out.ToolName) != tt.name ||
				deptr(out.Status) != tt.status ||
				deptr(out.DurationMs) != 7 ||
				!strings.Contains(deptr(out.Content), tt.status) {
				t.Fatal("lost ordinary text, pairing or outcome")
			}

			if !strings.Contains(recallText(assistant), mcp.Arguments) ||
				strings.Contains(recallText(assistant), "opaque") ||
				recallText(toolResult(mcp, "ordinary", statusCompleted, nil)) != "ordinary" {
				t.Fatal("MCP collision or continuation leak in recall")
			}

			if assistant.ToolCalls[1].Arguments != privateArgs || result.Content != privateResult {
				t.Fatal("projection changed the live batch")
			}
		})
	}
}

func TestKnowledgeHistoryLiveAndSharedReplay(t *testing.T) {
	t.Parallel()

	tests := []struct{ name, config string }{
		{"unmanaged", `{}`},
		{"checkpoint miss", `{"context_window":8192}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctrl := gomock.NewController(t)
			hc := mock.NewMockhasuraClient(ctrl)
			p := providermock.NewMockProvider(ctrl)
			service := &Service{hasura: hc}
			agent := testAgent()
			agent.ContextConfig = []byte(tt.config)
			turn := newTurn("shared", agent, nil)
			h := configuredHistory(
				t,
				tt.config,
				messageRecord{Role: provider.RoleUser, Content: "find"},
			)
			registry := tool.NewRegistry()
			logger := slog.New(slog.DiscardHandler)
			h.registerRecall(t.Context(), registry, logger)

			call := &provider.ToolCall{
				ID:               "c",
				Name:             "knowledge_search",
				Arguments:        privateArgs,
				ProviderMetadata: []byte(`"opaque"`),
			}
			mustRegister(t, registry, &fakeTool{name: call.Name, result: privateResult})

			captured := captureMessages(hc, 1)
			writer := &fakeWriter{}

			lookup := eventChan(
				provider.NewToolEvent(provider.EventToolUseDone, call),
				provider.NewCompleteEvent(provider.StopReasonToolUse),
				provider.Event{
					Type:  provider.EventUsage,
					Usage: &provider.Usage{InputTokens: new(int64(17))},
				},
			)
			done := eventChan(
				provider.NewContentDeltaEvent("done"),
				provider.NewCompleteEvent(provider.StopReasonEndTurn),
			)

			expectStreamResponses(p, lookup)

			if h.recall != nil {
				recent := &provider.ToolCall{
					ID:        "r",
					Name:      recallName,
					Arguments: `{"recent":true}`,
				}
				expectStreamResponses(p, eventChan(
					provider.NewToolEvent(provider.EventToolUseDone, recent),
					provider.NewCompleteEvent(provider.StopReasonToolUse),
				))
			}

			p.EXPECT().StreamResponse(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, req provider.StreamRequest) <-chan provider.Event {
					if req.Messages[1].ToolCalls[0].Arguments != privateArgs ||
						req.Messages[2].Content != privateResult {
						t.Fatal("authorized continuation lost the live payload")
					}

					if h.recall != nil {
						last := req.Messages[len(req.Messages)-1]
						assertNoKnowledgePayload(t, last)

						if last.ToolName != recallName ||
							!strings.Contains(last.Content, "completed; result omitted") ||
							strings.Contains(last.Content, "opaque") {
							t.Fatal("recall did not isolate the live result")
						}
					}

					return done
				},
			)

			service.runAndPersist(t.Context(), logger, writer, p, registry, h, turn, nil)

			for _, event := range writer.events {
				if !strings.HasPrefix(event, "tool_call:") &&
					!strings.HasPrefix(event, "tool_result:") {
					assertNoKnowledgePayload(t, event)
				}
			}

			rows := *captured

			if deptr(rows[0].InputTokens) != 17 || deptr(rows[1].Status) != statusCompleted ||
				(rows[0].ContextWindow != nil) != (h.recall != nil) || strings.Contains(strings.Join(writer.events, ""), "opaque") {
				t.Fatal("lost metrics or exposed continuation")
			}

			// Reload the actual inserts under a second caller's empty registry.
			var transcript hasura.GetAgentMessages
			if err := json.Unmarshal(
				assertNoKnowledgePayload(t, rows),
				&transcript.AiAgentMessages,
			); err != nil {
				t.Fatal(err)
			}

			if h.recall != nil {
				hc.EXPECT().
					GetContextCheckpoint(gomock.Any(), turn.sessionID).
					Return(checkpointResponse(1, nil), nil)
			}

			hc.EXPECT().
				GetAgentMessages(gomock.Any(), gomock.Any(), new(replayPageSize), hasura.OrderByAsc).
				Return(&transcript, nil)

			next, err := service.loadMessages(t.Context(), logger, turn.sessionID, agent)
			if err != nil {
				t.Fatal(err)
			}

			p.EXPECT().StreamResponse(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, req provider.StreamRequest) <-chan provider.Event {
					assertNoKnowledgePayload(t, req)

					if string(req.Messages[0].ToolCalls[0].ProviderMetadata) != `"opaque"` ||
						req.Messages[1].ToolCallID != call.ID {
						t.Fatal("replay lost the provider's pairing or opaque state")
					}

					return eventChan(provider.NewCompleteEvent(provider.StopReasonEndTurn))
				},
			)

			if _, err := next.run(
				t.Context(),
				p,
				agent.Model,
				"",
				tool.NewRegistry(),
				writer,
				logger,
			); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestKnowledgeHistoryCheckpoint(t *testing.T) {
	t.Parallel()

	hc := mock.NewMockhasuraClient(gomock.NewController(t))
	svc := &Service{hasura: hc}
	agent := testAgent()
	agent.ContextConfig = []byte(`{"context_window":2048}`)
	turn := newTurn("shared", agent, nil)
	logger := slog.New(slog.DiscardHandler)
	call := provider.ToolCall{
		ID:               "c",
		Name:             "knowledge_read",
		Arguments:        privateArgs,
		ProviderMetadata: []byte(`"opaque"`),
	}

	calls, err := json.Marshal([]provider.ToolCall{call})
	if err != nil {
		t.Fatal(err)
	}

	// Exercise both read paths even for rows written outside the loop.
	rows := []*hasura.GetAgentMessages_AiAgentMessages{
		{ID: "old", Role: provider.RoleUser, Content: strings.Repeat("q", 7000), Seq: 1},
		{
			ID:        "aa000000-0000-4000-8000-000000000001",
			Role:      provider.RoleAssistant,
			ToolCalls: calls,
			Seq:       2,
		},
		{
			ID:         "aa000000-0000-4000-8000-000000000002",
			Role:       provider.RoleTool,
			ToolName:   &call.Name,
			ToolCallID: &call.ID,
			Content:    privateResult,
			Status:     new(statusCompleted),
			Seq:        3,
		},
		{ID: "latest", Role: provider.RoleUser, Content: "more", Seq: 4},
	}

	hc.EXPECT().
		GetContextCheckpoint(gomock.Any(), turn.sessionID).
		Return(checkpointResponse(4, nil), nil)
	hc.EXPECT().
		GetAgentMessages(gomock.Any(), gomock.Any(), new(replayPageSize), hasura.OrderByAsc).
		Return(&hasura.GetAgentMessages{AiAgentMessages: rows}, nil)

	h, err := svc.loadMessages(t.Context(), logger, turn.sessionID, agent)
	if err != nil {
		t.Fatal(err)
	}

	assertNoKnowledgePayload(t, h.messages)

	writer := &fakeWriter{}

	req, err := h.nextRequest(t.Context(), agent.Model, "", nil, nil, writer)
	if err != nil || h.view.cut != 3 || len(req.snapshot.compaction) == 0 {
		t.Fatalf("compaction failed: %v", err)
	}

	assertNoKnowledgePayload(t, req)
	assertNoKnowledgePayload(t, writer.events)

	var cp hasura.GetContextCheckpoint_AiAgentContextCheckpoint
	hc.EXPECT().SaveContextCheckpoint(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, input hasura.AiAgentContextCheckpointsInsertInput, _ ...any) (*hasura.SaveContextCheckpoint, error) {
			if err := json.Unmarshal(assertNoKnowledgePayload(t, input), &cp); err != nil {
				t.Fatal(err)
			}

			if !strings.Contains(string(input.Summary), "knowledge_read") ||
				strings.Contains(string(input.Summary), "opaque") {
				t.Fatal("missing tool outcome or exposed provider state")
			}

			return &hasura.SaveContextCheckpoint{}, nil
		},
	)

	if err := svc.saveCheckpoint(t.Context(), turn, h); err != nil {
		t.Fatal(err)
	}

	hc.EXPECT().
		GetContextCheckpoint(gomock.Any(), turn.sessionID).
		Return(checkpointResponse(4, &cp), nil)
	hc.EXPECT().
		GetAgentMessages(gomock.Any(), gomock.Any(), new(replayPageSize), hasura.OrderByAsc).
		Return(&hasura.GetAgentMessages{AiAgentMessages: rows[3:]}, nil)

	next, err := svc.loadMessages(t.Context(), logger, turn.sessionID, agent)
	if err != nil || next.archive == nil {
		t.Fatalf("checkpoint miss: %v", err)
	}

	next.registerRecall(t.Context(), tool.NewRegistry(), logger)

	replay, err := next.prepare(agent.Model, "", nil, nil)
	if err != nil || len(replay.Messages) != 2 ||
		replay.Messages[0].Content != req.Messages[0].Content {
		t.Fatalf("checkpoint replay: %v", err)
	}

	hc.EXPECT().
		GetAgentMessages(gomock.Any(), gomock.Any(), new(archivePageSize), hasura.OrderByAsc).
		Return(&hasura.GetAgentMessages{AiAgentMessages: rows[1:3]}, nil)
	args := fmt.Sprintf(`{"expand":[%q,%q]}`, rows[1].ID, rows[2].ID)

	got, err := next.recall.Execute(t.Context(), args, logger)
	if err != nil || !strings.Contains(got, "knowledge_read {}") ||
		!strings.Contains(got, "completed; result omitted") ||
		strings.Contains(got, "opaque") {
		t.Fatalf("archive expansion: %v", err)
	}

	assertNoKnowledgePayload(t, got)
}

func TestKnowledgeHistoryPending(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	p := providermock.NewMockProvider(ctrl)
	call := &provider.ToolCall{ID: "c", Name: "memory_create", Arguments: privateArgs}
	registry := tool.NewRegistry()
	mustRegister(t, registry, &fakeTool{name: call.Name, result: privateResult})
	registry.SetRequiresApproval(call.Name)
	expectStreamResponses(p, eventChan(
		provider.NewToolEvent(provider.EventToolUseDone, call),
		provider.NewCompleteEvent(provider.StopReasonToolUse),
	))

	result, err := RunAgentLoop(
		t.Context(),
		p,
		"model",
		"",
		nil,
		registry,
		&fakeWriter{},
		slog.Default(),
	)
	if err != nil {
		t.Fatal(err)
	}

	assertNoKnowledgePayload(t, result.Messages)

	if len(result.PendingCalls) != 1 || result.PendingCalls[0].Arguments != privateArgs ||
		result.Messages[0].ToolCalls[0].Arguments != "{}" {
		t.Fatal("pending calls must not share their arguments with the transcript")
	}

	var logs strings.Builder

	logger := slog.New(slog.NewTextHandler(&logs, nil))
	writer := mock.NewMockEventWriter(ctrl)
	writer.EXPECT().WriteEvent(gomock.Any(), gomock.Any()).DoAndReturn(func(_, data string) error {
		return fmt.Errorf("%s: %w", data, errEventWriteFailed)
	}).Times(2)

	svc := &Service{}
	svc.sendApprovalRequired(t.Context(), writer, registry, result, logger)

	c, _ := newHandlerContext("{}", "shared")
	approved := processDecisions(
		c,
		result.PendingCalls,
		result.publicIDs,
		map[string]bool{result.publicIDs["c"]: true},
		registry,
		writer,
		logger,
	)

	assertNoKnowledgePayload(t, logs.String())

	if len(approved) != 1 || approved[0].Content != privateResult {
		t.Fatal("approval lost the live result")
	}

	row, err := newTurn("shared", testAgent(), nil).insertInput(approved[0])
	if err != nil {
		t.Fatal(err)
	}

	assertNoKnowledgePayload(t, row)
}

func TestKnowledgeHistoryFailure(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	call := &provider.ToolCall{ID: "id", Name: "knowledge_search", Arguments: privateArgs}
	registry := tool.NewRegistry()
	lookup := toolmock.NewMockTool(ctrl)
	lookup.EXPECT().Definition().Return(provider.ToolDefinition{Name: call.Name}).AnyTimes()
	lookup.EXPECT().Execute(gomock.Any(), privateArgs, gomock.Any()).DoAndReturn(
		func(_ context.Context, args string, logger *slog.Logger) (string, error) {
			logger.Error("call", "arguments", args)
			return "", fmt.Errorf("private-credential: %w", errExecForTest)
		},
	)
	mustRegister(t, registry, lookup)

	p := providermock.NewMockProvider(ctrl)
	expectStreamResponses(
		p,
		eventChan(
			provider.NewToolEvent(provider.EventToolUseDone, call),
			provider.NewCompleteEvent(provider.StopReasonToolUse),
		),
		eventChan(provider.NewErrorEvent(fmt.Errorf("%s: %w", privateResult, errProviderStreamUp))),
	)

	hc := mock.NewMockhasuraClient(ctrl)
	captured := captureMessages(hc, 1)
	svc := &Service{hasura: hc}

	var logs strings.Builder
	svc.runAndPersist(
		t.Context(),
		slog.New(slog.NewTextHandler(&logs, nil)),
		&fakeWriter{},
		p,
		registry,
		conversation{},
		newTurn("session", testAgent(), nil),
		nil,
	)
	assertNoKnowledgePayload(t, logs.String())
	assertNoKnowledgePayload(t, *captured)

	if deptr((*captured)[1].Status) != statusFailed ||
		!strings.Contains(logs.String(), "tool execution failed") {
		t.Fatal("missing failure outcome")
	}
}

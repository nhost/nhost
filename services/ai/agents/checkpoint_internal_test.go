package agents

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/gqlgo/gqlgenc/clientv2"
	"github.com/nhost/nhost/services/ai/agents/mock"
	"github.com/nhost/nhost/services/ai/agents/provider"
	providermock "github.com/nhost/nhost/services/ai/agents/provider/mock"
	"github.com/nhost/nhost/services/ai/agents/tool"
	"github.com/nhost/nhost/services/ai/hasura"
	"github.com/vektah/gqlparser/v2/gqlerror"
	"go.uber.org/mock/gomock"
)

func checkpointResponse(
	revision hasura.BigInt,
	cp *hasura.GetContextCheckpoint_AiAgentContextCheckpoint,
) *hasura.GetContextCheckpoint {
	return &hasura.GetContextCheckpoint{
		AiAgentSession: &hasura.GetContextCheckpoint_AiAgentSession{
			ContextRevision: revision,
		},
		AiAgentContextCheckpoint: cp,
	}
}

func TestCheckpointRoundTrip(t *testing.T) {
	t.Parallel()
	hc := mock.NewMockhasuraClient(gomock.NewController(t))
	svc := &Service{hasura: hc}
	a := testAgent()
	a.ContextConfig = []byte(`{"context_window":2048}`)
	turn := newTurn("session", a, nil)
	timestamp := time.Unix(100, 0)
	old := &hasura.GetAgentMessages_AiAgentMessages{
		ID:        "af7b9bad-f17a-4b9e-822d-daf3454c5620",
		Role:      "user",
		Content:   "original " + strings.Repeat("q", 7000),
		Seq:       1,
		CreatedAt: timestamp,
	}
	tail := &hasura.GetAgentMessages_AiAgentMessages{
		ID:        "af7b9bad-f17a-4b9e-822d-daf3454c5621",
		Role:      "user",
		Content:   "latest",
		Seq:       2,
		CreatedAt: timestamp,
		TurnID:    &turn.id,
	}

	hc.EXPECT().
		GetContextCheckpoint(gomock.Any(), "session").
		Return(checkpointResponse(7, nil), nil)
	hc.EXPECT().
		GetAgentMessages(gomock.Any(), gomock.Any(), new(replayPageSize), hasura.OrderByAsc).
		Return(&hasura.GetAgentMessages{AiAgentMessages: []*hasura.GetAgentMessages_AiAgentMessages{old, tail}}, nil)

	h, err := svc.loadMessages(t.Context(), slog.Default(), "session", a)
	if err != nil {
		t.Fatal(err)
	}

	first, err := h.prepare(a.Model, a.Instructions, nil, nil)
	if err != nil || h.view.cut != 1 {
		t.Fatalf("initial cut: %v, %v", h.view, err)
	}

	var checkpoint hasura.GetContextCheckpoint_AiAgentContextCheckpoint
	hc.EXPECT().
		SaveContextCheckpoint(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, input hasura.AiAgentContextCheckpointsInsertInput, _ ...any) (*hasura.SaveContextCheckpoint, error) {
			if *input.SessionID != "session" || *input.ThroughID != old.ID ||
				*input.ThroughSeq != 1 ||
				input.ContextRevision == nil || *input.ContextRevision != 7 ||
				*input.ThroughAt != timestamp {
				t.Fatal("wrong checkpoint cursor")
			}

			checkpoint = hasura.GetContextCheckpoint_AiAgentContextCheckpoint{
				PolicyHash:      *input.PolicyHash,
				ContextRevision: *input.ContextRevision,
				Summary:         input.Summary,
				ThroughAt:       *input.ThroughAt,
				ThroughID:       *input.ThroughID,
				ThroughSeq:      *input.ThroughSeq,
			}

			return &hasura.SaveContextCheckpoint{}, nil
		})

	if err := svc.saveCheckpoint(t.Context(), turn, h); err != nil {
		t.Fatal(err)
	}

	hc.EXPECT().
		GetContextCheckpoint(gomock.Any(), "session").
		Return(checkpointResponse(7, &checkpoint), nil)
	hc.EXPECT().
		GetAgentMessages(gomock.Any(), gomock.Any(), new(replayPageSize), hasura.OrderByAsc).
		DoAndReturn(func(_ context.Context, where hasura.AiAgentMessagesBoolExp, _ *int64, _ hasura.OrderBy, _ ...any) (*hasura.GetAgentMessages, error) {
			if *where.SessionID.Eq != "session" || *where.And[0].Or[1].Seq.Gt != 1 ||
				*where.And[0].Or[1].CreatedAt.Eq != timestamp {
				t.Fatal("did not load just the tail")
			}

			return &hasura.GetAgentMessages{
				AiAgentMessages: []*hasura.GetAgentMessages_AiAgentMessages{tail},
			}, nil
		})

	next, err := svc.loadMessages(t.Context(), slog.Default(), "session", a)
	if err != nil {
		t.Fatal(err)
	}

	next.registerRecall(t.Context(), tool.NewRegistry(), slog.Default())

	req, err := next.prepare(a.Model, a.Instructions, nil, nil)
	if err != nil || len(req.Messages) != 2 ||
		req.Messages[0].Content != first.Messages[0].Content ||
		next.view.cut != 0 ||
		*next.lastTurnID != turn.id {
		t.Fatalf("unexpected replay: %+v %v", req, err)
	}

	for _, tc := range []struct {
		args      string
		direction hasura.OrderBy
	}{
		{fmt.Sprintf(`{"expand":[%q]}`, old.ID), hasura.OrderByAsc},
		{`{"query":"original"}`, hasura.OrderByDesc},
		{fmt.Sprintf(`{"range":[%q,%q]}`, old.ID, tail.ID), hasura.OrderByAsc},
	} {
		hc.EXPECT().
			GetAgentMessages(gomock.Any(), gomock.Any(), new(archivePageSize), tc.direction).
			DoAndReturn(func(_ context.Context, where hasura.AiAgentMessagesBoolExp, _ *int64, _ hasura.OrderBy, _ ...any) (*hasura.GetAgentMessages, error) {
				if *where.SessionID.Eq != "session" || *where.Not.Or[1].Seq.Gt != 1 {
					t.Fatal("unscoped archive")
				}

				return &hasura.GetAgentMessages{
					AiAgentMessages: []*hasura.GetAgentMessages_AiAgentMessages{old},
				}, nil
			})

		got, err := next.recall.Execute(t.Context(), tc.args, slog.Default())
		if err != nil || !strings.Contains(got, "original") {
			t.Errorf("%s: %q, %v", tc.args, got, err)
		}
	}
}

func TestCheckpointFallbackAndPagination(t *testing.T) {
	t.Parallel()
	hc := mock.NewMockhasuraClient(gomock.NewController(t))
	svc := &Service{hasura: hc}
	a := testAgent()
	a.ContextConfig = []byte(`{"context_window":2048}`)
	stale := &hasura.GetContextCheckpoint_AiAgentContextCheckpoint{
		ThroughID:  "old",
		Summary:    []byte(`["stale"]`),
		PolicyHash: checkpointHash(a),
	}
	a.Model = "other-model"

	hc.EXPECT().
		GetContextCheckpoint(gomock.Any(), "session").
		Return(checkpointResponse(0, stale), nil)

	rows := make([]*hasura.GetAgentMessages_AiAgentMessages, replayPageSize)
	for i := range rows {
		rows[i] = &hasura.GetAgentMessages_AiAgentMessages{
			Role: provider.RoleAssistant,
			Seq:  hasura.BigInt(i) + 1,
		}
	}

	hc.EXPECT().
		GetAgentMessages(gomock.Any(), gomock.Any(), new(replayPageSize), hasura.OrderByAsc).
		Return(&hasura.GetAgentMessages{AiAgentMessages: rows}, nil)
	hc.EXPECT().
		GetAgentMessages(gomock.Any(), gomock.Any(), new(replayPageSize), hasura.OrderByAsc).
		DoAndReturn(func(_ context.Context, where hasura.AiAgentMessagesBoolExp, _ *int64, _ hasura.OrderBy, _ ...any) (*hasura.GetAgentMessages, error) {
			if *where.And[0].Or[1].Seq.Gt != hasura.BigInt(replayPageSize) {
				t.Fatal("did not advance after accounting-only page")
			}

			return &hasura.GetAgentMessages{
				AiAgentMessages: []*hasura.GetAgentMessages_AiAgentMessages{
					{Role: "assistant", ToolCalls: []byte(`[{"id":"call","name":"pending"}]`)},
				},
			}, nil
		})

	h, err := svc.loadMessages(t.Context(), slog.Default(), "session", a)
	if err != nil || len(h.messages) != 1 || !hasPendingApprovals(h.messages) || h.archive != nil ||
		len(h.view.lines) != 0 {
		t.Errorf("stale checkpoint or lost approval: %+v %v", h, err)
	}
}

func TestCheckpointApprovalResumesWithRecall(t *testing.T) {
	t.Parallel()
	ctrl := gomock.NewController(t)
	hc := mock.NewMockhasuraClient(ctrl)
	agent := testAgent()
	agent.ContextConfig = []byte(`{"context_window":2048}`)
	hc.EXPECT().
		GetAgentSession(gomock.Any(), handlerTestSessionID).
		Return(&hasura.GetAgentSession{AiAgentSession: &hasura.GetAgentSession_AiAgentSession{AgentID: agent.ID}}, nil)
	hc.EXPECT().GetAgent(gomock.Any(), agent.ID).Return(&hasura.GetAgent{AiAgent: agent}, nil)
	cp := &hasura.GetContextCheckpoint_AiAgentContextCheckpoint{
		PolicyHash: checkpointHash(agent),
		ThroughID:  "af7b9bad-f17a-4b9e-822d-daf3454c5622",
		ThroughSeq: 1,
		Summary:    []byte(`["earlier turn"]`),
	}
	hc.EXPECT().
		GetContextCheckpoint(gomock.Any(), handlerTestSessionID).
		Return(checkpointResponse(0, cp), nil)

	pending := &hasura.GetAgentMessages_AiAgentMessages{
		ID:     "calls",
		Role:   "assistant",
		TurnID: new("same-turn"),
		ToolCalls: []byte(
			`[{"id":"a","name":"recall","arguments":"{\"expand\":[\"af7b9bad-f17a-4b9e-822d-daf3454c5622\"]}","provider_metadata":"opaque"},{"id":"b","name":"web_search","arguments":"{}"}]`,
		),
	}
	hc.EXPECT().
		GetAgentMessages(gomock.Any(), gomock.Any(), new(replayPageSize), hasura.OrderByAsc).
		Return(&hasura.GetAgentMessages{AiAgentMessages: []*hasura.GetAgentMessages_AiAgentMessages{{ID: "new", Role: "user", Content: "check"}, pending}}, nil)
	hc.EXPECT().
		GetAgentMessages(gomock.Any(), gomock.Any(), new(archivePageSize), hasura.OrderByAsc).
		Return(&hasura.GetAgentMessages{AiAgentMessages: []*hasura.GetAgentMessages_AiAgentMessages{{ID: "af7b9bad-f17a-4b9e-822d-daf3454c5622", Role: "user", Content: "original " + strings.Repeat("q", 15000)}}}, nil)
	captured := captureMessages(hc, 1)
	p := providermock.NewMockProvider(ctrl)
	p.EXPECT().
		StreamResponse(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, req provider.StreamRequest) <-chan provider.Event {
			msgs := req.Messages
			if len(msgs) != 5 || len(msgs[2].ToolCalls) != 2 ||
				string(msgs[2].ToolCalls[0].ProviderMetadata) != `"opaque"` ||
				msgs[3].ToolCallID != "a" ||
				msgs[4].ToolCallID != "b" ||
				!strings.Contains(msgs[3].Content, "next byte_offset:") {
				t.Fatalf("broken continuation: %+v", msgs)
			}

			return eventChan(
				provider.NewContentDeltaEvent("resumed"),
				provider.NewCompleteEvent(provider.StopReasonEndTurn),
			)
		})
	svc := handlerTestService(hc, &handlerLockRecorder{}, p)
	c, rec := newHandlerContext(
		`{"decisions":[{"tool_call_id":"a","approved":true},{"tool_call_id":"b","approved":false}]}`,
		handlerTestSessionID,
	)
	svc.HandleApproveTools(c)
	assertSSE(t, rec, "tool_result", "tool_denied", "context_usage", "done")

	if strings.Contains(rec.Body.String(), "opaque") || len(*captured) != 3 {
		t.Fatal("private data or unexpected inserts")
	}

	assertSavedContext(t, rec.Body.String(), *captured...)

	if (*captured)[2].ContextCompaction != nil {
		t.Fatal("checkpoint reuse should not record a new compaction")
	}

	for _, row := range *captured {
		if deptr(row.TurnID) != "same-turn" {
			t.Fatal("turn changed on resume")
		}
	}
}

func TestCheckpointLoadFailures(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name    string
		loadErr error
		summary string
		stale   bool
		wantLog string
	}{
		{name: "timeout", loadErr: context.DeadlineExceeded, wantLog: "context deadline exceeded"},
		{
			name: "metadata",
			loadErr: &clientv2.ErrorResponse{GqlErrors: &gqlerror.List{{
				Message: "private", Extensions: map[string]any{"code": "validation-failed"},
			}}},
			wantLog: "validation-failed",
		},
		{name: "bad summary", summary: `["private",42]`, wantLog: "UnmarshalTypeError"},
		{name: "revision miss", summary: `["private"]`, stale: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			hc := mock.NewMockhasuraClient(gomock.NewController(t))
			a := testAgent()
			a.ContextConfig = []byte(`{"context_window":2048}`)

			cp := &hasura.GetContextCheckpoint_AiAgentContextCheckpoint{
				ThroughID:       "af7b9bad-f17a-4b9e-822d-daf3454c5622",
				ContextRevision: 2,
				PolicyHash:      checkpointHash(a),
				Summary:         []byte(tc.summary),
			}
			if tc.stale {
				cp.ContextRevision = 1
			}

			hc.EXPECT().
				GetContextCheckpoint(gomock.Any(), "session").
				Return(checkpointResponse(2, cp), tc.loadErr)
			hc.EXPECT().GetAgentMessages(gomock.Any(), hasura.AiAgentMessagesBoolExp{
				SessionID: &hasura.UUIDComparisonExp{Eq: new("session")},
			}, new(replayPageSize), hasura.OrderByAsc).Return(&hasura.GetAgentMessages{}, nil)

			var logs strings.Builder

			logger := slog.New(slog.NewTextHandler(&logs, nil)).With("component", "test")
			svc := &Service{hasura: hc}

			h, err := svc.loadMessages(t.Context(), logger, "session", a)
			if err != nil || h.archive != nil || len(h.view.lines) != 0 ||
				(h.revision == nil) != (tc.loadErr != nil) {
				t.Fatalf("failed to replay: %+v %v", h, err)
			}

			if tc.wantLog == "" {
				if logs.Len() != 0 {
					t.Errorf("unexpected cache miss log: %s", logs.String())
				}

				return
			}

			for _, want := range []string{"session_id=session", "component=test", tc.wantLog} {
				if !strings.Contains(logs.String(), want) ||
					strings.Contains(logs.String(), "private") {
					t.Errorf("invalid log: %s", logs.String())
				}
			}
		})
	}
}

func TestCheckpointSaveFailures(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name     string
		failure  error
		terminal string
	}{
		{"save error", nil, "done:"},
		{"provider error", errProviderStreamUp, "error:internal error"},
		{"canceled", context.Canceled, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctrl := gomock.NewController(t)
			hc := mock.NewMockhasuraClient(ctrl)
			svc := &Service{hasura: hc}
			h := configuredHistory(
				t,
				`{"context_window":2048}`,
				messageRecord{
					id:      "old",
					Role:    provider.RoleUser,
					Content: strings.Repeat("q", 7000),
					cursor:  &messageCursor{},
				},
				messageRecord{Role: provider.RoleUser, Content: "latest"},
			)
			h.revision = new(hasura.BigInt(1))

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			p := providermock.NewMockProvider(ctrl)
			p.EXPECT().
				StreamResponse(gomock.Any(), gomock.Any()).
				DoAndReturn(func(context.Context, provider.StreamRequest) <-chan provider.Event {
					if errors.Is(tc.failure, context.Canceled) {
						cancel()
					}

					if tc.failure != nil {
						return eventChan(provider.NewErrorEvent(tc.failure))
					}

					return eventChan(
						provider.NewContentDeltaEvent("answer"),
						provider.NewCompleteEvent(provider.StopReasonEndTurn),
					)
				})

			if tc.failure == nil {
				captureMessages(hc, 1)
				hc.EXPECT().
					SaveContextCheckpoint(gomock.Any(), gomock.Any()).
					Return(nil, context.DeadlineExceeded)
			}

			var logs strings.Builder

			writer := &fakeWriter{}
			svc.runAndPersist(
				ctx,
				slog.New(slog.NewTextHandler(&logs, nil)),
				writer,
				p,
				tool.NewRegistry(),
				h,
				newTurn("session", testAgent(), nil),
				nil,
			)

			if len(writer.events) == 0 ||
				!strings.HasPrefix(writer.events[0], "context_compacted:") {
				t.Fatalf("no compaction: %v", writer.events)
			}

			last := writer.events[len(writer.events)-1]
			if errors.Is(tc.failure, context.Canceled) {
				if !strings.HasPrefix(last, "context_usage:") {
					t.Errorf("unexpected terminal event: %s", last)
				}
			} else if last != tc.terminal {
				t.Errorf("terminal event: %s", last)
			}

			if tc.failure == nil &&
				(!strings.Contains(logs.String(), "session_id=session") || !strings.Contains(logs.String(), "context deadline exceeded")) {
				t.Errorf("save log: %s", logs.String())
			}
		})
	}
}

func TestRecallArchiveFailure(t *testing.T) {
	t.Parallel()
	hc := mock.NewMockhasuraClient(gomock.NewController(t))
	hc.EXPECT().
		GetAgentMessages(gomock.Any(), gomock.Any(), gomock.Any(), hasura.OrderByDesc).
		Return(nil, &clientv2.ErrorResponse{NetworkError: &clientv2.HTTPError{Code: 503, Message: "private"}})

	h := configuredHistory(t, `{"context_window":2048}`)
	h.archive = &messageArchive{sessionID: "session", client: hc, through: &messageCursor{}}

	var logs strings.Builder

	logger := slog.New(slog.NewTextHandler(&logs, nil))
	registry := tool.NewRegistry()
	h.registerRecall(t.Context(), registry, logger)

	result := executeTool(
		t.Context(),
		provider.ToolCall{ID: "id", Name: recallName, Arguments: `{"query":"search"}`},
		registry,
		logger,
	)
	if result.status != statusFailed || result.Content != toolExecutionFailMsg ||
		!strings.Contains(logs.String(), "session_id=session") ||
		!strings.Contains(logs.String(), "Hasura HTTP 503") ||
		strings.Contains(logs.String(), "private") {
		t.Errorf("result=%+v logs=%s", result, logs.String())
	}
}

func TestRecallCheckpointIDs(t *testing.T) {
	t.Parallel()

	const (
		old    = "aa000000-0000-4000-8000-000000000001"
		recent = "bb000000-0000-4000-8000-000000000002"
		last   = "cc000000-0000-4000-8000-000000000003"
	)

	for _, tc := range []struct {
		name, args string
		lookup     bool
		want       []string
	}{
		{"invalid ID", `{"expand":["call_123"]}`, false, nil},
		{"tail only", fmt.Sprintf(`{"expand":["bad",%q]}`, strings.ToUpper(recent)), false, []string{recent}},
		{"mixed IDs", fmt.Sprintf(`{"expand":[%q,"bad",%q,%q]}`, last, strings.ToUpper(old), old), true, []string{last, old}},
		{"tail range", fmt.Sprintf(`{"range":[%q,%q]}`, recent, last), false, []string{recent, last}},
		{"reversed range", fmt.Sprintf(`{"range":[%q,%q]}`, last, old), false, nil},
		{"archive to tail", fmt.Sprintf(`{"range":[%q,%q]}`, old, last), true, []string{old, recent, last}},
		{"single message", fmt.Sprintf(`{"range":[%q,%q]}`, old, old), true, []string{old}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			hc := mock.NewMockhasuraClient(gomock.NewController(t))
			through := &messageCursor{seq: 1}

			r := sessionRecall{
				archive: &messageArchive{sessionID: "session", client: hc, through: through},
				config:  recallConfig{MaxTokens: 1024, MaxResults: 5},
				records: []messageRecord{
					{id: recent, Role: provider.RoleUser, Content: "recent"},
					{id: last, Role: provider.RoleUser, Content: "last"},
				},
			}
			if tc.lookup {
				hc.EXPECT().GetAgentMessages(gomock.Any(), hasura.AiAgentMessagesBoolExp{
					SessionID: &hasura.UUIDComparisonExp{Eq: new("session")},
					Not:       through.beyond(hasura.OrderByAsc),
					ID:        &hasura.UUIDComparisonExp{In: []string{old}},
				}, new(archivePageSize), hasura.OrderByAsc).Return(&hasura.GetAgentMessages{
					AiAgentMessages: []*hasura.GetAgentMessages_AiAgentMessages{
						{ID: old, Role: "user", Content: "old", Seq: 1},
					},
				}, nil)
			}

			got, err := r.Execute(t.Context(), tc.args, slog.Default())
			if err != nil || len(tc.want) == 0 && got != "No matching session messages." ||
				strings.Count(got, "[") != len(tc.want) {
				t.Fatalf("unexpected result: %q, %v", got, err)
			}

			for _, id := range tc.want {
				var ok bool

				_, got, ok = strings.Cut(got, "["+id+" ")
				if !ok {
					t.Fatalf("missing or out-of-order ID %s", id)
				}
			}
		})
	}
}

func TestRecallArchivedRange(t *testing.T) {
	t.Parallel()

	hc := mock.NewMockhasuraClient(gomock.NewController(t))
	through := &messageCursor{seq: 200}
	r := sessionRecall{
		archive: &messageArchive{sessionID: "session", client: hc, through: through},
		config:  recallConfig{MaxTokens: 1024, MaxResults: 1},
	}
	first := &hasura.GetAgentMessages_AiAgentMessages{
		ID:      "aa000000-0000-4000-8000-000000000001",
		Seq:     10,
		Role:    "user",
		Content: "first",
	}
	last := &hasura.GetAgentMessages_AiAgentMessages{
		ID:      "aa000000-0000-4000-8000-000000000002",
		Seq:     100,
		Role:    "user",
		Content: "last",
	}
	lookup := hasura.AiAgentMessagesBoolExp{
		SessionID: &hasura.UUIDComparisonExp{Eq: new("session")},
		Not:       through.beyond(hasura.OrderByAsc),
		ID:        &hasura.UUIDComparisonExp{In: []string{first.ID, last.ID}},
	}
	hc.EXPECT().
		GetAgentMessages(gomock.Any(), lookup, new(archivePageSize), hasura.OrderByAsc).
		Return(&hasura.GetAgentMessages{
			AiAgentMessages: []*hasura.GetAgentMessages_AiAgentMessages{first, last},
		}, nil)

	// A full page would trigger a second fetch if recall kept scanning to the end.
	rows := make([]*hasura.GetAgentMessages_AiAgentMessages, archivePageSize)
	for i := range rows {
		rows[i] = &hasura.GetAgentMessages_AiAgentMessages{
			Seq:     first.Seq + hasura.BigInt(i) + 1,
			Role:    "assistant",
			Content: "next",
		}
	}

	hc.EXPECT().GetAgentMessages(gomock.Any(), hasura.AiAgentMessagesBoolExp{
		SessionID: lookup.SessionID, Not: cursorOf(last).beyond(hasura.OrderByAsc),
		And: []*hasura.AiAgentMessagesBoolExp{cursorOf(first).beyond(hasura.OrderByAsc)},
	}, new(archivePageSize), hasura.OrderByAsc).Return(&hasura.GetAgentMessages{AiAgentMessages: rows}, nil)

	args := fmt.Sprintf(`{"range":[%q,%q]}`, first.ID, last.ID)

	got, err := r.Execute(t.Context(), args, slog.Default())
	if err != nil || !strings.Contains(got, "first\n[more: request next page]") ||
		r.archive.through != through {
		t.Fatalf("unexpected archive page: %q, %v", got, err)
	}
}

func TestUnmanagedReplay(t *testing.T) {
	t.Parallel()
	hc := mock.NewMockhasuraClient(gomock.NewController(t))
	svc := &Service{hasura: hc}

	rows := make([]*hasura.GetAgentMessages_AiAgentMessages, 200)
	for i := range rows {
		rows[i] = &hasura.GetAgentMessages_AiAgentMessages{
			Seq:     hasura.BigInt(i) + 1,
			Role:    "user",
			Content: "message",
		}
	}

	hc.EXPECT().GetAgentMessages(gomock.Any(), hasura.AiAgentMessagesBoolExp{
		SessionID: &hasura.UUIDComparisonExp{Eq: new("session")},
	}, new(int64(512)), hasura.OrderByAsc).Return(&hasura.GetAgentMessages{AiAgentMessages: rows}, nil)

	h, err := svc.loadMessages(t.Context(), slog.Default(), "session", testAgent())
	if err != nil || len(h.messages) != len(rows) {
		t.Fatalf("replayed %d messages: %v", len(h.messages), err)
	}
}

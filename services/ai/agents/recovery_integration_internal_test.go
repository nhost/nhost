//go:build integration

package agents

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/nhost/nhost/services/ai/agents/mock"
	"github.com/nhost/nhost/services/ai/agents/provider"
	providermock "github.com/nhost/nhost/services/ai/agents/provider/mock"
	"github.com/nhost/nhost/services/ai/agents/tool"
	toolmock "github.com/nhost/nhost/services/ai/agents/tool/mock"
	"github.com/nhost/nhost/services/ai/hasura"
	"go.uber.org/mock/gomock"
)

type approvalFixture struct {
	svc      *Service
	db       *sql.DB
	hc       *mock.MockhasuraClient
	model    *providermock.MockProvider
	turn     messageTurn
	publicID string
}

func newApproval(t *testing.T, db, locks *sql.DB) *approvalFixture {
	t.Helper()

	var id string
	if err := db.QueryRowContext(t.Context(), `WITH a AS (
  INSERT INTO ai.agents(name,provider,model) VALUES ('fixture','openai','test-model') RETURNING id
) INSERT INTO ai.agent_sessions(agent_id) SELECT id FROM a RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}

	ctrl := gomock.NewController(t)
	hc := mock.NewMockhasuraClient(ctrl)
	p := providermock.NewMockProvider(ctrl)
	svc := handlerTestService(hc, nil, p)
	svc.lockSession = nil
	svc.adminSecret = ""
	svc.pending, svc.db, svc.webhookSecret = db, locks, "fixture-key"
	svc.hasuraAuth = &mockAuthClient{
		resp: &hasura.GetAgentSession{AiAgentSession: &hasura.GetAgentSession_AiAgentSession{}},
	}
	agent := testAgent()
	turn := newTurn(id, agent, nil)
	c, _ := newHandlerContext("{}", id)
	turn.callerFingerprint = svc.callerFingerprint(c.Request.Header)
	f := &approvalFixture{svc: svc, db: db, hc: hc, model: p, turn: turn}
	hc.EXPECT().GetAgentSession(gomock.Any(), gomock.Any()).Return(&hasura.GetAgentSession{
		AiAgentSession: &hasura.GetAgentSession_AiAgentSession{AgentID: agent.ID},
	}, nil).AnyTimes()
	hc.EXPECT().
		GetAgent(gomock.Any(), agent.ID).
		Return(&hasura.GetAgent{AiAgent: agent}, nil).
		AnyTimes()
	hc.EXPECT().
		GetAgentMessages(gomock.Any(), gomock.Any(), gomock.Any(), hasura.OrderByAsc).
		DoAndReturn(
			func(ctx context.Context, _ hasura.AiAgentMessagesBoolExp, _ *int64, _ hasura.OrderBy, _ ...any) (*hasura.GetAgentMessages, error) {
				return f.transcript(ctx, t), nil
			}).
		AnyTimes()
	f.propose(t)

	return f
}

func (f *approvalFixture) propose(t *testing.T) {
	t.Helper()

	f.publicID = uuid.NewString()
	result := streamResult{
		toolCalls: []provider.ToolCall{
			{
				ID:               "provider-private",
				Name:             "memory_update",
				Arguments:        privateArgs,
				ProviderMetadata: []byte(`"opaque"`),
			},
			{ID: "ordinary", Name: "graphql_mutation", Arguments: `{"query":"mutation { write }"}`},
		},
		publicIDs: callIDs{"provider-private": f.publicID},
	}

	batch := finishLoop([]messageRecord{assistantMessageFromResult(result)}, &result)
	if err := f.svc.persistLoop(t.Context(), f.turn, batch.Messages, batch); err != nil {
		t.Fatal(err)
	}
}

// Read from the isolated database on every replay, including after a lost response.
func (f *approvalFixture) transcript(ctx context.Context, t *testing.T) *hasura.GetAgentMessages {
	t.Helper()

	var payload []byte
	if err := f.db.QueryRowContext(ctx, `SELECT json_agg(json_build_object(
 'id', id, 'sessionID', session_id, 'turnID', turn_id, 'role', role, 'content', content,
 'status', status, 'toolCalls', tool_calls, 'toolName',tool_name, 'toolCallID',tool_call_id,
 'createdAt', created_at, 'seq', seq) ORDER BY created_at, seq)
 FROM ai.agent_messages WHERE session_id=$1`, f.turn.sessionID).Scan(&payload); err != nil {
		t.Fatal(err)
	}

	assertNoKnowledgePayload(t, string(payload))

	var messages hasura.GetAgentMessages
	if err := json.Unmarshal(payload, &messages.AiAgentMessages); err != nil {
		t.Fatal(err)
	}

	return &messages
}

func (f *approvalFixture) checkClosed(ctx context.Context, t *testing.T, first, second string) {
	t.Helper()

	rows := f.transcript(ctx, t).AiAgentMessages
	if len(rows) != 3 || rows[0].Role != provider.RoleAssistant {
		t.Fatalf("expected exactly one paired batch, got %d messages", len(rows))
	}

	for i, want := range []struct{ id, name, status string }{
		{"provider-private", "memory_update", first}, {"ordinary", "graphql_mutation", second},
	} {
		m := rows[i+1]
		if m.Role != provider.RoleTool || deptr(m.ToolCallID) != want.id ||
			deptr(m.ToolName) != want.name ||
			deptr(m.TurnID) != f.turn.id ||
			deptr(m.Status) != want.status ||
			want.status == statusInterrupted && !strings.Contains(m.Content, "outcome unknown") {
			t.Fatalf("call %d: incorrect pairing or status, got %s", i, deptr(m.Status))
		}
	}

	var removed bool
	if err := f.db.QueryRowContext(ctx, `SELECT NOT EXISTS(SELECT FROM ai.agent_pending_approvals WHERE session_id=$1)`, f.turn.sessionID).
		Scan(&removed); err != nil ||
		!removed {
		t.Fatalf("private proposal not removed: %v", err)
	}
}

func (f *approvalFixture) decisions(approved bool) string {
	return fmt.Sprintf(
		`{"decisions":[{"tool_call_id":"ordinary","approved":%t},{"tool_call_id":%q,"approved":%t}]}`,
		approved,
		f.publicID,
		approved,
	)
}

func (f *approvalFixture) load(t *testing.T) (conversation, approvalBatch) {
	t.Helper()
	ctx := t.Context()

	h, err := f.svc.loadMessages(ctx, slog.Default(), f.turn.sessionID, f.turn.agent)
	if err != nil {
		t.Fatal(err)
	}

	batch, err := f.svc.inspectApproval(ctx, f.turn.sessionID, &h)
	if err != nil || batch.ids == nil {
		t.Fatalf("unable to restore proposal: %v", err)
	}

	return h, batch
}

func (f *approvalFixture) exec(t *testing.T, query string) {
	t.Helper()

	if _, err := f.db.ExecContext(t.Context(), query, f.turn.sessionID); err != nil {
		t.Fatal(err)
	}
}

func TestKnowledgeApproval(t *testing.T) {
	t.Parallel()
	db, locks := pendingDatabases(t)

	t.Run("mixed batch", func(t *testing.T) {
		t.Parallel()
		checkMixedApproval(t, newApproval(t, db, locks))
	})

	t.Run("independent execution deadlines", func(t *testing.T) {
		t.Parallel()
		checkApprovalDeadlines(t, newApproval(t, db, locks))
	})

	t.Run("approve only the ordinary mutation", func(t *testing.T) {
		t.Parallel()
		checkOrdinaryMutation(t, newApproval(t, db, locks))
	})

	t.Run("session visibility, credentials and cancellation", func(t *testing.T) {
		t.Parallel()
		f := newApproval(t, db, locks)

		original := f.decisions(true)
		providers := f.svc.providers

		f.svc.providers = nil // Changed credentials must fail even before provider lookup.
		for _, header := range []string{"X-Hasura-Role", "Authorization", ""} {
			c, rec := newHandlerContext(original, f.turn.sessionID)
			if header != "" {
				c.Request.Header.Set(header, "changed")
			} else {
				f.svc.providers = providers
			}
			// With unchanged credentials the current registry still lacks the tools.
			f.svc.HandleApproveTools(c)
			assertJSONError(t, rec, http.StatusForbidden, "forbidden")
		}

		auth := f.svc.hasuraAuth
		f.svc.hasuraAuth = &mockAuthClient{resp: &hasura.GetAgentSession{}}
		c, rec := newHandlerContext(f.decisions(false), f.turn.sessionID)
		c.Request.Header.Set("X-Hasura-Role", "revoked")
		f.svc.HandleApproveTools(c)
		assertJSONError(t, rec, http.StatusForbidden, "forbidden")

		f.svc.hasuraAuth = auth
		c, rec = newHandlerContext(f.decisions(false), f.turn.sessionID)
		c.Request.Header.Set("Authorization", "refreshed")
		f.svc.HandleApproveTools(c)
		assertSSE(t, rec, "tool_denied", "done")
		assertNoKnowledgePayload(t, rec.Body.String())
		f.checkClosed(t.Context(), t, statusDenied, statusDenied)
		f.turn = newTurn(f.turn.sessionID, f.turn.agent, nil)
		f.turn.callerFingerprint = f.svc.callerFingerprint(c.Request.Header)
		f.propose(t)
		c, rec = newHandlerContext(original, f.turn.sessionID)
		f.svc.HandleApproveTools(c)
		assertJSONError(t, rec, http.StatusBadRequest, "invalid tool decisions")
		f.load(t)
	})

	tests := []struct{ name, damage, first, second string }{
		{
			"lost approval SSE",
			`UPDATE ai.agent_pending_approvals SET expires_at=now() WHERE session_id=$1`,
			statusDenied,
			statusDenied,
		},
		{
			"missing",
			`DELETE FROM ai.agent_pending_approvals WHERE session_id=$1`,
			statusInterrupted,
			statusInterrupted,
		},
		{
			"changed argument",
			`UPDATE ai.agent_pending_approvals SET calls=jsonb_set(calls,'{0,arguments}','"other"') WHERE session_id=$1`,
			statusInterrupted,
			statusInterrupted,
		},
		{
			"changed ordinary transcript arguments",
			`UPDATE ai.agent_messages SET tool_calls=jsonb_set(tool_calls,'{1,arguments}','"other"') WHERE session_id=$1`,
			statusInterrupted,
			statusInterrupted,
		},
		{
			"changed turn",
			`UPDATE ai.agent_pending_approvals SET turn_id=gen_random_uuid() WHERE session_id=$1`,
			statusInterrupted,
			statusInterrupted,
		},
		{
			"corrupt state",
			`UPDATE ai.agent_pending_approvals SET state=jsonb_build_object(calls->0->>'public_id',1) WHERE session_id=$1`,
			statusInterrupted,
			statusInterrupted,
		},
		{
			"crash after claim",
			`UPDATE ai.agent_pending_approvals SET state=jsonb_build_object(calls->0->>'public_id','{"status":"claimed"}'::jsonb) WHERE session_id=$1`,
			statusInterrupted,
			statusDenied,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newApproval(t, db, locks)
			f.exec(t, tt.damage)
			f.model.EXPECT().
				StreamResponse(gomock.Any(), gomock.Any()).
				DoAndReturn(func(_ context.Context, req provider.StreamRequest) <-chan provider.Event {
					assertNoKnowledgePayload(t, req)

					if len(req.Messages) != 4 || req.Messages[3].Content != "continue" {
						t.Fatal("new turn didn't include the paired history")
					}

					return eventChan(provider.NewCompleteEvent(provider.StopReasonEndTurn))
				})
			captureMessages(f.hc, 2)
			c, rec := newHandlerContext(`{"message":"continue"}`, f.turn.sessionID)
			f.svc.HandleStreamMessage(c)
			assertSSE(t, rec, "done")
			f.checkClosed(t.Context(), t, tt.first, tt.second)
		})
	}

	t.Run("concurrent expiry", func(t *testing.T) {
		t.Parallel()
		f := newApproval(t, db, locks)

		release, err := f.svc.tryLockSession(t.Context(), f.turn.sessionID)
		if err != nil {
			t.Fatal(err)
		}
		defer release()

		_, batch := f.load(t)
		if err := batch.record(
			t.Context(),
			f.publicID,
			callOutcome{Status: statusClaimed},
		); err != nil {
			t.Fatal(err)
		}

		f.exec(t, `UPDATE ai.agent_pending_approvals SET expires_at=now() WHERE session_id=$1`)
		c, rec := newHandlerContext(`{"message":"continue"}`, strings.ToUpper(f.turn.sessionID))
		f.svc.HandleStreamMessage(c)
		assertJSONError(t, rec, http.StatusConflict, "session is busy")

		if err := batch.record(
			t.Context(),
			f.publicID,
			callOutcome{Status: statusCompleted},
		); err != nil {
			t.Fatal(err)
		}

		if err := batch.record(
			t.Context(),
			"ordinary",
			callOutcome{Status: statusClaimed},
		); !errors.Is(
			err,
			errPendingProposal,
		) {
			t.Fatalf("expired claim: %v", err)
		}

		if _, err := batch.finish(t.Context()); err != nil {
			t.Fatal(err)
		}

		f.checkClosed(t.Context(), t, statusCompleted, statusDenied)
	})
}

func TestKnowledgeApprovalFailures(t *testing.T) {
	t.Parallel()
	db, locks := pendingDatabases(t)
	// Fail at the database boundary, not by short-circuiting the call in Go.
	if _, err := db.ExecContext(
		t.Context(),
		`CREATE TABLE fail_approval (id uuid PRIMARY KEY, stage text);
CREATE FUNCTION fail_transition() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE stage text;
BEGIN
  SELECT f.stage INTO stage FROM fail_approval f WHERE f.id=NEW.session_id;
  IF TG_TABLE_NAME = 'agent_messages' THEN
    IF stage='pair' AND NEW.tool_call_id='ordinary' THEN RAISE EXCEPTION 'pair'; END IF;
  ELSIF NEW.state->(NEW.calls->0->>'public_id')->>'status'=stage THEN
    RAISE EXCEPTION 'state';
  END IF;
  RETURN NEW;
END; $$;
CREATE TRIGGER fail_state BEFORE UPDATE ON ai.agent_pending_approvals FOR EACH ROW EXECUTE FUNCTION fail_transition();
CREATE TRIGGER fail_pair BEFORE INSERT ON ai.agent_messages FOR EACH ROW EXECUTE FUNCTION fail_transition()`,
	); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name, stage, want string
		dispatch          bool
	}{
		{"claim write rejected", statusClaimed, statusDenied, false},
		{"lost outcome after effect", statusCompleted, statusInterrupted, true},
		{"lost pairing after outcome", "pair", statusCompleted, true},
		{"disconnect during effect", "disconnect", statusCompleted, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newApproval(t, db, locks)
			_, batch := f.load(t)

			_, stale := f.load(t)
			if _, err := db.ExecContext(
				t.Context(),
				`INSERT INTO fail_approval VALUES ($1,$2)`,
				f.turn.sessionID,
				tt.stage,
			); err != nil {
				t.Fatal(err)
			}

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			registry := tool.NewRegistry()
			write := toolmock.NewMockTool(gomock.NewController(t))
			write.EXPECT().
				Definition().
				Return(provider.ToolDefinition{Name: "memory_update"}).
				AnyTimes()

			if tt.dispatch {
				write.EXPECT().Execute(gomock.Any(), privateArgs, gomock.Any()).DoAndReturn(
					func(callCtx context.Context, _ string, _ *slog.Logger) (string, error) {
						if tt.stage == "disconnect" {
							cancel()

							if callCtx.Err() == nil {
								t.Fatal("tool execution ignored caller cancellation")
							}
						}

						return privateResult, nil
					})
			}

			mustRegister(t, registry, write)

			approved := map[string]bool{f.publicID: true, "ordinary": tt.stage == "disconnect"}
			if _, err := batch.dispatch(ctx, approved, registry, slog.Default()); err == nil {
				t.Fatal("resumed after failure")
			}

			f.exec(t, `DELETE FROM fail_approval WHERE id=$1`)

			if tt.stage == "pair" {
				if len(f.transcript(t.Context(), t).AiAgentMessages) != 1 {
					t.Fatal("one tool result committed without its sibling")
				}

				var state string
				if err := db.QueryRowContext(t.Context(), `SELECT state FROM ai.agent_pending_approvals WHERE session_id=$1`, f.turn.sessionID).
					Scan(&state); err != nil {
					t.Fatal(err)
				}

				assertNoKnowledgePayload(t, state)

				c, rec := newHandlerContext(f.decisions(true), f.turn.sessionID)
				f.svc.HandleApproveTools(c)
				assertJSONError(t, rec, http.StatusConflict, "protected approval required")
			}

			if _, err := stale.dispatch(
				t.Context(),
				approved,
				registry,
				slog.Default(),
			); !errors.Is(
				err,
				errPendingProposal,
			) {
				t.Fatalf("stale dispatch: %v", err)
			}

			f.checkClosed(t.Context(), t, tt.want, statusDenied)
		})
	}
}

func checkApprovalDeadlines(t *testing.T, f *approvalFixture) {
	t.Helper()
	_, batch := f.load(t)
	registry := tool.NewRegistry()
	ctrl := gomock.NewController(t)

	var previous time.Time
	for _, call := range batch.calls {
		write := toolmock.NewMockTool(ctrl)
		write.EXPECT().Definition().Return(provider.ToolDefinition{Name: call.Name}).AnyTimes()
		write.EXPECT().Execute(gomock.Any(), call.Arguments, gomock.Any()).DoAndReturn(
			func(ctx context.Context, _ string, _ *slog.Logger) (string, error) {
				deadline, ok := ctx.Deadline()
				if !ok || !deadline.After(previous) || ctx.Err() != nil {
					t.Fatalf("%s did not get a fresh execution deadline", call.Name)
				}

				previous = deadline

				return "done", nil
			})
		mustRegister(t, registry, write)
	}

	approved := map[string]bool{f.publicID: true, "ordinary": true}
	if _, err := batch.dispatch(t.Context(), approved, registry, slog.Default()); err != nil {
		t.Fatal(err)
	}

	f.checkClosed(t.Context(), t, statusCompleted, statusCompleted)
}

func checkMixedApproval(t *testing.T, f *approvalFixture) {
	t.Helper()
	h, batch := f.load(t)
	ctrl := gomock.NewController(t)
	registry := tool.NewRegistry()
	write := toolmock.NewMockTool(ctrl)
	write.EXPECT().
		Definition().
		Return(provider.ToolDefinition{Name: "memory_update"}).
		AnyTimes()
	write.EXPECT().Execute(gomock.Any(), privateArgs, gomock.Any()).DoAndReturn(
		func(ctx context.Context, _ string, _ *slog.Logger) (string, error) {
			var claimed bool
			if err := f.db.QueryRowContext(ctx, `SELECT state->$2::text->>'status'='claimed' FROM ai.agent_pending_approvals WHERE session_id=$1`, f.turn.sessionID, f.publicID).
				Scan(&claimed); err != nil ||
				!claimed {
				t.Fatal("effect dispatched without durable claim")
			}

			return privateResult, nil
		})
	mustRegister(t, registry, write)
	mustRegister(t, registry, &fakeTool{name: "graphql_mutation", result: "ordinary result"})
	f.model.EXPECT().
		StreamResponse(gomock.Any(), gomock.Any()).
		DoAndReturn(func(ctx context.Context, req provider.StreamRequest) <-chan provider.Event {
			f.checkClosed(ctx, t, statusCompleted, statusCompleted)

			if len(req.Messages) != 3 || req.Messages[0].ToolCalls[0].Arguments != privateArgs ||
				string(req.Messages[0].ToolCalls[0].ProviderMetadata) != `"opaque"` ||
				req.Messages[1].Content != privateResult ||
				req.Messages[1].ToolCallID != "provider-private" ||
				req.Messages[2].Content != "ordinary result" {
				t.Fatal("resumed model lost live calls, metadata or results")
			}

			return eventChan(
				provider.NewContentDeltaEvent("resumed"),
				provider.NewCompleteEvent(provider.StopReasonEndTurn),
			)
		})
	persisted := captureMessages(f.hc, 1)
	c, rec := newHandlerContext(f.decisions(true), f.turn.sessionID)

	_, req, ok := parseApprovalRequest(c)
	if !ok || !batch.validDecisions(req.Decisions) {
		t.Fatal("decisions rejected")
	}

	f.svc.resumeProtected(
		c,
		slog.Default(),
		f.model,
		registry,
		h,
		&batch,
		req.Decisions,
		f.turn,
	)
	assertSSE(t, rec, "tool_result", "done")

	wire := rec.Body.String()
	if !strings.Contains(wire, f.publicID) || strings.Contains(wire, "provider-private") ||
		strings.Contains(wire, "opaque") ||
		len(*persisted) != 1 ||
		deptr((*persisted)[0].Role) != provider.RoleAssistant {
		t.Fatal("wrong wire mapping or duplicate persistence")
	}

	assertNoKnowledgePayload(t, *persisted)

	c, rec = newHandlerContext(f.decisions(true), f.turn.sessionID)
	f.svc.HandleApproveTools(c)
	assertJSONError(t, rec, http.StatusBadRequest, "no pending tool approvals")
}

func checkOrdinaryMutation(t *testing.T, f *approvalFixture) {
	t.Helper()

	var writes atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Header.Get("X-Hasura-Admin-Secret") != handlerTestAdminSecret {
			t.Error("missing caller headers")
		}

		writes.Add(1)

		if _, err := w.Write([]byte(`{"data":{"write":true}}`)); err != nil {
			t.Error(err)
		}
	}))
	defer srv.Close()

	f.svc.graphqlURL = srv.URL
	f.turn.agent.ToolsConfig = []byte(`{"graphql":{"require_approval_mutations":true}}`)
	body := strings.Replace(f.decisions(false), `"approved":false`, `"approved":true`, 1)

	// Session access can change between the initial check and dispatch.
	allowed := f.svc.hasuraAuth
	auth := mock.NewMockagentSessionGetter(gomock.NewController(t))
	gomock.InOrder(
		auth.EXPECT().
			GetAgentSession(gomock.Any(), f.turn.sessionID, gomock.Any()).
			Return(&hasura.GetAgentSession{AiAgentSession: &hasura.GetAgentSession_AiAgentSession{}}, nil),
		auth.EXPECT().
			GetAgentSession(gomock.Any(), f.turn.sessionID, gomock.Any()).
			Return(&hasura.GetAgentSession{}, nil),
	)
	f.svc.hasuraAuth = auth
	c, rec := newHandlerContext(body, f.turn.sessionID)
	f.svc.HandleApproveTools(c)
	assertJSONError(t, rec, http.StatusForbidden, "forbidden")

	if writes.Load() != 0 {
		t.Fatal("dispatched after session revocation")
	}

	f.svc.hasuraAuth = allowed
	f.model.EXPECT().
		StreamResponse(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, req provider.StreamRequest) <-chan provider.Event {
			assertNoKnowledgePayload(t, req)
			return eventChan(provider.NewCompleteEvent(provider.StopReasonEndTurn))
		})
	captureMessages(f.hc, 1)
	c, rec = newHandlerContext(body, f.turn.sessionID)
	f.svc.HandleApproveTools(c)
	assertSSE(t, rec, "tool_denied", "tool_result", "done")
	assertNoKnowledgePayload(t, rec.Body.String())
	f.checkClosed(t.Context(), t, statusDenied, statusCompleted)

	if writes.Load() != 1 {
		t.Fatal("expected exactly one ordinary write")
	}
}

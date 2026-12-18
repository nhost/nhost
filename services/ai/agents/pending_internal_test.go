package agents

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/nhost/nhost/services/ai/agents/mock"
	"github.com/nhost/nhost/services/ai/agents/provider"
	providermock "github.com/nhost/nhost/services/ai/agents/provider/mock"
	"github.com/nhost/nhost/services/ai/agents/tool"
	"github.com/nhost/nhost/services/ai/hasura"
	"go.uber.org/mock/gomock"
)

func TestKnowledgePendingFingerprint(t *testing.T) {
	t.Parallel()

	svc := &Service{webhookSecret: "replica-key"}
	headers := http.Header{
		"Authorization": {"private-credential", "ignored"},
		"X-Hasura-Role": {"user"}, "X-Hasura-Group": {"a", "b"},
	}

	want := svc.callerFingerprint(headers)
	if len(want) != sha256.Size || bytes.Contains(want, []byte("private-credential")) {
		t.Fatal("expected an opaque fingerprint")
	}

	tests := []struct {
		name   string
		key    string
		change func(http.Header)
		same   bool
	}{
		{"matching replica", svc.webhookSecret, func(h http.Header) {
			h.Set("Cookie", "ignored")
			h.Set("Authorization", "private-credential")
			h.Del("X-Hasura-Role")
			h["x-hasura-role"] = []string{"user"}
		}, true},
		{"changed secret", "other", func(http.Header) {}, false},
		{
			"changed bearer",
			svc.webhookSecret,
			func(h http.Header) { h.Set("Authorization", "new") },
			false,
		},
		{
			"changed role",
			svc.webhookSecret,
			func(h http.Header) { h.Set("X-Hasura-Role", "other") },
			false,
		},
		{
			"reordered",
			svc.webhookSecret,
			func(h http.Header) { h["X-Hasura-Group"] = []string{"b", "a"} },
			false,
		},
		{
			"joined",
			svc.webhookSecret,
			func(h http.Header) { h.Set("X-Hasura-Group", `a" "b`) },
			false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			h := headers.Clone()
			tt.change(h)

			other := &Service{webhookSecret: tt.key}
			if bytes.Equal(other.callerFingerprint(h), want) != tt.same {
				t.Fatal("fingerprint did not match forwarded credentials")
			}
		})
	}
}

func pendingEvents(calls ...provider.ToolCall) <-chan provider.Event {
	events := make([]provider.Event, 0, len(calls)+1)
	for i := range calls {
		events = append(events, provider.NewToolEvent(provider.EventToolUseDone, &calls[i]))
	}

	return eventChan(append(events, provider.NewCompleteEvent(provider.StopReasonToolUse))...)
}

func TestKnowledgePendingPublicIDs(t *testing.T) {
	t.Parallel()

	ordinary := provider.ToolCall{ID: "ordinary", Name: "lookup", Arguments: `{}`}
	call := provider.ToolCall{
		ID:               "provider-id",
		Name:             "memory_create",
		Arguments:        privateArgs,
		ProviderMetadata: []byte(`"opaque"`),
	}

	tests := []struct {
		name         string
		pause, allow bool
	}{
		{"immediate", false, true}, {"approved", true, true}, {"denied", true, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			p := providermock.NewMockProvider(gomock.NewController(t))
			registry := tool.NewRegistry()
			mustRegister(t, registry, &fakeTool{name: call.Name, result: privateResult})
			mustRegister(t, registry, &fakeTool{name: ordinary.Name, result: "ok"})

			if tt.pause {
				registry.SetRequiresApproval(ordinary.Name)
			}

			logger := slog.New(slog.DiscardHandler)

			previous := ""
			for range 2 {
				writer := &fakeWriter{}

				expectStreamResponses(p, pendingEvents(ordinary, call))

				if !tt.pause {
					expectStreamResponses(
						p,
						eventChan(provider.NewCompleteEvent(provider.StopReasonEndTurn)),
					)
				}

				result, err := RunAgentLoop(
					t.Context(),
					p,
					"model",
					"",
					nil,
					registry,
					writer,
					logger,
				)
				if err != nil {
					t.Fatal(err)
				}

				var event struct {
					ID string `json:"id"`
				}
				if err := json.Unmarshal(
					[]byte(strings.TrimPrefix(writer.events[1], "tool_call:")),
					&event,
				); err != nil {
					t.Fatal(err)
				}

				if uuid.Validate(event.ID) != nil || event.ID == previous ||
					result.Messages[0].ToolCalls[1].ID != call.ID {
					t.Fatal("expected a fresh public ID distinct from provider state")
				}

				previous = event.ID

				var row messageRecord
				if tt.pause {
					svc := &Service{}
					svc.sendApprovalRequired(t.Context(), writer, registry, result, logger)

					c, _ := newHandlerContext("{}", "session")
					rows := processDecisions(
						c,
						result.PendingCalls,
						result.publicIDs,
						map[string]bool{
							event.ID:    tt.allow,
							ordinary.ID: true,
						},
						registry,
						writer,
						logger,
					)
					row = rows[1]
				} else {
					row = result.Messages[2]
				}

				wire := strings.Join(writer.events, "\n")

				count := 2
				if tt.pause {
					count++
				}

				if row.ToolCallID != call.ID || (row.status == statusCompleted) != tt.allow ||
					strings.Contains(wire, call.ID) || strings.Contains(wire, "opaque") ||
					strings.Count(
						wire,
						`"`+event.ID+`"`,
					) != count || strings.Count(wire, `"ordinary"`) != count ||
					strings.Contains(wire, "tool_denied:") == tt.allow {
					t.Fatal(
						"public call, approval, decision and result IDs must agree without changing internal pairing",
					)
				}
			}
		})
	}
}

func TestKnowledgePendingRejectAmbiguousCalls(t *testing.T) {
	t.Parallel()

	call := provider.ToolCall{ID: "shared", Name: "knowledge_read", Arguments: privateArgs}
	ordinary := provider.ToolCall{ID: call.ID, Name: "other"}
	other := provider.ToolCall{ID: "unrelated", Name: "another"}

	tests := []struct {
		name  string
		calls []provider.ToolCall
	}{
		{"knowledge repeated", []provider.ToolCall{call, call}},
		{"ordinary first", []provider.ToolCall{ordinary, call}},
		{"ordinary last", []provider.ToolCall{call, ordinary}},
		{"earlier collision", []provider.ToolCall{other, other, call}},
		{"empty", []provider.ToolCall{{Name: call.Name}}},
		{"unavailable", []provider.ToolCall{other, {ID: "c", Name: "memory_delete"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			p := providermock.NewMockProvider(gomock.NewController(t))
			expectStreamResponses(p, pendingEvents(tt.calls...))

			registry := tool.NewRegistry()
			mustRegister(t, registry, &fakeTool{name: call.Name})
			registry.SetRequiresApproval(call.Name)
			registry.SetRequiresApproval(other.Name)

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
			if !errors.Is(err, errUnknownProvider) || result.PendingCalls != nil ||
				hasPendingApprovals(result.Messages) {
				t.Fatal("ambiguous batch reached approval")
			}
		})
	}

	var stream streamResult

	id, err := stream.addCall(call)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := stream.addCall(provider.ToolCall{ID: id, Name: "other"}); err == nil {
		t.Fatal("public ID reused by a provider")
	}
}

func TestKnowledgePendingWriteFailure(t *testing.T) {
	t.Parallel()
	ctrl := gomock.NewController(t)
	db := mock.NewMockpendingDB(ctrl)
	db.EXPECT().
		ExecContext(gomock.Any(), insertProposal, gomock.Any()).
		Return(nil, fmt.Errorf("%s: %w", privateArgs, errExecForTest))

	hc := mock.NewMockhasuraClient(ctrl)
	captured := captureMessages(hc, 1)
	p := providermock.NewMockProvider(ctrl)
	call := provider.ToolCall{ID: "c", Name: "memory_create", Arguments: privateArgs}
	expectStreamResponses(p, pendingEvents(call))

	svc := &Service{pending: db, hasura: hc, webhookSecret: "replica-key"}
	registry := tool.NewRegistry()
	mustRegister(t, registry, &fakeTool{name: call.Name})
	registry.SetRequiresApproval(call.Name)

	c, _ := newHandlerContext("{}", "session")
	turn := newTurn("session", testAgent(), nil)
	turn.callerFingerprint = svc.callerFingerprint(c.Request.Header)
	writer := &fakeWriter{}

	var logs strings.Builder

	prior := toolResult(
		provider.ToolCall{ID: "prior", Name: "ordinary"},
		"done",
		statusCompleted,
		nil,
	)
	svc.runAndPersist(
		t.Context(),
		slog.New(slog.NewTextHandler(&logs, nil)),
		writer,
		p,
		registry,
		conversation{},
		turn,
		[]messageRecord{prior},
	)

	if len(*captured) != 1 || *(*captured)[0].ID != prior.id || len(writer.events) != 2 ||
		writer.events[1] != "error:failed to persist messages" {
		t.Fatal("expected only the prior result persisted and no approval request")
	}

	assertNoKnowledgePayload(t, logs.String())
}

func TestKnowledgePendingNoTranscriptDispatch(t *testing.T) {
	t.Parallel()
	hc := mock.NewMockhasuraClient(gomock.NewController(t))
	expectLoadAgent(hc)
	hc.EXPECT().
		GetAgentMessages(gomock.Any(), gomock.Any(), gomock.Any(), hasura.OrderByAsc).
		Return(&hasura.GetAgentMessages{
			AiAgentMessages: []*hasura.GetAgentMessages_AiAgentMessages{
				{
					Role: provider.RoleAssistant,
					ToolCalls: []byte(
						`[{"id":"internal","name":"memory_create","arguments":"{}"}]`,
					),
				},
			},
		}, nil)
	svc := handlerTestService(hc, &handlerLockRecorder{}, nil)
	c, rec := newHandlerContext(
		`{"decisions":[{"tool_call_id":"internal","approved":true}]}`,
		handlerTestSessionID,
	)
	svc.HandleApproveTools(c)
	assertJSONError(t, rec, http.StatusConflict, "protected approval required")
}

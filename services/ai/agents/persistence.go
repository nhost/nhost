package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/nhost/nhost/services/ai/agents/provider"
	"github.com/nhost/nhost/services/ai/agents/tool"
	"github.com/nhost/nhost/services/ai/hasura"
)

// One user message can span several model invocations and approval requests.
// The turn ID stays fixed; each request snapshots the current agent settings.
type messageTurn struct {
	sessionID         string
	id                string
	agent             *hasura.GetAgent_AiAgent
	callerFingerprint []byte
}

func newTurn(sessionID string, agent *hasura.GetAgent_AiAgent, resumeID *string) messageTurn {
	// Pending approvals from before the migration have no turn ID.
	if resumeID == nil {
		resumeID = new(uuid.NewString())
	}

	return messageTurn{sessionID: sessionID, id: *resumeID, agent: agent, callerFingerprint: nil}
}

func (s *Service) persistMessages(
	ctx context.Context,
	turn messageTurn,
	messages []messageRecord,
) error {
	objects := make([]*hasura.AiAgentMessagesInsertInput, 0, len(messages))
	for _, msg := range messages {
		object, err := turn.insertInput(msg)
		if err != nil {
			return err
		}

		objects = append(objects, object)
	}

	if _, err := s.hasura.InsertAgentMessages(ctx, objects); err != nil {
		return fmt.Errorf("failed to insert messages: %w", err)
	}

	return nil
}

// Match the exact registry names, independent of the current caller's grants.
// An MCP tool with the same advertised name has its own namespaced registry key.
func isKnowledgeTool(name string) bool {
	switch name {
	case tool.KnowledgeSearch,
		tool.KnowledgeRead,
		tool.MemoryCreate,
		tool.MemoryUpdate,
		tool.MemoryDelete:
		return true
	default:
		return false
	}
}

func isKnowledgeCall(call provider.ToolCall) bool {
	return isKnowledgeTool(call.Name)
}

func isKnowledgeMessage(msg provider.Message) bool {
	return isKnowledgeTool(msg.ToolName) || slices.ContainsFunc(msg.ToolCalls, isKnowledgeCall)
}

// forHistory is the shared transcript projection, including for recall of a
// still-live turn. The model and pending approvals can still need the original
// calls, so never rewrite their backing array or the opaque provider state.
func (msg messageRecord) forHistory() messageRecord {
	if msg.Role == provider.RoleTool && isKnowledgeTool(msg.ToolName) {
		msg.Content = `{"result":"` + msg.omittedResult() + `"}`
	}

	cloned := false
	for i, call := range msg.ToolCalls {
		if !isKnowledgeCall(call) || call.Arguments == "{}" {
			continue
		}

		if !cloned {
			msg.ToolCalls = slices.Clone(msg.ToolCalls)
			cloned = true
		}

		msg.ToolCalls[i].Arguments = "{}"
	}

	return msg
}

func (msg messageRecord) omittedResult() string {
	switch msg.status {
	case statusInterrupted:
		return "interrupted; outcome unknown; result omitted"
	case statusCompleted, statusFailed, statusDenied, statusSkipped:
		return msg.status + "; result omitted"
	default:
		return "result omitted"
	}
}

func (turn messageTurn) insertInput(msg messageRecord) (*hasura.AiAgentMessagesInsertInput, error) {
	msg = msg.forHistory()

	object := &hasura.AiAgentMessagesInsertInput{ //nolint:exhaustruct
		ID:                 &msg.id,
		SessionID:          &turn.sessionID,
		TurnID:             &turn.id,
		Role:               &msg.Role,
		Content:            &msg.Content,
		DurationMs:         (*hasura.BigInt)(msg.durationMs),
		TimeToFirstTokenMs: (*hasura.BigInt)(msg.firstTokenMs),
	}
	if msg.status != "" {
		object.Status = &msg.status
	}

	if msg.Role == provider.RoleAssistant {
		object.Provider = &turn.agent.Provider
		object.Model = &turn.agent.Model

		if msg.stopReason != "" {
			object.StopReason = &msg.stopReason
		}

		if s := msg.snapshot; s != nil {
			object.ContextWindow = &s.ContextWindow
			object.EstimatedInputTokens = &s.EstimatedInputTokens
			object.ReservedOutputTokens = &s.ReservedOutputTokens
			object.AvailableTokens = &s.AvailableTokens
			object.ContextCompaction = s.compaction
		}

		if err := setUsage(object, msg.usage); err != nil {
			return nil, err
		}
	}

	if len(msg.ToolCalls) > 0 {
		b, err := json.Marshal(msg.ToolCalls)
		if err != nil {
			return nil, fmt.Errorf("failed to marshal tool calls: %w", err)
		}

		object.ToolCalls = b
	}

	if msg.ToolCallID != "" {
		object.ToolCallID = &msg.ToolCallID
	}

	if msg.ToolName != "" {
		object.ToolName = &msg.ToolName
	}

	return object, nil
}

func setUsage(object *hasura.AiAgentMessagesInsertInput, usage *provider.Usage) error {
	if usage == nil {
		return nil
	}

	if usage.ResponseID != "" {
		object.ProviderResponseID = &usage.ResponseID
	}

	object.InputTokens = (*hasura.BigInt)(usage.InputTokens)
	object.OutputTokens = (*hasura.BigInt)(usage.OutputTokens)
	object.TotalTokens = (*hasura.BigInt)(usage.TotalTokens)
	object.CacheReadTokens = (*hasura.BigInt)(usage.CacheReadTokens)
	object.CacheWriteTokens = (*hasura.BigInt)(usage.CacheWriteTokens)
	object.ReasoningTokens = (*hasura.BigInt)(usage.ReasoningTokens)

	if usage.CostUSD != nil {
		object.CostUsd = usage.CostUSD
		object.CostSource = new("reported")
	}

	if len(usage.Details) > 0 {
		details, err := json.Marshal(usage.Details)
		if err != nil {
			return fmt.Errorf("marshal token breakdown: %w", err)
		}

		object.UsageDetails = details
	}

	return nil
}

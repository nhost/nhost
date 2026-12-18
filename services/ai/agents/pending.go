package agents

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"time"

	"github.com/nhost/nhost/services/ai/internal/callerheaders"
)

const pendingWriteTimeout = 5 * time.Second

var errPendingProposal = errors.New("invalid protected approval proposal")

//go:generate mockgen -package mock -destination mock/pending.go --source=pending.go pendingDB
type pendingDB interface {
	BeginTx(ctx context.Context, opts *sql.TxOptions) (*sql.Tx, error)
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// pendingCall is the immutable private projection, in provider order. Opaque
// continuation state stays on the assistant, not in this mapping or SSE.
type pendingCall struct {
	ProviderID string `json:"provider_id"`
	PublicID   string `json:"public_id"`
	Name       string `json:"name"`
	Arguments  string `json:"arguments"`
}

func (s *Service) callerFingerprint(headers http.Header) []byte {
	if s.webhookSecret == "" {
		return nil
	}

	forwarded := make(http.Header)
	callerheaders.Forward(forwarded, headers)

	mac := hmac.New(sha256.New, []byte(s.webhookSecret))
	mac.Write([]byte("nhost.ai.knowledge.approval.v1\x00"))

	for _, key := range slices.Sorted(maps.Keys(forwarded)) {
		// Quote each value independently, preserving repeated values and order.
		mac.Write(fmt.Appendf(nil, "%q=%q\n", key, forwarded[key]))
	}

	return mac.Sum(nil)
}

// Persist completed work first, including earlier approval results. A failed
// proposal must not make an already executed ordinary tool replayable.
func (s *Service) persistLoop(
	ctx context.Context, turn messageTurn, messages []messageRecord, result LoopResult,
) error {
	if !slices.ContainsFunc(result.PendingCalls, isKnowledgeCall) {
		if len(messages) == 0 {
			return nil
		}

		return s.persistMessages(ctx, turn, messages)
	}

	last := len(messages) - 1
	if !hasPendingApprovals(messages) || len(messages[last].ToolCalls) != len(result.PendingCalls) {
		return errPendingProposal
	}

	if last > 0 {
		if err := s.persistMessages(ctx, turn, messages[:last]); err != nil {
			return err
		}
	}

	calls := make([]pendingCall, len(result.PendingCalls))
	for i, call := range result.PendingCalls {
		projected := messages[last].ToolCalls[i]

		id := result.publicIDs.public(call.ID, call.Name)
		if id == "" || projected.ID != call.ID || projected.Name != call.Name {
			return errPendingProposal
		}

		calls[i] = pendingCall{
			ProviderID: call.ID, PublicID: id, Name: call.Name, Arguments: call.Arguments,
		}
	}

	return s.saveProposal(ctx, turn, messages[last], calls)
}

// A single statement gives the transcript and private proposal one commit
// point, independently of the rollback-only session lock transaction.
const insertProposal = `WITH assistant AS (
  INSERT INTO ai.agent_messages (
    id, session_id, turn_id, role, content, tool_calls, status, duration_ms, time_to_first_token_ms,
    provider, model, stop_reason, provider_response_id, input_tokens, output_tokens, total_tokens,
    cache_read_tokens, cache_write_tokens, reasoning_tokens, cost_usd, cost_source, usage_details,
    context_window, estimated_input_tokens, reserved_output_tokens, available_tokens, context_compaction
  ) VALUES (
    $1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27
  ) RETURNING id, session_id, turn_id
)
INSERT INTO ai.agent_pending_approvals (assistant_id, session_id, turn_id, caller_fingerprint, digest, calls)
SELECT id, session_id, turn_id, $28, $29, $30 FROM assistant`

func nullableJSON(value []byte) *string {
	if len(value) == 0 {
		return nil
	}

	return new(string(value))
}

func (s *Service) saveProposal(
	ctx context.Context, turn messageTurn, assistant messageRecord, calls []pendingCall,
) error {
	if s.pending == nil || len(turn.callerFingerprint) != sha256.Size {
		return errPendingProposal
	}

	m, err := turn.insertInput(assistant)
	if err != nil {
		return err
	}

	// Hash the typed, ordered slice, not PostgreSQL's jsonb text rendering.
	payload, err := json.Marshal(calls)
	if err != nil {
		return fmt.Errorf("encoding pending calls: %w", err)
	}

	digest := sha256.Sum256(payload)

	ctx, cancel := context.WithTimeout(ctx, pendingWriteTimeout)
	defer cancel()

	res, err := s.pending.ExecContext(ctx, insertProposal,
		m.ID, m.SessionID, m.TurnID, m.Role, m.Content, nullableJSON(m.ToolCalls), m.Status,
		m.DurationMs, m.TimeToFirstTokenMs, m.Provider, m.Model, m.StopReason, m.ProviderResponseID,
		m.InputTokens, m.OutputTokens, m.TotalTokens, m.CacheReadTokens, m.CacheWriteTokens,
		m.ReasoningTokens, m.CostUsd, m.CostSource, nullableJSON(m.UsageDetails),
		m.ContextWindow, m.EstimatedInputTokens, m.ReservedOutputTokens, m.AvailableTokens,
		nullableJSON(m.ContextCompaction), turn.callerFingerprint, digest[:], string(payload),
	)
	if err != nil {
		return fmt.Errorf("saving protected approval: %w", err)
	}

	rows, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("checking protected approval: %w", err)
	}

	if rows != 1 {
		return errPendingProposal
	}

	return nil
}

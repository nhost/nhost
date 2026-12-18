package agents

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/nhost/nhost/services/ai/agents/provider"
)

const statusClaimed = "claimed"

// Keep the exact database snapshot for comparison between short transactions.
// A claim must still belong to the batch we checked, even if a lock connection
// was lost while the request was running.
type proposalRow struct {
	assistantID, turnID, caller, digest, calls, state string
}

type approvalBatch struct {
	db        pendingDB
	sessionID string
	assistant messageRecord
	row       proposalRow
	ids       callIDs
	calls     []provider.ToolCall
}

type callOutcome struct {
	Status     string `json:"status"`
	Content    string `json:"content,omitempty"`
	DurationMs *int64 `json:"duration_ms,omitempty"`
}

// Both entry points hold the session advisory lock. Any existing claim is
// therefore from an interrupted request, never permission to dispatch again.
func (s *Service) inspectApproval(
	ctx context.Context, sessionID string, history *conversation,
) (approvalBatch, error) {
	var b approvalBatch
	if !hasPendingApprovals(history.messages) {
		return b, nil
	}

	assistant := history.messages[len(history.messages)-1]

	protected := slices.ContainsFunc(assistant.ToolCalls, isKnowledgeCall)
	if s.pending == nil {
		if protected {
			return approvalBatch{}, errPendingProposal
		}

		return b, nil
	}

	if assistant.cursor == nil {
		return approvalBatch{}, errPendingProposal
	}

	b.db, b.sessionID, b.assistant = s.pending, sessionID, assistant

	var recovered []messageRecord

	err := b.transaction(ctx, func(ctx context.Context, tx *sql.Tx, expired bool) error {
		if b.row.assistantID == "" && !protected {
			return nil
		}

		if b.restore() && !expired && b.row.state == "{}" {
			return nil
		}

		var err error

		recovered, err = b.closeLocked(ctx, tx)

		return err
	})
	if err != nil {
		return approvalBatch{}, err
	}

	if len(recovered) != 0 {
		history.messages = append(history.messages, recovered...)

		var closed approvalBatch

		return closed, nil
	}

	return b, nil
}

// Never hold a row lock across tool execution, SSE or a model request. Take
// locks in pending -> session -> transcript order for every transition.
func (b *approvalBatch) transaction(
	ctx context.Context, change func(context.Context, *sql.Tx, bool) error,
) error {
	ctx, cancel := context.WithTimeout(ctx, pendingWriteTimeout)
	defer cancel()

	tx, err := b.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("starting protected approval: %w", err)
	}

	expired, err := b.lock(ctx, tx)
	if err == nil {
		err = change(ctx, tx, expired)
	}

	if err != nil {
		if rollback := tx.Rollback(); rollback != nil && !errors.Is(rollback, sql.ErrTxDone) {
			return fmt.Errorf("rolling back protected approval: %w: %w", rollback, err)
		}

		return err
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing protected approval: %w", err)
	}

	return nil
}

func (b *approvalBatch) lock(ctx context.Context, tx *sql.Tx) (bool, error) {
	var row proposalRow

	err := tx.QueryRowContext(ctx, `SELECT assistant_id, turn_id, caller_fingerprint, digest, calls, state
FROM ai.agent_pending_approvals WHERE session_id=$1 FOR UPDATE`, b.sessionID).
		Scan(&row.assistantID, &row.turnID, &row.caller, &row.digest, &row.calls, &row.state)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, fmt.Errorf("locking protected approval: %w", err)
	}

	if b.row.assistantID != "" && b.row != row {
		return false, errPendingProposal
	}

	b.row = row
	if row.assistantID == "" && !slices.ContainsFunc(b.assistant.ToolCalls, isKnowledgeCall) {
		return false, nil
	}

	if _, err := tx.ExecContext(
		ctx,
		`SELECT id FROM ai.agent_sessions WHERE id=$1 FOR NO KEY UPDATE`,
		b.sessionID,
	); err != nil {
		return false, fmt.Errorf("locking approval session: %w", err)
	}

	calls, err := json.Marshal(b.assistant.ToolCalls)
	if err != nil {
		return false, fmt.Errorf("encoding approval transcript: %w", err)
	}

	var current, expired bool

	err = tx.QueryRowContext(ctx, `SELECT id=$2 AND role='assistant' AND turn_id IS NOT DISTINCT FROM $3::uuid
  AND tool_calls=$4::jsonb, EXISTS (SELECT FROM ai.agent_pending_approvals
   WHERE session_id=$1 AND expires_at <= clock_timestamp())
FROM ai.agent_messages WHERE session_id=$1 ORDER BY created_at DESC, seq DESC LIMIT 1 FOR UPDATE`,
		b.sessionID, b.assistant.id, b.assistant.cursor.turnID, string(calls)).
		Scan(&current, &expired)
	if err != nil {
		return false, fmt.Errorf("checking approval transcript: %w", err)
	}

	if !current {
		return false, errPendingProposal
	}

	return expired, nil
}

// Restore only an exact ordered match. Keep provider metadata on the original
// provider calls and never use a public ID for transcript pairing.
func (b *approvalBatch) restore() bool {
	var calls []pendingCall
	if b.row.assistantID != b.assistant.id || b.assistant.cursor.turnID == nil ||
		b.row.turnID != *b.assistant.cursor.turnID || json.Unmarshal([]byte(b.row.calls), &calls) != nil ||
		len(calls) != len(b.assistant.ToolCalls) {
		return false
	}

	data, err := json.Marshal(calls)
	if err != nil {
		return false
	}

	digest := sha256.Sum256(data)

	return hmac.Equal([]byte(b.row.digest), digest[:]) && b.bindCalls(calls)
}

func (b *approvalBatch) bindCalls(calls []pendingCall) bool {
	ids := make(callIDs)
	seen := make(map[string]bool)

	live := slices.Clone(b.assistant.ToolCalls)
	for i, call := range calls {
		if call.ProviderID == "" || seen[call.ProviderID] || call.ProviderID != live[i].ID ||
			call.Name != live[i].Name {
			return false
		}

		seen[call.ProviderID] = true
		if !isKnowledgeCall(live[i]) {
			if call.PublicID != call.ProviderID || call.Arguments != live[i].Arguments {
				return false
			}

			continue
		}

		if seen[call.PublicID] || uuid.Validate(call.PublicID) != nil {
			return false
		}

		seen[call.PublicID] = true
		ids[call.ProviderID] = call.PublicID
		live[i].Arguments = call.Arguments
	}

	b.ids, b.calls = ids, live

	return len(ids) != 0
}

// The first update commits before dispatch. Later requests can close a claim
// without an outcome, but cannot distinguish a crash before the effect from one
// after it. Expiry prevents new claims, not recording an in-flight outcome.
func (b *approvalBatch) record(ctx context.Context, id string, outcome callOutcome) error {
	data, err := json.Marshal(outcome)
	if err != nil {
		return fmt.Errorf("encoding approval outcome: %w", err)
	}

	return b.transaction(ctx, func(ctx context.Context, tx *sql.Tx, _ bool) error {
		err := tx.QueryRowContext(ctx, `UPDATE ai.agent_pending_approvals
SET state=state || jsonb_build_object($2::text, $3::jsonb)
WHERE assistant_id=$1 AND CASE WHEN $4 THEN NOT (state ? $2) AND expires_at > clock_timestamp()
  ELSE state->$2->>'status'='claimed' END RETURNING state`,
			b.assistant.id, id, string(data), outcome.Status == statusClaimed).Scan(&b.row.state)
		if errors.Is(err, sql.ErrNoRows) {
			return errPendingProposal
		}

		if err != nil {
			return fmt.Errorf("recording approval outcome: %w", err)
		}

		return nil
	})
}

func (b *approvalBatch) finish(ctx context.Context) ([]messageRecord, error) {
	var results []messageRecord

	err := b.transaction(
		context.WithoutCancel(ctx),
		func(ctx context.Context, tx *sql.Tx, _ bool) error {
			var err error

			results, err = b.closeLocked(ctx, tx)

			return err
		},
	)

	return results, err
}

// Commit all results and removal together. Missing or corrupt private state is
// not evidence that an effect failed. Only a verified unclaimed call is denied.
func (b *approvalBatch) closeLocked(ctx context.Context, tx *sql.Tx) ([]messageRecord, error) {
	var state map[string]callOutcome

	valid := len(b.ids) != 0 && json.Unmarshal([]byte(b.row.state), &state) == nil

	results := make([]messageRecord, len(b.assistant.ToolCalls))
	for i, call := range b.assistant.ToolCalls {
		outcome, found := state[b.ids.public(call.ID, call.Name)]

		msg := outcome.result(call, valid, found).forHistory()
		if err := tx.QueryRowContext(
			ctx,
			`INSERT INTO ai.agent_messages
(id, session_id, turn_id, role, tool_call_id, tool_name, content, status, duration_ms)
VALUES ($1,$2,$3,'tool',$4,$5,$6,$7,$8) RETURNING id`,
			msg.id,
			b.sessionID,
			b.assistant.cursor.turnID,
			msg.ToolCallID,
			msg.ToolName,
			msg.Content,
			msg.status,
			msg.durationMs,
		).Scan(&msg.id); err != nil {
			return nil, fmt.Errorf("pairing approval result: %w", err)
		}

		results[i] = msg
	}

	if b.row.assistantID != "" {
		const remove = `DELETE FROM ai.agent_pending_approvals
WHERE session_id=$1 AND assistant_id=$2 RETURNING assistant_id`

		var removed string
		if err := tx.QueryRowContext(ctx, remove, b.sessionID, b.row.assistantID).
			Scan(&removed); err != nil {
			return nil, fmt.Errorf("removing protected approval: %w", err)
		}
	}

	return results, nil
}

func (o callOutcome) result(call provider.ToolCall, valid, found bool) messageRecord {
	if valid && !found {
		return toolResult(call, "Tool call denied", statusDenied, nil)
	}

	if valid && (o.DurationMs == nil || *o.DurationMs >= 0) {
		switch o.Status {
		case statusCompleted, statusFailed, statusInterrupted, statusDenied, statusSkipped:
			return toolResult(call, o.Content, o.Status, o.DurationMs)
		}
	}

	return toolResult(call, "Tool call interrupted; outcome unknown", statusInterrupted, nil)
}

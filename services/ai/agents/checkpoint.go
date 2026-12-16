package agents

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"log/slog"
	"strings"
	"time"

	"github.com/gqlgo/gqlgenc/clientv2"
	"github.com/nhost/nhost/services/ai/hasura"
)

const (
	replayPageSize    int64 = 512
	archivePageSize   int64 = 64
	checkpointTimeout       = 3 * time.Second
)

// A timestamp alone cannot page through a multi-row insert: all the rows in a
// transaction can share it. The sequence alone is not the transcript order.
type messageCursor struct {
	at     time.Time
	seq    hasura.BigInt
	turnID *string
}

func cursorOf(row *hasura.GetAgentMessages_AiAgentMessages) *messageCursor {
	return &messageCursor{at: row.CreatedAt, seq: row.Seq, turnID: row.TurnID}
}

func (c *messageCursor) beyond(direction hasura.OrderBy) *hasura.AiAgentMessagesBoolExp {
	var (
		edge, later, same hasura.AiAgentMessagesBoolExp
		stamp, equal      hasura.TimestamptzComparisonExp
		seq               hasura.BigintComparisonExp
	)

	equal.Eq = &c.at
	if direction == hasura.OrderByAsc {
		stamp.Gt = &c.at
		seq.Gt = &c.seq
	} else {
		stamp.Lt = &c.at
		seq.Lt = &c.seq
	}

	later.CreatedAt = &stamp
	same.CreatedAt = &equal
	same.Seq = &seq
	edge.Or = []*hasura.AiAgentMessagesBoolExp{&later, &same}

	return &edge
}

func (c *messageCursor) before(other *messageCursor) bool {
	return c.at.Before(other.at) || c.at.Equal(other.at) && c.seq < other.seq
}

type messageArchive struct {
	client    hasuraClient
	sessionID string
	through   *messageCursor
}

// Archive queries stay at or before the checkpoint. Range lookups can
// further restrict the scan to the rows after a known start message.
func (a *messageArchive) scan(
	ctx context.Context,
	direction hasura.OrderBy,
	ids []string,
	after *messageCursor,
) iter.Seq2[messageRecord, error] {
	var where hasura.AiAgentMessagesBoolExp

	where.Not = a.through.beyond(hasura.OrderByAsc)
	if len(ids) > 0 {
		var selected hasura.UUIDComparisonExp

		selected.In = ids
		where.ID = &selected
	}

	return a.pages(ctx, where, direction, after, archivePageSize)
}

func (a *messageArchive) replay(ctx context.Context) iter.Seq2[messageRecord, error] {
	var where hasura.AiAgentMessagesBoolExp
	return a.pages(ctx, where, hasura.OrderByAsc, a.through, replayPageSize)
}

// The session predicate is mandatory on every page, even exact-ID lookups.
func (a *messageArchive) pages(
	ctx context.Context,
	filter hasura.AiAgentMessagesBoolExp,
	direction hasura.OrderBy,
	after *messageCursor,
	limit int64,
) iter.Seq2[messageRecord, error] {
	return func(yield func(messageRecord, error) bool) {
		var (
			empty   messageRecord
			session hasura.UUIDComparisonExp
		)

		session.Eq = &a.sessionID
		where := filter

		where.SessionID = &session
		if after != nil {
			where.And = []*hasura.AiAgentMessagesBoolExp{after.beyond(direction)}
		}

		for {
			page, err := a.client.GetAgentMessages(ctx, where, &limit, direction)
			if err != nil {
				yield(empty, fmt.Errorf("load message page: %w", err))
				return
			}

			rows := page.AiAgentMessages

			records, err := convertHasuraMessages(rows)
			if err != nil {
				yield(empty, err)
				return
			}

			for _, record := range records {
				if !yield(record, nil) {
					return
				}
			}

			if int64(len(rows)) < limit {
				return
			}
			// Advance over usage-only rows too, even if a whole page was skipped.
			where.And = []*hasura.AiAgentMessagesBoolExp{
				cursorOf(rows[len(rows)-1]).beyond(direction),
			}
		}
	}
}

func checkpointHash(agent *hasura.GetAgent_AiAgent) string {
	// A new compiler format must not reinterpret old excerpts.
	key := strings.Join(
		[]string{
			"vcc:1",
			agent.Provider,
			agent.Model,
			agent.Instructions,
			string(agent.ContextConfig),
			string(agent.ToolsConfig),
		},
		"\x00",
	)

	return fmt.Sprintf("%x", sha256.Sum256([]byte(key)))
}

func (s *Service) loadMessages(
	ctx context.Context,
	logger *slog.Logger,
	sessionID string,
	agent *hasura.GetAgent_AiAgent,
) (conversation, error) {
	var history conversation

	budget, err := newBudget(agent.ContextConfig)
	if err != nil {
		logger.WarnContext(ctx, "invalid agent context configuration",
			slog.String("agent_id", agent.ID), slog.String("session_id", sessionID),
			slog.Any("error", err),
		)

		return conversation{}, err
	}

	history.budget = budget

	source := &messageArchive{sessionID: sessionID, client: s.hasura, through: nil}
	if budget.baseLimit > 0 {
		source.loadCheckpoint(ctx, logger, checkpointHash(agent), &history)

		if source.through != nil {
			history.archive = source
		}
	}

	for record, err := range source.replay(ctx) {
		if err != nil {
			return conversation{}, err
		}

		history.messages = append(history.messages, record)
		history.lastTurnID = record.cursor.turnID
	}

	return history, nil
}

func (a *messageArchive) loadCheckpoint(
	ctx context.Context,
	logger *slog.Logger,
	hash string,
	history *conversation,
) {
	ctx, cancel := context.WithTimeout(ctx, checkpointTimeout)
	defer cancel()

	response, err := a.client.GetContextCheckpoint(ctx, a.sessionID)
	if err != nil {
		logHistoryFailure(
			ctx,
			logger,
			a.sessionID,
			"cannot load context checkpoint; replaying transcript",
			err,
		)

		return
	}

	if response.AiAgentSession == nil {
		return
	}

	// Retain the revision on a cache miss too: even the first save can race an edit.
	history.revision = &response.AiAgentSession.ContextRevision

	cp := response.AiAgentContextCheckpoint
	if cp == nil || cp.ContextRevision != *history.revision || cp.PolicyHash != hash ||
		cp.ThroughID == "" {
		return
	}

	var lines []string
	if err := json.Unmarshal(cp.Summary, &lines); err != nil {
		logHistoryFailure(
			ctx,
			logger,
			a.sessionID,
			"cannot decode context checkpoint; replaying transcript",
			err,
		)

		return
	}

	history.view.lines = lines
	a.through = &messageCursor{at: cp.ThroughAt, seq: cp.ThroughSeq, turnID: nil}
}

func (s *Service) saveCheckpoint(
	ctx context.Context,
	turn messageTurn,
	history conversation,
) error {
	if history.view.cut == 0 || history.revision == nil {
		return nil
	}

	// A cut always precedes a retained user turn, never an in-flight tool group.
	last := history.messages[history.view.cut-1]
	if last.cursor == nil || len(history.view.lines) == 0 {
		return nil
	}

	summary, err := json.Marshal(history.view.lines)
	if err != nil {
		return fmt.Errorf("encode context checkpoint: %w", err)
	}

	input := hasura.AiAgentContextCheckpointsInsertInput{
		SessionID:       &turn.sessionID,
		ContextRevision: history.revision,
		ThroughID:       &last.id,
		ThroughAt:       &last.cursor.at,
		ThroughSeq:      &last.cursor.seq,
		PolicyHash:      new(checkpointHash(turn.agent)),
		Summary:         summary,
		UpdatedAt:       nil,
	}

	ctx, cancel := context.WithTimeout(ctx, checkpointTimeout)
	defer cancel()

	if _, err := s.hasura.SaveContextCheckpoint(ctx, input); err != nil {
		return fmt.Errorf("save context checkpoint: %w", err)
	}

	return nil
}

// gqlgenc errors can contain the entire response, including private excerpts
// and tool state. Report the failure category, never the response body.
func logHistoryFailure(
	ctx context.Context,
	logger *slog.Logger,
	sessionID, operation string,
	err error,
) {
	logger.WarnContext(
		ctx,
		operation,
		slog.String("session_id", sessionID),
		slog.String("error", historyFailure(err)),
	)
}

func historyFailure(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded.Error()
	case errors.Is(err, context.Canceled):
		return context.Canceled.Error()
	}

	if response, ok := errors.AsType[*clientv2.ErrorResponse](err); ok {
		if response.NetworkError != nil {
			return fmt.Sprintf("Hasura HTTP %d", response.NetworkError.Code)
		}

		if response.GqlErrors != nil && len(*response.GqlErrors) > 0 &&
			(*response.GqlErrors)[0] != nil {
			if code, ok := (*response.GqlErrors)[0].Extensions["code"].(string); ok {
				return "Hasura GraphQL: " + code
			}
		}

		return "Hasura GraphQL error"
	}

	for errors.Unwrap(err) != nil {
		err = errors.Unwrap(err)
	}

	return fmt.Sprintf("%T", err)
}

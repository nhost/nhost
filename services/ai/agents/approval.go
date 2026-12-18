package agents

import (
	"context"
	"crypto/hmac"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/nhost/nhost/services/ai/agents/provider"
	"github.com/nhost/nhost/services/ai/agents/tool"
	"github.com/nhost/nhost/services/ai/hasura"
)

var (
	errMissingDecision = errors.New("missing decision for tool call")
	errUnknownDecision = errors.New("decision references unknown tool call")
)

type approveToolsRequest struct {
	Decisions []toolDecision `json:"decisions"`
}

type toolDecision struct {
	ToolCallID      string `json:"tool_call_id"`
	Approved        bool   `json:"approved"`
	missingApproval bool
}

func (d *toolDecision) UnmarshalJSON(data []byte) error {
	var input struct {
		ToolCallID string `json:"tool_call_id"`
		Approved   *bool  `json:"approved"`
	}
	if err := json.Unmarshal(data, &input); err != nil {
		return fmt.Errorf("decoding approval decision: %w", err)
	}

	d.ToolCallID = input.ToolCallID
	d.missingApproval = input.Approved == nil
	d.Approved = !d.missingApproval && *input.Approved

	return nil
}

// HandleApproveTools handles the tool approval endpoint.
func (s *Service) HandleApproveTools(c *gin.Context) {
	logger := slog.Default().With("component", "agents.approval")

	sessionID, req, ok := parseApprovalRequest(c)
	if !ok {
		return
	}

	if err := s.authorizeRequest(c, sessionID); err != nil {
		handleAuthError(c, logger, err)
		return
	}

	release, locked := s.acquireSessionLockOrRespond(c, logger, sessionID)
	if !locked {
		return
	}
	defer release()

	agent, err := s.loadSessionAgent(c.Request.Context(), sessionID)
	if err != nil {
		handleLoadError(c, logger, err)
		return
	}

	history, batch, err := s.loadPendingApprovals(c, logger, sessionID, agent, req.Decisions)
	if err != nil {
		return
	}

	if batch.ids != nil && !s.confirmApproval(c, logger, &batch, req.Decisions) {
		return
	}

	p, ok := s.providerForAgent(c, logger, agent)
	if !ok {
		return
	}

	registry, mcpMgr := s.buildToolRegistry(c.Request.Context(), agent, logger, c.Request.Header)
	if mcpMgr != nil {
		defer mcpMgr.Close()
	}

	turn := newTurn(sessionID, agent, history.lastTurnID)
	if batch.ids != nil {
		s.resumeProtected(c, logger, p, registry, history, &batch, req.Decisions, turn)
		return
	}

	setSSEHeaders(c)
	s.resumeAfterApproval(
		c,
		logger,
		NewSSEWriter(c.Writer),
		p,
		registry,
		history,
		history.messages[len(history.messages)-1].ToolCalls,
		req.Decisions,
		turn,
	)
}

func parseApprovalRequest(c *gin.Context) (string, approveToolsRequest, bool) {
	sessionID := c.Param("sessionID")
	if sessionID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "session ID is required"})
		return "", approveToolsRequest{Decisions: nil}, false
	}

	var req approveToolsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return "", approveToolsRequest{Decisions: nil}, false
	}

	if len(req.Decisions) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "decisions are required"})
		return "", approveToolsRequest{Decisions: nil}, false
	}

	return sessionID, req, true
}

func (s *Service) loadPendingApprovals(
	c *gin.Context,
	logger *slog.Logger,
	sessionID string,
	agent *hasura.GetAgent_AiAgent,
	decisions []toolDecision,
) (conversation, approvalBatch, error) {
	history, err := s.loadMessages(c.Request.Context(), logger, sessionID, agent)
	if errors.Is(err, errContextConfig) {
		c.JSON(http.StatusBadRequest, gin.H{"error": errContextConfig.Error()})
		return conversation{}, approvalBatch{}, err
	}

	if err != nil {
		logger.ErrorContext(
			c.Request.Context(), "failed to load messages",
			slog.String("error", historyFailure(err)),
		)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load messages"})

		return conversation{}, approvalBatch{}, err
	}

	if !hasPendingApprovals(history.messages) {
		logger.WarnContext(c.Request.Context(), "no pending tool approvals")
		c.JSON(http.StatusBadRequest, gin.H{"error": "no pending tool approvals"})

		return conversation{}, approvalBatch{}, errMissingDecision
	}

	batch, err := s.inspectApproval(c.Request.Context(), sessionID, &history)
	if err != nil || !hasPendingApprovals(history.messages) {
		if err == nil {
			err = errPendingProposal
		}

		approvalError(c, logger, err)

		return conversation{}, approvalBatch{}, err
	}

	if batch.ids != nil {
		if !batch.validDecisions(decisions) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid tool decisions"})
			return conversation{}, approvalBatch{}, errMissingDecision
		}

		return history, batch, nil
	}

	pendingCalls := history.messages[len(history.messages)-1].ToolCalls
	if err := validateDecisions(pendingCalls, decisions); err != nil {
		logger.WarnContext(
			c.Request.Context(), "invalid tool decisions",
			slog.String("error", err.Error()),
		)
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})

		return conversation{}, approvalBatch{}, err
	}

	return history, batch, nil
}

func (s *Service) resumeAfterApproval(
	c *gin.Context,
	logger *slog.Logger,
	writer EventWriter,
	p provider.Provider,
	registry *tool.Registry,
	history conversation,
	pendingCalls []provider.ToolCall,
	decisions []toolDecision,
	turn messageTurn,
) {
	turn.callerFingerprint = s.callerFingerprint(c.Request.Header)
	history.registerRecall(c.Request.Context(), registry, logger)

	decisionMap := make(map[string]bool, len(decisions))
	for _, d := range decisions {
		decisionMap[d.ToolCallID] = d.Approved
	}

	toolResults := processDecisions(
		c, pendingCalls, nil, decisionMap, registry, writer, logger,
	)

	history.messages = append(history.messages, toolResults...)
	s.runAndPersist(
		c.Request.Context(),
		logger,
		writer,
		p,
		registry,
		history,
		turn,
		toolResults,
	)
}

func processDecisions(
	c *gin.Context,
	pendingCalls []provider.ToolCall,
	ids callIDs,
	decisionMap map[string]bool,
	registry *tool.Registry,
	writer EventWriter,
	logger *slog.Logger,
) []messageRecord {
	results := make([]messageRecord, 0, len(pendingCalls))

	ctx := c.Request.Context()
	for _, tc := range pendingCalls {
		var msg messageRecord
		if decisionMap[ids.public(tc.ID, tc.Name)] {
			msg = executeTool(ctx, tc, registry, logger)
		} else {
			msg = toolResult(tc, "Tool call denied by user", statusDenied, nil)
		}

		results = append(results, msg)
		if err := writeToolResultSSE(writer, msg, ids); err != nil {
			logger.ErrorContext(
				ctx,
				"failed to write approval result",
				slog.String("error", messageFailure(err, results)),
			)
		}
	}

	return results
}

func validateDecisions(
	pendingCalls []provider.ToolCall,
	decisions []toolDecision,
) error {
	pendingIDs := make(map[string]bool, len(pendingCalls))
	for _, tc := range pendingCalls {
		pendingIDs[tc.ID] = true
	}

	decisionIDs := make(map[string]bool, len(decisions))
	for _, d := range decisions {
		if !pendingIDs[d.ToolCallID] {
			return fmt.Errorf("%w: %s", errUnknownDecision, d.ToolCallID)
		}

		decisionIDs[d.ToolCallID] = true
	}

	for _, tc := range pendingCalls {
		if !decisionIDs[tc.ID] {
			return fmt.Errorf("%w: %s", errMissingDecision, tc.ID)
		}
	}

	return nil
}

func approvalError(c *gin.Context, logger *slog.Logger, err error) {
	if errors.Is(err, errPendingProposal) {
		c.JSON(http.StatusConflict, gin.H{"error": "protected approval required"})
		return
	}

	logger.ErrorContext(
		c.Request.Context(),
		"protected approval failed",
		slog.String("error", historyFailure(err)),
	)
	c.JSON(http.StatusInternalServerError, gin.H{"error": "protected approval failed"})
}

func (s *Service) confirmApproval(
	c *gin.Context, logger *slog.Logger, batch *approvalBatch, decisions []toolDecision,
) bool {
	if !slices.ContainsFunc(decisions, func(d toolDecision) bool { return d.Approved }) {
		batch.cancel(c, logger)
		return false
	}

	if !hmac.Equal(s.callerFingerprint(c.Request.Header), []byte(batch.row.caller)) {
		handleAuthError(c, logger, errForbidden)
		return false
	}

	return true
}

func (b *approvalBatch) validDecisions(decisions []toolDecision) bool {
	remaining := make(map[string]bool, len(b.calls))
	for _, call := range b.calls {
		remaining[b.ids.public(call.ID, call.Name)] = true
	}

	for _, d := range decisions {
		if d.missingApproval || !remaining[d.ToolCallID] {
			return false
		}

		delete(remaining, d.ToolCallID)
	}

	return len(remaining) == 0
}

// A caller who can still access the session may cancel after a token refresh.
// Don't resume the model or send private arguments to a different caller.
func (b *approvalBatch) cancel(c *gin.Context, logger *slog.Logger) {
	ctx := c.Request.Context()

	results, err := b.finish(ctx)
	if err != nil {
		approvalError(c, logger, err)
		return
	}

	writer := NewSSEWriter(c.Writer)
	setSSEHeaders(c)

	if b.sendResults(ctx, writer, logger, results) {
		writeTerminalEvent(ctx, logger, writer, "done", "")
	}
}

func (b *approvalBatch) sendResults(
	ctx context.Context, writer EventWriter, logger *slog.Logger, results []messageRecord,
) bool {
	for _, result := range results {
		if err := writeToolResultSSE(writer, result, b.ids); err != nil {
			logger.ErrorContext(
				ctx,
				"sending approval result",
				slog.String("error", historyFailure(err)),
			)

			return false
		}
	}

	return true
}

func (s *Service) resumeProtected(
	c *gin.Context, logger *slog.Logger, p provider.Provider, registry *tool.Registry,
	history conversation, batch *approvalBatch, decisions []toolDecision, turn messageTurn,
) {
	ctx := c.Request.Context()

	turn.callerFingerprint = s.callerFingerprint(c.Request.Header)

	// Registry construction can involve network calls. Recheck session visibility
	// immediately before dispatch and preflight the entire approved subset.
	if err := s.authorizeRequest(c, turn.sessionID); err != nil {
		handleAuthError(c, logger, err)
		return
	}

	history.registerRecall(ctx, registry, logger)

	approved := make(map[string]bool, len(decisions))
	for _, d := range decisions {
		approved[d.ToolCallID] = d.Approved
	}

	for i, call := range batch.calls {
		if !approved[batch.ids.public(call.ID, call.Name)] {
			batch.calls[i] = batch.assistant.ToolCalls[i]
			continue
		}

		if _, err := registry.Get(call.Name); err != nil {
			handleAuthError(c, logger, errForbidden)
			return
		}
	}

	results, err := batch.dispatch(ctx, approved, registry, logger)
	if err != nil {
		approvalError(c, logger, err)
		return
	}

	setSSEHeaders(c)

	writer := NewSSEWriter(c.Writer)
	if !batch.sendResults(ctx, writer, logger, results) || ctx.Err() != nil {
		return
	}

	// Only this request needs live calls and results. The durable projection
	// already committed; never enqueue these results again in runAndPersist.
	history.messages[len(history.messages)-1].ToolCalls = batch.calls
	history.messages = append(history.messages, results...)
	s.runAndPersist(ctx, logger, writer, p, registry, history, turn, nil)
}

func (b *approvalBatch) dispatch(
	ctx context.Context, approved map[string]bool, registry *tool.Registry, logger *slog.Logger,
) ([]messageRecord, error) {
	const executionTimeout = time.Minute

	var dispatchErr error

	live := make(map[string]string)
	for _, call := range b.calls {
		id := b.ids.public(call.ID, call.Name)
		if !approved[id] {
			continue
		}

		claim := callOutcome{Status: statusClaimed, Content: "", DurationMs: nil}
		if dispatchErr = b.record(ctx, id, claim); dispatchErr != nil || ctx.Err() != nil {
			break
		}

		callCtx, cancel := context.WithTimeout(ctx, executionTimeout)
		result := executeTool(callCtx, call, registry, logger)

		cancel()

		live[call.ID] = result.Content

		outcome := callOutcome{
			Status:     result.status,
			Content:    result.forHistory().Content,
			DurationMs: result.durationMs,
		}
		if dispatchErr = b.record(
			context.WithoutCancel(ctx),
			id,
			outcome,
		); dispatchErr != nil ||
			ctx.Err() != nil {
			break
		}
	}

	results, err := b.finish(ctx)
	if err != nil {
		return nil, err
	}

	if dispatchErr != nil {
		return nil, dispatchErr
	}

	if ctx.Err() != nil {
		return nil, fmt.Errorf("approval interrupted: %w", ctx.Err())
	}

	for i, result := range results {
		if content, ok := live[result.ToolCallID]; ok {
			results[i].Content = content
		}
	}

	return results, nil
}

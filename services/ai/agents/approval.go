package agents

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"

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
	ToolCallID string `json:"tool_call_id"`
	Approved   bool   `json:"approved"`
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

	history, pendingCalls, err := s.loadPendingApprovals(c, logger, sessionID, agent, req.Decisions)
	if err != nil {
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

	setSSEHeaders(c)

	writer := NewSSEWriter(c.Writer)

	s.resumeAfterApproval(
		c,
		logger,
		writer,
		p,
		registry,
		history,
		pendingCalls,
		req.Decisions,
		newTurn(sessionID, agent, history.lastTurnID),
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
) (conversation, []provider.ToolCall, error) {
	history, err := s.loadMessages(c.Request.Context(), logger, sessionID, agent)
	if errors.Is(err, errContextConfig) {
		c.JSON(http.StatusBadRequest, gin.H{"error": errContextConfig.Error()})
		return conversation{}, nil, err
	}

	if err != nil {
		logger.ErrorContext(
			c.Request.Context(), "failed to load messages",
			slog.String("error", historyFailure(err)),
		)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load messages"})

		return conversation{}, nil, err
	}

	if !hasPendingApprovals(history.messages) {
		logger.WarnContext(c.Request.Context(), "no pending tool approvals")
		c.JSON(http.StatusBadRequest, gin.H{"error": "no pending tool approvals"})

		return conversation{}, nil, errMissingDecision
	}

	pendingCalls := history.messages[len(history.messages)-1].ToolCalls

	// Only the private proposal can authorize these calls. Never accept
	// transcript IDs or dispatch the inert argument placeholders.
	if slices.ContainsFunc(pendingCalls, isKnowledgeCall) {
		c.JSON(http.StatusConflict, gin.H{"error": "protected approval required"})
		return conversation{}, nil, errMissingDecision
	}

	if err := validateDecisions(pendingCalls, decisions); err != nil {
		logger.WarnContext(
			c.Request.Context(), "invalid tool decisions",
			slog.String("error", err.Error()),
		)
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})

		return conversation{}, nil, err
	}

	return history, pendingCalls, nil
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

package agents

import (
	"context"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/nhost/nhost/services/ai/agents/provider"
	"github.com/nhost/nhost/services/ai/agents/tool"
	"github.com/nhost/nhost/services/ai/hasura"
)

var (
	errSessionNotFound = errors.New("session not found")
	errAgentNotFound   = errors.New("agent not found")
	errInvalidSSEEvent = errors.New("invalid SSE event name")
)

// SSEWriter implements EventWriter for SSE responses.
type SSEWriter struct {
	writer  gin.ResponseWriter
	flusher http.Flusher
}

// NewSSEWriter creates a new SSE writer.
func NewSSEWriter(w gin.ResponseWriter) *SSEWriter {
	flusher, _ := w.(http.Flusher)

	return &SSEWriter{
		writer:  w,
		flusher: flusher,
	}
}

// WriteEvent writes an SSE event. Newlines in data are escaped per the SSE
// spec: each line becomes its own "data:" field. The event name must not
// contain CR or LF, otherwise a caller could inject extra SSE frames.
func (s *SSEWriter) WriteEvent(event, data string) error {
	if strings.ContainsAny(event, "\r\n") {
		return fmt.Errorf("%w: %q", errInvalidSSEEvent, event)
	}

	data = strings.ReplaceAll(data, "\r\n", "\n")
	data = strings.ReplaceAll(data, "\r", "\n")
	data = strings.ReplaceAll(data, "\n", "\ndata: ")

	if _, err := fmt.Fprintf(s.writer, "event: %s\ndata: %s\n\n", event, data); err != nil {
		return fmt.Errorf("failed to write SSE event %s: %w", event, err)
	}

	return nil
}

// Flush flushes the response writer.
func (s *SSEWriter) Flush() {
	if s.flusher != nil {
		s.flusher.Flush()
	}
}

type sendMessageRequest struct {
	Message string `json:"message"`
}

// HandleStreamMessage handles the SSE streaming endpoint.
func (s *Service) HandleStreamMessage(c *gin.Context) {
	logger := slog.Default().With("component", "agents.sse")

	sessionID, message, ok := parseStreamRequest(c)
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

	p, ok := s.providerForAgent(c, logger, agent)
	if !ok {
		return
	}

	history, err := s.loadMessages(c.Request.Context(), logger, sessionID, agent)
	if errors.Is(err, errContextConfig) {
		c.JSON(http.StatusBadRequest, gin.H{"error": errContextConfig.Error()})
		return
	}

	if err != nil {
		logger.ErrorContext(
			c.Request.Context(), "failed to load messages",
			slog.String("session_id", sessionID), slog.String("error", historyFailure(err)),
		)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load messages"})

		return
	}

	if !s.readyForMessage(c, logger, sessionID, &history) {
		return
	}

	var userMsg messageRecord

	userMsg.id = uuid.NewString()
	userMsg.Role = provider.RoleUser
	userMsg.Content = message
	history.messages = append(history.messages, userMsg)
	turn := newTurn(sessionID, agent, nil)

	if !s.persistUserMessageOrRespond(c, logger, turn, userMsg) {
		return
	}

	setSSEHeaders(c)

	s.streamAndPersist(c, logger, p, history, turn)
}

func (s *Service) readyForMessage(
	c *gin.Context, logger *slog.Logger, sessionID string, history *conversation,
) bool {
	if _, err := s.inspectApproval(c.Request.Context(), sessionID, history); err != nil {
		approvalError(c, logger, err)
		return false
	}

	if hasPendingApprovals(history.messages) {
		c.JSON(http.StatusConflict, gin.H{"error": "session has pending tool approvals"})
		return false
	}

	return true
}

// persistUserMessageOrRespond persists the user's message before the agent loop
// starts, so it is always visible in history even if the provider stream errors
// or the client disconnects mid-turn. On failure, writes a JSON error response
// and returns false.
func (s *Service) persistUserMessageOrRespond(
	c *gin.Context,
	logger *slog.Logger,
	turn messageTurn,
	userMsg messageRecord,
) bool {
	err := s.persistMessages(c.Request.Context(), turn, []messageRecord{userMsg})
	if err != nil {
		logger.ErrorContext(
			c.Request.Context(), "failed to persist user message",
			slog.String("session_id", turn.sessionID), slog.String("error", err.Error()),
		)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to persist message"})

		return false
	}

	return true
}

// providerForAgent validates the agent's model and resolves its configured
// provider. On failure it writes the response and returns false.
func (s *Service) providerForAgent( //nolint:ireturn,nolintlint
	c *gin.Context,
	logger *slog.Logger,
	agent *hasura.GetAgent_AiAgent,
) (provider.Provider, bool) {
	if err := provider.ValidateModel(agent.Model); err != nil {
		logger.ErrorContext(
			c.Request.Context(), "invalid agent model",
			slog.String("agent_id", agent.ID),
			slog.String("model", agent.Model),
			slog.String("error", err.Error()),
		)
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid agent model"})

		return nil, false
	}

	p, ok := s.providers[agent.Provider]
	if !ok {
		logger.ErrorContext(
			c.Request.Context(), "provider not configured",
			slog.String("provider", agent.Provider),
		)
		c.JSON(http.StatusBadRequest, gin.H{"error": "provider not available"})

		return nil, false
	}

	return p, true
}

func parseStreamRequest(c *gin.Context) (string, string, bool) {
	sid := c.Param("sessionID")
	if sid == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "session ID is required"})
		return "", "", false
	}

	var req sendMessageRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return "", "", false
	}

	if req.Message == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "message is required"})
		return "", "", false
	}

	return sid, req.Message, true
}

func (s *Service) loadSessionAgent(
	ctx context.Context,
	sessionID string,
) (*hasura.GetAgent_AiAgent, error) {
	sessionResp, err := s.hasura.GetAgentSession(ctx, sessionID)
	if err != nil {
		return nil, fmt.Errorf("failed to load session: %w", err)
	}

	if sessionResp.AiAgentSession == nil {
		return nil, errSessionNotFound
	}

	agentResp, err := s.hasura.GetAgent(ctx, sessionResp.AiAgentSession.AgentID)
	if err != nil {
		return nil, fmt.Errorf("failed to load agent: %w", err)
	}

	if agentResp.AiAgent == nil {
		return nil, errAgentNotFound
	}

	return agentResp.AiAgent, nil
}

type conversation struct {
	pins       func(context.Context) []string
	revision   *hasura.BigInt
	archive    *messageArchive
	view       contextView
	recall     *sessionRecall
	messages   []messageRecord
	budget     contextBudget
	lastTurnID *string
}

func convertHasuraMessages(
	msgs []*hasura.GetAgentMessages_AiAgentMessages,
) ([]messageRecord, error) {
	messages := make([]messageRecord, 0, len(msgs))

	for _, m := range msgs {
		msg := provider.Message{
			Role:       m.Role,
			Content:    m.Content,
			ToolCalls:  nil,
			ToolCallID: "",
			ToolName:   "",
		}

		if len(m.ToolCalls) > 0 {
			if err := json.Unmarshal(m.ToolCalls, &msg.ToolCalls); err != nil {
				return nil, fmt.Errorf("failed to unmarshal tool calls: %w", err)
			}
		}

		// Usage-only rows have no replayable content. Hasura can encode absent calls as null.
		if msg.Role == provider.RoleAssistant && msg.Content == "" && len(msg.ToolCalls) == 0 {
			continue
		}

		if m.ToolCallID != nil {
			msg.ToolCallID = *m.ToolCallID
		}

		if m.ToolName != nil {
			msg.ToolName = *m.ToolName
		}

		var record messageRecord

		record.id, record.Message = m.ID, msg

		record.cursor = cursorOf(m)
		if m.Status != nil {
			record.status = *m.Status
		}

		messages = append(messages, record.forHistory())
	}

	return messages, nil
}

// Bind to the current request, including when a different caller resumes an
// approval. Recall is session-scoped; pins instead follow caller permissions.
func (s *Service) bindContext(
	c *gin.Context, history *conversation, registry *tool.Registry, logger *slog.Logger,
) {
	if s.tools.Knowledge != nil {
		history.pins = s.tools.Knowledge.PinnedMemories(c.Request.Header)
	}

	history.registerRecall(c.Request.Context(), registry, logger)
}

func (s *Service) streamAndPersist(
	c *gin.Context,
	logger *slog.Logger,
	p provider.Provider,
	history conversation,
	turn messageTurn,
) {
	registry, mcpMgr := s.buildToolRegistry(c.Request.Context(), turn, logger, c.Request.Header)
	if mcpMgr != nil {
		defer mcpMgr.Close()
	}

	turn.callerFingerprint = s.callerFingerprint(c.Request.Header)
	s.bindContext(c, &history, registry, logger)
	s.runAndPersist(
		c.Request.Context(),
		logger,
		NewSSEWriter(c.Writer),
		p,
		registry,
		history,
		turn,
		nil,
	)
}

// Persist any approval results before the resumed loop's output, even on a
// stream failure. A disconnect must not cause completed tools to run again.
func (s *Service) runAndPersist(
	ctx context.Context,
	logger *slog.Logger,
	writer EventWriter,
	p provider.Provider,
	registry *tool.Registry,
	history conversation,
	turn messageTurn,
	approved []messageRecord,
) {
	persistCtx := context.WithoutCancel(ctx)

	a := turn.agent
	result, loopErr := history.run(ctx, p, a.Model, a.Instructions, registry, writer, logger)

	toPersist := slices.Concat(approved, result.Messages)

	clientCanceled := errors.Is(loopErr, context.Canceled) && errors.Is(ctx.Err(), context.Canceled)
	if clientCanceled {
		logger.InfoContext(ctx, "agent loop canceled by client")
	} else if loopErr != nil {
		logger.ErrorContext(
			ctx,
			"agent loop error",
			slog.String("error", messageFailure(loopErr, toPersist)),
		)
	}

	if err := s.persistLoop(persistCtx, turn, toPersist, result); err != nil {
		logger.ErrorContext(
			persistCtx,
			"failed to persist messages",
			slog.String("error", messageFailure(err, toPersist)),
		)

		writeTerminalEvent(persistCtx, logger, writer, "error", "failed to persist messages")

		return
	}

	if clientCanceled {
		return
	}

	if loopErr != nil {
		reason := "internal error"
		if errors.Is(loopErr, errContextLimit) {
			reason = errContextLimit.Error()
		}

		writeTerminalEvent(ctx, logger, writer, "error", reason)

		return
	}

	if err := s.saveCheckpoint(persistCtx, turn, history); err != nil {
		logHistoryFailure(persistCtx, logger, turn.sessionID, "checkpoint save failed", err)
	}

	if result.PendingCalls != nil {
		s.sendApprovalRequired(persistCtx, writer, registry, result, logger)
		return
	}

	writeTerminalEvent(ctx, logger, writer, "done", "")
}

// Transport and persistence errors can quote the request they failed to send.
func messageFailure(err error, messages []messageRecord) string {
	for _, msg := range messages {
		if isKnowledgeMessage(msg.Message) {
			return historyFailure(err)
		}
	}

	return err.Error()
}

func writeTerminalEvent(
	ctx context.Context,
	logger *slog.Logger,
	writer EventWriter,
	event, data string,
) {
	if err := writeEventAndFlush(writer, event, data); err != nil {
		logger.ErrorContext(ctx, "failed to send terminal event", slog.Any("error", err))
	}
}

func (s *Service) sendApprovalRequired(
	ctx context.Context,
	writer EventWriter,
	registry *tool.Registry,
	result LoopResult,
	logger *slog.Logger,
) {
	type toolCallInfo struct {
		ID               string `json:"id"`
		Name             string `json:"name"`
		Arguments        string `json:"arguments"`
		RequiresApproval bool   `json:"requires_approval"`
	}

	pendingCalls := result.PendingCalls
	calls := make([]toolCallInfo, 0, len(pendingCalls))

	for _, tc := range pendingCalls {
		calls = append(calls, toolCallInfo{
			ID:               result.publicIDs.public(tc.ID, tc.Name),
			Name:             tc.Name,
			Arguments:        tc.Arguments,
			RequiresApproval: registry.RequiresApproval(tc.Name),
		})
	}

	payload, err := json.Marshal(map[string]any{"tool_calls": calls})
	if err != nil {
		logger.ErrorContext(
			ctx, "failed to marshal approval payload",
			slog.String("error", err.Error()),
		)

		writeTerminalEvent(ctx, logger, writer, "error", "internal error")

		return
	}

	if err := writeEventAndFlush(writer, "tool_approval_required", string(payload)); err != nil {
		detail := err.Error()
		if slices.ContainsFunc(pendingCalls, isKnowledgeCall) {
			detail = historyFailure(err)
		}

		logger.ErrorContext(ctx, "failed to send terminal event", slog.String("error", detail))
	}
}

func setSSEHeaders(c *gin.Context) {
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
}

func (s *Service) buildToolRegistry(
	ctx context.Context,
	turn messageTurn,
	logger *slog.Logger,
	headers http.Header,
) (*tool.Registry, *tool.MCPManager) {
	registry := tool.NewRegistry()
	agent := turn.agent

	var config map[string]any
	if len(agent.ToolsConfig) != 0 &&
		(jsonv2.Unmarshal(agent.ToolsConfig, &config) != nil || config == nil) {
		logger.WarnContext(ctx, "failed to parse tools config")
		return registry, nil
	}

	queries, mutations, valid := graphqlApprovals(config)
	if !valid {
		logger.WarnContext(ctx, "invalid GraphQL approval configuration")
	} else {
		s.registerKnowledge(ctx, logger, registry, headers, turn.sessionID, queries, mutations)

		if _, ok := config["graphql"]; ok {
			s.registerGraphQL(ctx, logger, registry, headers, queries, mutations)
		}
	}

	if len(config) == 0 {
		return registry, nil
	}

	s.registerWebSearch(ctx, logger, registry, config)
	registerWebFetch(ctx, logger, registry, config)

	return registry, s.connectMCPServers(ctx, config, registry, logger)
}

// A missing setting means no pause. Never interpret malformed settings as
// permission to execute either the general GraphQL tools or the built-ins.
func graphqlApprovals(config map[string]any) (bool, bool, bool) {
	raw, exists := config["graphql"]
	if !exists {
		return false, false, true
	}

	settings, ok := raw.(map[string]any)
	if !ok {
		return false, false, false
	}

	var queries, mutations bool
	for key, value := range settings {
		flag, ok := value.(bool)
		if !ok {
			return false, false, false
		}

		switch key {
		case "require_approval_queries":
			queries = flag
		case "require_approval_mutations":
			mutations = flag
		default:
			return false, false, false
		}
	}

	return queries, mutations, true
}

func (s *Service) registerKnowledge(
	ctx context.Context, logger *slog.Logger, registry *tool.Registry,
	headers http.Header, sessionID string, queries, mutations bool,
) {
	if s.tools.Knowledge == nil {
		return
	}

	ops, err := s.tools.Knowledge.Operations(ctx, headers, sessionID)
	if err != nil {
		logger.WarnContext(ctx, "Knowledge discovery unavailable")
		return
	}

	for _, t := range tool.NewKnowledge(ops) {
		registerOrLog(ctx, logger, registry, t)

		name := t.Definition().Name

		read := name == tool.KnowledgeSearch || name == tool.KnowledgeRead
		if read && queries || !read && mutations {
			registry.SetRequiresApproval(name)
		}
	}
}

// registerOrLog registers a tool, logging at warn level on duplicate names.
// Builtins are registered into an empty registry with unique names, so this
// only fires if the registry is reused or invariants drift.
func registerOrLog(
	ctx context.Context,
	logger *slog.Logger,
	registry *tool.Registry,
	t tool.Tool,
) {
	if err := registry.Register(t); err != nil {
		logger.WarnContext(
			ctx, "failed to register tool",
			slog.String("tool", t.Definition().Name),
			slog.String("error", err.Error()),
		)
	}
}

func (s *Service) registerWebSearch(
	ctx context.Context,
	logger *slog.Logger,
	registry *tool.Registry,
	config map[string]any,
) {
	wsConfig, ok := config["web_search"].(map[string]any)
	if !ok {
		return
	}

	searchProvider, _ := wsConfig["provider"].(string)

	var apiKey string

	switch searchProvider {
	case "brave":
		apiKey = s.tools.BraveKey
	case "tavily":
		apiKey = s.tools.TavilyKey
	}

	if apiKey == "" {
		return
	}

	registerOrLog(ctx, logger, registry, tool.NewWebSearch(tool.WebSearchConfig{
		Provider: searchProvider,
		APIKey:   apiKey,
	}))

	if ra, ok := wsConfig["require_approval"].(bool); ok && ra {
		registry.SetRequiresApproval("web_search")
	}
}

func registerWebFetch(
	ctx context.Context,
	logger *slog.Logger,
	registry *tool.Registry,
	config map[string]any,
) {
	wfConfig, ok := config["web_fetch"].(map[string]any)
	if !ok {
		return
	}

	registerOrLog(ctx, logger, registry, tool.NewWebFetch())

	if ra, ok := wfConfig["require_approval"].(bool); ok && ra {
		registry.SetRequiresApproval("web_fetch")
	}
}

func (s *Service) registerGraphQL(
	ctx context.Context,
	logger *slog.Logger,
	registry *tool.Registry,
	headers http.Header,
	queries, mutations bool,
) {
	gqlConfig := tool.GraphQLConfig{
		URL:     s.graphqlURL,
		Headers: headers,
	}

	registerOrLog(ctx, logger, registry, tool.NewGraphQLGetSchema(gqlConfig))
	registerOrLog(ctx, logger, registry, tool.NewGraphQLQuery(gqlConfig))
	registerOrLog(ctx, logger, registry, tool.NewGraphQLMutation(gqlConfig))

	if queries {
		registry.SetRequiresApproval("graphql_query")
	}

	if mutations {
		registry.SetRequiresApproval("graphql_mutation")
	}
}

func (s *Service) connectMCPServers(
	ctx context.Context,
	config map[string]any,
	registry *tool.Registry,
	logger *slog.Logger,
) *tool.MCPManager {
	serversRaw, ok := config["mcp_servers"].([]any)
	if !ok || len(serversRaw) == 0 {
		return nil
	}

	raw, err := json.Marshal(serversRaw)
	if err != nil {
		logger.WarnContext(
			ctx, "failed to marshal mcp_servers config",
			slog.String("error", err.Error()),
		)

		return nil
	}

	var parsed []tool.MCPServerConfig
	if err := json.Unmarshal(raw, &parsed); err != nil {
		logger.WarnContext(
			ctx, "failed to parse mcp_servers config",
			slog.String("error", err.Error()),
		)

		return nil
	}

	servers := dedupeMCPServers(ctx, parsed, logger)
	resolveMCPHeaderSecrets(ctx, servers, logger)

	mcpMgr := tool.NewMCPManager()

	if err := mcpMgr.Connect(ctx, servers, logger); err != nil {
		logger.ErrorContext(
			ctx, "failed to connect to MCP servers",
			slog.String("error", err.Error()),
		)
		mcpMgr.Close()

		return nil
	}

	for _, t := range mcpMgr.Tools() {
		// MCP tool names are namespaced per server (mcp__<id>__<name>) so they
		// cannot shadow a builtin or collide across servers. A residual
		// duplicate (e.g. one server returning the same name twice) is logged
		// and dropped — fail-closed beats silent overwrite.
		if err := registry.Register(t); err != nil {
			logger.WarnContext(
				ctx, "skipping duplicate MCP tool",
				slog.String("tool", t.Definition().Name),
				slog.String("error", err.Error()),
			)
		}
	}

	applyMCPApprovalConfig(registry, mcpMgr.ServerTools(), servers)

	return mcpMgr
}

// resolveMCPHeaderSecrets resolves "env:..." references in each server's
// headers in place. Headers whose env reference is unset are dropped with a
// warning so a missing secret surfaces here instead of as an opaque MCP auth
// failure later.
func resolveMCPHeaderSecrets(
	ctx context.Context,
	servers []tool.MCPServerConfig,
	logger *slog.Logger,
) {
	for i, srv := range servers {
		for k, v := range srv.Headers {
			resolved, ok := resolveSecret(v)
			if !ok {
				logger.WarnContext(
					ctx,
					"MCP server header references unset secret env var; dropping header",
					slog.String("server", srv.URL),
					slog.String("header", k),
					slog.String("reference", v),
				)
				delete(servers[i].Headers, k)

				continue
			}

			servers[i].Headers[k] = resolved
		}
	}
}

// dedupeMCPServers drops MCP server entries with duplicate URLs (keeping the
// first occurrence) and logs a warning for each duplicate. Duplicates would
// otherwise open redundant connections and silently last-write-win in the
// approval-config and ServerTools maps.
func dedupeMCPServers(
	ctx context.Context,
	servers []tool.MCPServerConfig,
	logger *slog.Logger,
) []tool.MCPServerConfig {
	seen := make(map[string]struct{}, len(servers))
	out := make([]tool.MCPServerConfig, 0, len(servers))

	for _, srv := range servers {
		if _, dup := seen[srv.URL]; dup {
			logger.WarnContext(
				ctx, "duplicate MCP server URL",
				slog.String("url", srv.URL),
			)

			continue
		}

		seen[srv.URL] = struct{}{}
		out = append(out, srv)
	}

	return out
}

func applyMCPApprovalConfig(
	registry *tool.Registry,
	serverToolMap map[string][]string,
	servers []tool.MCPServerConfig,
) {
	serverByURL := make(map[string]tool.MCPServerConfig, len(servers))
	for _, srv := range servers {
		serverByURL[srv.URL] = srv
	}

	// serverToolMap returns the original tool names as advertised by each MCP
	// server, while the registry is keyed by the namespaced name. Look up
	// overrides by the original name (that's how operators configure them)
	// but always touch the registry under the namespaced name — otherwise an
	// MCP server's approval flag could clobber a builtin's flag.
	for serverURL, toolNames := range serverToolMap {
		srv, ok := serverByURL[serverURL]
		if !ok {
			continue
		}

		for _, toolName := range toolNames {
			registryName := tool.MCPToolName(serverURL, toolName)

			if override, hasOverride := srv.ToolOverrides[toolName]; hasOverride {
				if override.RequireApproval {
					registry.SetRequiresApproval(registryName)
				} else {
					registry.ClearRequiresApproval(registryName)
				}
			} else if srv.RequireApproval {
				registry.SetRequiresApproval(registryName)
			}
		}
	}
}

func handleAuthError(c *gin.Context, logger *slog.Logger, err error) {
	status := http.StatusUnauthorized
	msg := "unauthorized"

	if errors.Is(err, errForbidden) {
		status = http.StatusForbidden
		msg = "forbidden"
	}

	logger.WarnContext(c.Request.Context(), msg, slog.String("error", err.Error()))
	c.JSON(status, gin.H{"error": msg})
}

func handleLoadError(c *gin.Context, logger *slog.Logger, err error) {
	switch {
	case errors.Is(err, errSessionNotFound):
		logger.WarnContext(
			c.Request.Context(), "session not found",
			slog.String("error", err.Error()),
		)
		c.JSON(http.StatusNotFound, gin.H{"error": "session not found"})
	case errors.Is(err, errAgentNotFound):
		logger.WarnContext(
			c.Request.Context(), "agent not found",
			slog.String("error", err.Error()),
		)
		c.JSON(http.StatusNotFound, gin.H{"error": "agent not found"})
	default:
		logger.ErrorContext(
			c.Request.Context(), "failed to load session agent",
			slog.String("error", err.Error()),
		)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
	}
}

func hasPendingApprovals(messages []messageRecord) bool {
	if len(messages) == 0 {
		return false
	}

	last := messages[len(messages)-1]

	return last.Role == provider.RoleAssistant && len(last.ToolCalls) > 0
}

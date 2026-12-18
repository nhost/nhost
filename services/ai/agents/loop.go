package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/nhost/nhost/services/ai/agents/provider"
	"github.com/nhost/nhost/services/ai/agents/tool"
	"github.com/nhost/nhost/services/ai/knowledge"
)

const (
	maxIterations             = 25
	toolExecutionFailMsg      = "Tool execution failed"
	maxIterationsExceededMsg  = "tool execution skipped: agent loop iteration limit reached"
	maxIterationsExceededWarn = "max iterations exceeded"
)

var errUnknownProvider = errors.New("unknown provider error")

// EventWriter is the interface for writing SSE events.
//
//go:generate mockgen -package mock -destination mock/event_writer.go . EventWriter
type EventWriter interface {
	WriteEvent(event, data string) error
	Flush()
}

const (
	statusCompleted   = "completed"
	statusFailed      = "failed"
	statusInterrupted = "interrupted"
	statusDenied      = "denied"
	statusSkipped     = "skipped"
)

// A record holds execution data alongside (never inside) the replayable message.
type messageRecord struct {
	provider.Message
	execution

	id     string
	cursor *messageCursor
}

type execution struct {
	status       string
	durationMs   *int64
	firstTokenMs *int64
	stopReason   string
	usage        *provider.Usage
	snapshot     *contextSnapshot
}

func asRecords(messages []provider.Message) []messageRecord {
	records := make([]messageRecord, len(messages))
	for i := range messages {
		records[i].Message = messages[i]
		records[i] = records[i].forHistory()
	}

	return records
}

type streamResult struct {
	execution

	content   string
	toolCalls []provider.ToolCall
	publicIDs callIDs
	seenIDs   map[string]bool
}

// callIDs maps Knowledge provider IDs to public IDs for one model invocation.
// A provider may reuse its IDs on the next invocation. Ordinary calls keep
// their existing wire IDs, including in a mixed approval batch.
type callIDs map[string]string

func (ids callIDs) public(id, name string) string {
	if isKnowledgeTool(name) {
		return ids[id]
	}

	return id
}

// Reserve both namespaces before emitting the call. Once a batch includes
// Knowledge, ambiguous pairings must not reach dispatch or persistence.
func (r *streamResult) addCall(call provider.ToolCall) (string, error) {
	r.toolCalls = append(r.toolCalls, call)
	if r.publicIDs == nil {
		if !isKnowledgeCall(call) {
			return call.ID, nil
		}

		r.publicIDs = make(callIDs)

		r.seenIDs = make(map[string]bool)
		for _, previous := range r.toolCalls[:len(r.toolCalls)-1] {
			if previous.ID == "" || r.seenIDs[previous.ID] {
				return "", errUnknownProvider
			}

			r.seenIDs[previous.ID] = true
		}
	}

	if call.ID == "" || r.seenIDs[call.ID] {
		return "", errUnknownProvider
	}

	r.seenIDs[call.ID] = true
	if !isKnowledgeCall(call) {
		return call.ID, nil
	}

	id := uuid.NewString()
	if r.seenIDs[id] {
		return "", errUnknownProvider
	}

	r.seenIDs[id] = true
	r.publicIDs[call.ID] = id

	return id, nil
}

// LoopResult holds the result of an agent loop execution. PendingCalls can
// contain private arguments and must not be used as the session transcript.
type LoopResult struct {
	Messages     []messageRecord
	PendingCalls []provider.ToolCall
	publicIDs    callIDs
}

// The loop owns messages. Once it stops, even on a disconnect, only the
// separate pending batch can still need original arguments.
func finishLoop(messages []messageRecord, pending *streamResult) LoopResult {
	for i := range messages {
		messages[i] = messages[i].forHistory()
	}

	result := LoopResult{Messages: messages, PendingCalls: nil, publicIDs: nil}
	if pending != nil {
		result.PendingCalls = pending.toolCalls
		result.publicIDs = pending.publicIDs
	}

	return result
}

// RunAgentLoop runs the streaming agent loop.
// It sends events through the writer and returns the new messages generated.
// If any tool call requires approval, PendingCalls is non-nil and the loop is paused.
func RunAgentLoop(
	ctx context.Context,
	p provider.Provider,
	model string,
	systemPrompt string,
	messages []provider.Message,
	tools *tool.Registry,
	writer EventWriter,
	logger *slog.Logger,
) (LoopResult, error) {
	var history conversation

	history.messages = asRecords(messages)

	return history.run(ctx, p, model, systemPrompt, tools, writer, logger)
}

func (history *conversation) run(
	ctx context.Context,
	p provider.Provider,
	model, systemPrompt string,
	tools *tool.Registry,
	writer EventWriter,
	logger *slog.Logger,
) (LoopResult, error) {
	var newMessages []messageRecord

	defs := tools.Definitions()

	for iteration := range maxIterations {
		logger.InfoContext(
			ctx, "agent loop iteration",
			slog.Int("iteration", iteration),
			slog.Int("messages", len(history.messages)+len(newMessages)),
		)

		req, err := history.nextRequest(ctx, model, systemPrompt, defs, newMessages, writer)
		if err != nil {
			return finishLoop(newMessages, nil), err
		}

		result, err := runModel(ctx, p, req, writer)
		result.snapshot = req.snapshot
		history.budget.observe(result.usage)

		pause := tools.AnyRequiresApproval(result.toolCalls)
		if err == nil && pause && result.missingKnowledgeTool(tools) {
			result.status = statusFailed
			err = errUnknownProvider
		}

		if err != nil {
			// Failed tool calls must never become pending approvals. Keep the
			// safe text prefix and any reported usage, even on a failed stream.
			result.toolCalls = nil
			if result.content != "" || result.usage.HasMetrics() {
				newMessages = append(newMessages, assistantMessageFromResult(result))
			}

			return finishLoop(newMessages, nil), err
		}

		newMessages = append(newMessages, assistantMessageFromResult(result))

		if result.stopReason != provider.StopReasonToolUse || len(result.toolCalls) == 0 {
			return finishLoop(newMessages, nil), nil
		}

		if pause {
			return finishLoop(newMessages, &result), nil
		}

		toolResults, err := result.executeToolCalls(ctx, tools, writer, logger)

		newMessages = append(newMessages, toolResults...)
		if err != nil {
			return finishLoop(newMessages, nil), err
		}
	}

	return finalizeMaxIterations(newMessages, writer)
}

// A provider can invent an unavailable name alongside an ordinary tool that
// requires approval. Don't strand the session with an unapprovable proposal.
func (r *streamResult) missingKnowledgeTool(tools *tool.Registry) bool {
	for _, call := range r.toolCalls {
		if isKnowledgeCall(call) {
			if _, err := tools.Get(call.Name); err != nil {
				return true
			}
		}
	}

	return false
}

func buildStreamRequest(
	model, systemPrompt string,
	messages []provider.Message,
	tools []provider.ToolDefinition,
) provider.StreamRequest {
	return provider.StreamRequest{
		Model:        model,
		SystemPrompt: systemPrompt,
		Messages:     messages,
		Tools:        tools,
	}
}

// Suppress upstream diagnostics even on the first invocation: a provider
// failure can echo a proposed call before the stream delivers that call.
func privateToolRequest(req provider.StreamRequest) bool {
	for _, def := range req.Tools {
		if isKnowledgeTool(def.Name) {
			return true
		}
	}

	return slices.ContainsFunc(req.Messages, isKnowledgeMessage)
}

func runModel(
	ctx context.Context,
	p provider.Provider,
	request modelRequest,
	writer EventWriter,
) (streamResult, error) {
	private := request.pinned || privateToolRequest(request.StreamRequest)
	if private {
		ctx = provider.WithPrivateInput(ctx)
	}

	// Stop the streaming goroutine even if writing an SSE event fails.
	iterCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	started := time.Now()
	result, err := processStreamEvents(
		p.StreamResponse(iterCtx, request.StreamRequest),
		writer,
		started,
	)

	result.durationMs = new(time.Since(started).Milliseconds())
	switch {
	case ctx.Err() != nil:
		result.status = statusInterrupted
		return result, fmt.Errorf("model stream interrupted: %w", ctx.Err())
	case err != nil:
		result.status = statusFailed
		if private || slices.ContainsFunc(result.toolCalls, isKnowledgeCall) {
			return result, errUnknownProvider
		}

		return result, err
	case result.publicIDs != nil && result.stopReason != provider.StopReasonToolUse:
		// A truncated proposal must never look like an ordinary pending batch.
		result.status = statusInterrupted
		return result, errUnknownProvider
	case result.stopReason == "":
		result.status = statusInterrupted
	default:
		result.status = statusCompleted
	}
	// A final usage-only chunk may arrive after the stop reason. Publish once
	// per model invocation, before any tool results or approval pause.
	if result.usage.HasMetrics() {
		payload, err := json.Marshal(result.usage)
		if err != nil {
			return result, fmt.Errorf("marshal usage: %w", err)
		}

		if err := writeEventAndFlush(writer, "usage", string(payload)); err != nil {
			result.status = statusInterrupted
			return result, err
		}
	}

	return result, nil
}

func assistantMessageFromResult(result streamResult) messageRecord {
	msg := provider.Message{
		Role:       provider.RoleAssistant,
		Content:    result.content,
		ToolCalls:  result.toolCalls,
		ToolCallID: "",
		ToolName:   "",
	}

	return messageRecord{
		id:        uuid.NewString(),
		cursor:    nil,
		Message:   msg,
		execution: result.execution,
	}
}

// finalizeMaxIterations handles the tail of an agent loop that exhausted
// maxIterations. If the last message is an assistant message with unmatched
// tool_calls (defensive — keeps message pairing valid for future refactors),
// it synthesizes tool_result messages so the next user POST does not see the
// session as trapped in pending-approvals state. Always emits an explicit
// error event so the client knows the iteration limit was reached.
func finalizeMaxIterations(
	newMessages []messageRecord,
	writer EventWriter,
) (LoopResult, error) {
	if len(newMessages) > 0 {
		last := newMessages[len(newMessages)-1]
		if last.Role == provider.RoleAssistant && len(last.ToolCalls) > 0 {
			for _, tc := range last.ToolCalls {
				msg := toolResult(tc, maxIterationsExceededMsg, statusSkipped, nil)
				if err := writeToolResultSSE(writer, msg, nil); err != nil {
					return finishLoop(newMessages, nil), err
				}

				newMessages = append(newMessages, msg)
			}
		}
	}

	if err := writeEventAndFlush(writer, "error", maxIterationsExceededWarn); err != nil {
		return finishLoop(newMessages, nil), err
	}

	return finishLoop(newMessages, nil), nil
}

func processStreamEvents(
	eventCh <-chan provider.Event,
	writer EventWriter,
	started time.Time,
) (streamResult, error) {
	var (
		contentBuilder strings.Builder
		result         streamResult
	)
	for event := range eventCh {
		if result.firstTokenMs == nil &&
			(event.Type == provider.EventContentDelta && event.Content != "" || event.ToolCall != nil) {
			result.firstTokenMs = new(time.Since(started).Milliseconds())
		}

		if err := handleStreamEvent(event, writer, &contentBuilder, &result); err != nil {
			result.content = contentBuilder.String()
			return result, err
		}
	}

	result.content = contentBuilder.String()

	return result, nil
}

func handleStreamEvent(
	event provider.Event,
	writer EventWriter,
	contentBuilder *strings.Builder,
	result *streamResult,
) error {
	switch event.Type {
	case provider.EventContentDelta:
		if err := writeEventAndFlush(writer, "content_delta", event.Content); err != nil {
			return err
		}

		contentBuilder.WriteString(event.Content)

	case provider.EventToolUseStart:
		if event.ToolCall != nil {
			return writeEventAndFlush(writer, "tool_use_start", event.ToolCall.Name)
		}

	case provider.EventToolUseDelta:
		// Intermediate delta events during tool argument streaming; no action needed.

	case provider.EventToolUseDone:
		if event.ToolCall != nil {
			return result.writeToolCall(writer, *event.ToolCall)
		}

	case provider.EventComplete:
		result.stopReason = event.StopReason

		switch event.StopReason {
		case provider.StopReasonMaxTokens, provider.StopReasonRefusal:
			payload, err := json.Marshal(map[string]string{"reason": event.StopReason})
			if err != nil {
				return fmt.Errorf("failed to marshal stop_reason: %w", err)
			}

			return writeEventAndFlush(writer, "stop_reason", string(payload))
		}

	case provider.EventUsage:
		result.usage = event.Usage
	case provider.EventError:
		// The caller emits the single terminal error event for every loop failure.
		if event.Error != nil {
			return event.Error
		}

		return errUnknownProvider
	}

	return nil
}

func (r *streamResult) writeToolCall(writer EventWriter, call provider.ToolCall) error {
	id, err := r.addCall(call)
	if err != nil {
		return err
	}

	payload, err := json.Marshal(struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	}{
		ID:        id,
		Name:      call.Name,
		Arguments: call.Arguments,
	})
	if err != nil {
		return fmt.Errorf("failed to marshal tool call: %w", err)
	}

	return writeEventAndFlush(writer, "tool_call", string(payload))
}

func writeEventAndFlush(writer EventWriter, event, data string) error {
	if err := writer.WriteEvent(event, data); err != nil {
		return fmt.Errorf("failed to write %s: %w", event, err)
	}

	writer.Flush()

	return nil
}

func toolResult(tc provider.ToolCall, content, status string, durationMs *int64) messageRecord {
	msg := provider.Message{
		Role:       provider.RoleTool,
		Content:    content,
		ToolCalls:  nil,
		ToolCallID: tc.ID,
		ToolName:   tc.Name,
	}
	metrics := execution{
		status:       status,
		durationMs:   durationMs,
		firstTokenMs: nil,
		stopReason:   "",
		usage:        nil,
		snapshot:     nil,
	}

	return messageRecord{id: uuid.NewString(), cursor: nil, Message: msg, execution: metrics}
}

func writeToolResultSSE(writer EventWriter, record messageRecord, ids callIDs) error {
	record.ToolCallID = ids.public(record.ToolCallID, record.ToolName)

	event := "tool_result"
	if record.status == statusDenied {
		event = "tool_denied"
	}

	payload, err := json.Marshal(record.Message)
	if err != nil {
		return fmt.Errorf("failed to marshal %s: %w", event, err)
	}

	return writeEventAndFlush(writer, event, string(payload))
}

func executeTool(
	ctx context.Context,
	tc provider.ToolCall,
	tools *tool.Registry,
	logger *slog.Logger,
) messageRecord {
	t, err := tools.Get(tc.Name)
	if err != nil {
		return toolResult(tc, "Tool not found: "+tc.Name, statusFailed, nil)
	}

	logger.InfoContext(ctx, "executing tool", slog.String("tool", tc.Name))

	// A private tool's diagnostics or wrapped errors can echo arguments,
	// upstream results or caller credentials. Only report the outcome.
	private := isKnowledgeCall(tc)

	toolLogger := logger
	if private {
		toolLogger = slog.New(slog.DiscardHandler)
	}

	started := time.Now()
	result, err := t.Execute(ctx, tc.Arguments, toolLogger)
	durationMs := time.Since(started).Milliseconds()

	if err == nil {
		return toolResult(tc, result, statusCompleted, &durationMs)
	}

	if private {
		logger.ErrorContext(ctx, "tool execution failed", slog.String("tool", tc.Name))
	} else {
		logger.ErrorContext(
			ctx,
			"tool execution failed",
			slog.String("tool", tc.Name),
			slog.String("error", err.Error()),
		)
	}

	result = toolExecutionFailMsg

	status := statusFailed
	if private && errors.Is(err, knowledge.ErrMutationUnconfirmed) {
		status = statusInterrupted
		result = "Memory write outcome unknown. Check current data before retrying."
	} else if ctx.Err() != nil {
		status = statusInterrupted
	} else if input, ok := errors.AsType[recallInputError](err); ok && !private {
		// Only the built-in recall validator supplies public retry guidance.
		// Never forward a wrapped error or trust a tool's name.
		result = input.Error()
	}

	return toolResult(tc, result, status, &durationMs)
}

func (r *streamResult) executeToolCalls(
	ctx context.Context,
	tools *tool.Registry,
	writer EventWriter,
	logger *slog.Logger,
) ([]messageRecord, error) {
	results := make([]messageRecord, 0, len(r.toolCalls))
	for i, tc := range r.toolCalls {
		msg := executeTool(ctx, tc, tools, logger)

		results = append(results, msg)
		if err := writeToolResultSSE(writer, msg, r.publicIDs); err != nil {
			// Pair remaining calls without running more tools after disconnection.
			for _, pending := range r.toolCalls[i+1:] {
				results = append(
					results,
					toolResult(
						pending,
						"Tool execution skipped: stream interrupted",
						statusSkipped,
						nil,
					),
				)
			}

			return results, err
		}
	}

	return results, nil
}

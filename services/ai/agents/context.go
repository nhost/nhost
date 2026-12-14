package agents

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"unicode/utf8"

	"github.com/nhost/nhost/services/ai/agents/provider"
)

var (
	errContextLimit  = errors.New("context budget exceeded")
	errContextConfig = errors.New("invalid context configuration")
)

const (
	minWindow             = 1024
	maxWindow             = 100_000_000
	defaultReserveDivisor = 8
	defaultToolLimit      = 8000
	minToolLimit          = 64
	defaultToolAge        = 3
	bytesPerToken         = 3
	messageOverhead       = 8
)

type contextConfig struct {
	Window  int  `json:"context_window"`
	Reserve *int `json:"reserve_tokens"`
	Tools   struct {
		MaxTokens int `json:"max_tokens"`
		Age       int `json:"prune_after_turns"`
	} `json:"tool_results"`
}

type contextBudget struct {
	inputLimit   int
	toolLimit    int
	toolAge      int
	lastEstimate int
	scale        float64
}

func newBudget(raw []byte) (contextBudget, error) {
	if len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("{}")) {
		var disabled contextBudget

		return disabled, nil
	}

	var cfg contextConfig

	cfg.Tools.MaxTokens = defaultToolLimit
	cfg.Tools.Age = defaultToolAge
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(&cfg); err != nil {
		return contextBudget{}, fmt.Errorf("%w: %w", errContextConfig, err)
	}

	reserve := cfg.Window / defaultReserveDivisor
	if cfg.Reserve != nil {
		reserve = *cfg.Reserve
	}

	switch {
	case cfg.Window < minWindow || cfg.Window > maxWindow:
		return contextBudget{}, fmt.Errorf("%w: context_window out of range", errContextConfig)
	case reserve < 1 || reserve >= cfg.Window:
		return contextBudget{}, fmt.Errorf(
			"%w: reserve_tokens must be positive and below context_window",
			errContextConfig,
		)
	case cfg.Tools.MaxTokens < minToolLimit || cfg.Tools.MaxTokens > maxWindow:
		return contextBudget{}, fmt.Errorf(
			"%w: tool_results.max_tokens out of range",
			errContextConfig,
		)
	case cfg.Tools.Age < 1 || cfg.Tools.Age > math.MaxInt32:
		return contextBudget{}, fmt.Errorf(
			"%w: tool_results.prune_after_turns out of range",
			errContextConfig,
		)
	}

	return contextBudget{
		inputLimit:   cfg.Window - reserve,
		toolLimit:    cfg.Tools.MaxTokens,
		toolAge:      cfg.Tools.Age,
		lastEstimate: 0,
		scale:        1,
	}, nil
}

// Only calibrate against the last actual request in this loop. Billed output,
// reasoning and cache counters are not additive measures of replayable history.
func (b *contextBudget) observe(usage *provider.Usage) {
	if b.lastEstimate > 0 && usage != nil && usage.InputTokens != nil {
		const maxScale = 3

		b.scale = min(maxScale, max(1, float64(*usage.InputTokens)/float64(b.lastEstimate)))
	}
}

func (b *contextBudget) limit() int { return int(float64(b.inputLimit) / b.scale) }

func estimate(n int) int { return (n + bytesPerToken - 1) / bytesPerToken }

func messageTokens(msg provider.Message) int {
	size := len(msg.Content) + len(msg.ToolName) + len(msg.ToolCallID)
	for _, call := range msg.ToolCalls {
		size += len(call.ID) + len(call.Name) + len(call.Arguments) + len(call.ProviderMetadata)
	}

	return messageOverhead*(1+len(msg.ToolCalls)) + estimate(size)
}

func promptTokens(req provider.StreamRequest) (int, error) {
	tools, err := json.Marshal(req.Tools)
	if err != nil {
		return 0, fmt.Errorf("estimate tool definitions: %w", err)
	}

	n := messageOverhead + estimate(len(req.SystemPrompt)+len(tools))
	for _, msg := range req.Messages {
		n += messageTokens(msg)
	}

	return n, nil
}

func prefix(text string, size int) string {
	size = min(max(0, size), len(text))
	for size > 0 && size < len(text) && !utf8.RuneStart(text[size]) {
		size--
	}

	return text[:size]
}

// Only rewrite the request's copy of each result. Keep the provider call IDs,
// opaque continuation state and every result in the original order.
func (b *contextBudget) prune(records []messageRecord, messages []provider.Message, total int) int {
	const pressure = 0.6

	limit := b.limit()

	age := 0
	for i := len(messages) - 1; i >= 0; i-- {
		msg := &messages[i]
		if msg.Role == provider.RoleUser {
			age++
		}

		if msg.Role != provider.RoleTool {
			continue
		}

		capTokens := b.toolLimit
		if age >= b.toolAge && total > int(pressure*float64(limit)) {
			capTokens = minToolLimit
		}

		total -= trimResult(msg, records[i].id, capTokens)
	}

	for i := range messages {
		if total <= limit {
			break
		}

		if messages[i].Role == provider.RoleTool {
			total -= trimResult(&messages[i], records[i].id, minToolLimit)
		}
	}

	return total
}

func trimResult(msg *provider.Message, id string, limit int) int {
	if estimate(len(msg.Content)) <= limit {
		return 0
	}

	before := messageTokens(*msg)
	note := "\n[Truncated tool result; message " + id + "]"
	msg.Content = prefix(msg.Content, limit*bytesPerToken-len(note)) + note

	return before - messageTokens(*msg)
}

func (history *conversation) prepare(
	model, systemPrompt string,
	tools []provider.ToolDefinition,
	generated []messageRecord,
) (provider.StreamRequest, error) {
	messages := slices.Grow([]provider.Message(nil), len(history.messages)+len(generated))
	for _, batch := range [][]messageRecord{history.messages, generated} {
		for i := range batch {
			messages = append(messages, batch[i].Message)
		}
	}

	req := buildStreamRequest(model, systemPrompt, messages, tools)

	b := &history.budget
	if b.inputLimit == 0 {
		return req, nil
	}

	total, err := promptTokens(req)
	if err != nil {
		return provider.StreamRequest{}, err
	}

	records := slices.Concat(history.messages, generated)

	b.lastEstimate = b.prune(records, messages, total)
	if b.lastEstimate > b.limit() {
		return provider.StreamRequest{}, errContextLimit
	}

	return req, nil
}

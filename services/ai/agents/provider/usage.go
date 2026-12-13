package provider

import (
	"context"
	"math"
	"regexp"
	"strconv"
	"strings"

	anthropic "github.com/anthropics/anthropic-sdk-go"
	"github.com/openai/openai-go"
	"github.com/openai/openai-go/responses"
	"google.golang.org/genai"
)

// Usage is one invocation's cumulative usage, never a delta. Cache tokens are
// included in input and reasoning tokens in output. Nil means unreported.
// Only the common counters and reported USD amount are public SSE fields.
type Usage struct {
	InputTokens      *int64           `json:"input_tokens,omitempty"`
	OutputTokens     *int64           `json:"output_tokens,omitempty"`
	TotalTokens      *int64           `json:"total_tokens,omitempty"`
	CacheReadTokens  *int64           `json:"cache_read_tokens,omitempty"`
	CacheWriteTokens *int64           `json:"cache_write_tokens,omitempty"`
	ReasoningTokens  *int64           `json:"reasoning_tokens,omitempty"`
	CostUSD          *string          `json:"cost_usd,omitempty"`
	ResponseID       string           `json:"-"`
	Details          map[string]int64 `json:"-"`
}

// HasMetrics distinguishes reportable usage from a response ID alone.
func (u *Usage) HasMetrics() bool {
	return u != nil && (u.InputTokens != nil || u.OutputTokens != nil || u.TotalTokens != nil ||
		u.CacheReadTokens != nil || u.CacheWriteTokens != nil || u.ReasoningTokens != nil || u.CostUSD != nil)
}

// A usage-only chunk can follow the finish reason. Keep it independent of
// EventComplete, and never attach accounting data to replayable messages.
func (u *Usage) send(ctx context.Context, ch chan<- Event) bool {
	if u.ResponseID == "" && !u.HasMetrics() && len(u.Details) == 0 {
		return true
	}

	return send(
		ctx,
		ch,
		Event{Type: EventUsage, Usage: u, Content: "", ToolCall: nil, Error: nil, StopReason: ""},
	)
}

// Update only fields present in a cumulative snapshot. Some gateways send
// their cost and token counts in separate chunks.
func updateCount(dst **int64, value int64, present bool) {
	if present && value >= 0 {
		*dst = &value
	}
}

func inclusiveTokens(base *int64, extras ...*int64) *int64 {
	if base == nil {
		return nil
	}

	total := *base
	for _, extra := range extras {
		if extra != nil {
			if *extra > math.MaxInt64-total {
				return nil
			}

			total += *extra
		}
	}

	return &total
}

func (u *Usage) detail(key string, value int64, present bool) {
	if !present || value < 0 {
		return
	}

	if u.Details == nil {
		u.Details = make(map[string]int64)
	}

	u.Details[key] = value
}

// Compatible gateways may report decimal amounts, including sub-cent costs.
// Bound both the mantissa and exponent and never round through float64.
var usdAmount = regexp.MustCompile(`^(0|[1-9][0-9]{0,17})(\.[0-9]{1,30})?([eE][+-]?[0-9]{1,2})?$`)

func updateCost[T interface{ Raw() string }](u *Usage, extra map[string]T) {
	usd := extra["cost_usd"].Raw()

	currency := extra["currency"].Raw()
	if usd == "" && (currency == "" || strings.EqualFold(currency, `"USD"`)) {
		usd = extra["cost"].Raw()
	}

	if len(usd) >= 2 && usd[0] == '"' && usd[len(usd)-1] == '"' {
		usd = usd[1 : len(usd)-1]
	}

	if usdAmount.MatchString(usd) {
		u.CostUSD = &usd
	}
}

func (u *Usage) chatChunk(chunk openai.ChatCompletionChunk) {
	if chunk.ID != "" {
		u.ResponseID = chunk.ID
	}

	if !chunk.JSON.Usage.Valid() {
		return
	}

	raw := chunk.Usage
	input, output := raw.PromptTokensDetails, raw.CompletionTokensDetails
	updateCount(&u.InputTokens, raw.PromptTokens, raw.JSON.PromptTokens.Valid())
	updateCount(&u.OutputTokens, raw.CompletionTokens, raw.JSON.CompletionTokens.Valid())
	updateCount(&u.TotalTokens, raw.TotalTokens, raw.JSON.TotalTokens.Valid())
	updateCount(&u.CacheReadTokens, input.CachedTokens, input.JSON.CachedTokens.Valid())
	updateCount(&u.ReasoningTokens, output.ReasoningTokens, output.JSON.ReasoningTokens.Valid())
	cacheWrite, err := strconv.ParseInt(input.JSON.ExtraFields["cache_write_tokens"].Raw(), 10, 64)
	updateCount(&u.CacheWriteTokens, cacheWrite, err == nil)
	updateCost(u, raw.JSON.ExtraFields)
	u.detail("input_audio_tokens", input.AudioTokens, input.JSON.AudioTokens.Valid())
	u.detail("output_audio_tokens", output.AudioTokens, output.JSON.AudioTokens.Valid())
	u.detail(
		"accepted_prediction_tokens",
		output.AcceptedPredictionTokens,
		output.JSON.AcceptedPredictionTokens.Valid(),
	)
	u.detail(
		"rejected_prediction_tokens",
		output.RejectedPredictionTokens,
		output.JSON.RejectedPredictionTokens.Valid(),
	)
}

func responseUsage(response *responses.Response) Usage {
	var u Usage

	u.ResponseID = response.ID
	raw := response.Usage
	updateCount(&u.InputTokens, raw.InputTokens, raw.JSON.InputTokens.Valid())
	updateCount(&u.OutputTokens, raw.OutputTokens, raw.JSON.OutputTokens.Valid())
	updateCount(&u.TotalTokens, raw.TotalTokens, raw.JSON.TotalTokens.Valid())
	updateCount(&u.CacheReadTokens,
		raw.InputTokensDetails.CachedTokens,
		raw.InputTokensDetails.JSON.CachedTokens.Valid(),
	)
	updateCount(&u.ReasoningTokens,
		raw.OutputTokensDetails.ReasoningTokens,
		raw.OutputTokensDetails.JSON.ReasoningTokens.Valid(),
	)
	updateCost(&u, raw.JSON.ExtraFields)

	return u
}

// Anthropic reports uncached input separately. Message deltas replace only
// the counters they contain; e.g. the last one may only update output.
func (u *Usage) anthropicEvent(event *anthropic.MessageStreamEventUnion) {
	switch event.Type {
	case "message_start":
		u.ResponseID = event.Message.ID
		raw := event.Message.Usage
		updateCount(&u.InputTokens, raw.InputTokens, raw.JSON.InputTokens.Valid())
		updateCount(&u.OutputTokens, raw.OutputTokens, raw.JSON.OutputTokens.Valid())
		updateCount(
			&u.CacheReadTokens,
			raw.CacheReadInputTokens,
			raw.JSON.CacheReadInputTokens.Valid(),
		)
		updateCount(&u.CacheWriteTokens,
			raw.CacheCreationInputTokens,
			raw.JSON.CacheCreationInputTokens.Valid(),
		)
		c := raw.CacheCreation
		u.detail(
			"cache_write_5m_tokens",
			c.Ephemeral5mInputTokens,
			c.JSON.Ephemeral5mInputTokens.Valid(),
		)
		u.detail(
			"cache_write_1h_tokens",
			c.Ephemeral1hInputTokens,
			c.JSON.Ephemeral1hInputTokens.Valid(),
		)
		updateCost(u, raw.JSON.ExtraFields)
	case "message_delta":
		raw := event.Usage
		updateCount(&u.InputTokens, raw.InputTokens, raw.JSON.InputTokens.Valid())
		updateCount(&u.OutputTokens, raw.OutputTokens, raw.JSON.OutputTokens.Valid())
		updateCount(
			&u.CacheReadTokens,
			raw.CacheReadInputTokens,
			raw.JSON.CacheReadInputTokens.Valid(),
		)
		updateCount(
			&u.CacheWriteTokens,
			raw.CacheCreationInputTokens,
			raw.JSON.CacheCreationInputTokens.Valid(),
		)
		updateCost(u, raw.JSON.ExtraFields)
	}
}

func (u *Usage) geminiChunk(response *genai.GenerateContentResponse) {
	if response.ResponseID != "" {
		u.ResponseID = response.ResponseID
	}

	raw := response.UsageMetadata
	if raw == nil {
		return
	}
	// The Gemini SDK does not distinguish an absent integer from zero. Do not
	// manufacture zeros for missing counts or erase earlier cumulative values.
	updateCount(&u.InputTokens, int64(raw.PromptTokenCount), raw.PromptTokenCount > 0)
	updateCount(&u.OutputTokens, int64(raw.CandidatesTokenCount), raw.CandidatesTokenCount > 0)
	updateCount(&u.TotalTokens, int64(raw.TotalTokenCount), raw.TotalTokenCount > 0)
	updateCount(
		&u.CacheReadTokens,
		int64(raw.CachedContentTokenCount),
		raw.CachedContentTokenCount > 0,
	)
	updateCount(&u.ReasoningTokens, int64(raw.ThoughtsTokenCount), raw.ThoughtsTokenCount > 0)
	u.detail(
		"tool_input_tokens",
		int64(raw.ToolUsePromptTokenCount),
		raw.ToolUsePromptTokenCount > 0,
	)
	u.modalities("input", raw.PromptTokensDetails)
	u.modalities("output", raw.CandidatesTokensDetails)
	u.modalities("cache_read", raw.CacheTokensDetails)
	u.modalities("tool_input", raw.ToolUsePromptTokensDetails)
}

func (u *Usage) modalities(prefix string, details []*genai.ModalityTokenCount) {
	for _, d := range details {
		if d == nil {
			continue
		}

		switch string(d.Modality) {
		case "TEXT", "IMAGE", "VIDEO", "AUDIO", "DOCUMENT":
			u.detail(
				prefix+"_"+strings.ToLower(string(d.Modality))+"_tokens",
				int64(d.TokenCount),
				d.TokenCount > 0,
			)
		}
	}
}

func (u *Usage) sendGemini(ctx context.Context, ch chan<- Event) bool {
	if toolTokens, ok := u.Details["tool_input_tokens"]; ok {
		u.InputTokens = inclusiveTokens(u.InputTokens, &toolTokens)
	}

	// Gemini can exhaust the output budget on thoughts alone and omit the candidate count.
	if u.OutputTokens == nil && u.ReasoningTokens != nil {
		u.OutputTokens = new(*u.ReasoningTokens)
	} else {
		u.OutputTokens = inclusiveTokens(u.OutputTokens, u.ReasoningTokens)
	}

	return u.send(ctx, ch)
}

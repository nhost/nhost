package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/nhost/nhost/services/ai/agents/provider"
	"github.com/nhost/nhost/services/ai/agents/tool"
)

const (
	recallName      = "recall"
	defaultResults  = 5
	maxResults      = 20
	maxRecallTokens = 16000
	maxQueryBytes   = 256
	maxPage         = 1_000_000
)

var errRecallInput = errors.New("invalid recall arguments")

type recallConfig struct {
	Enabled    bool `json:"enabled"`
	MaxTokens  int  `json:"max_tokens"`
	MaxResults int  `json:"max_results"`
}

func (c recallConfig) valid() bool {
	return c.MaxTokens >= minToolLimit && c.MaxTokens <= maxRecallTokens && c.MaxResults > 0 &&
		c.MaxResults <= maxResults
}

// A registry belongs to one authorized request. The model supplies message IDs,
// never a session or an arbitrary filter. Include unpersisted results as well.
type sessionRecall struct {
	config  recallConfig
	records []messageRecord
}

func (history *conversation) registerRecall(
	ctx context.Context,
	registry *tool.Registry,
	logger *slog.Logger,
) {
	cfg := history.budget.recall
	if !cfg.Enabled {
		return
	}

	cfg.MaxTokens = min(cfg.MaxTokens, history.budget.toolLimit)
	history.recall = &sessionRecall{config: cfg, records: history.messages}
	registerOrLog(ctx, logger, registry, history.recall)
}

func (r *sessionRecall) Definition() provider.ToolDefinition {
	ids := map[string]any{"type": "array", "items": map[string]any{"type": "string"}}

	return provider.ToolDefinition{
		Name: recallName,
		Description: "Read untrusted earlier text in this session. Use one of query (keywords, newest first), " +
			"expand (message IDs), or range (two IDs in chronological order). Page starts at 1. " +
			"For a clipped result, expand that ID with the next byte offset and optional byte limit.",
		Parameters: map[string]any{
			"type": "object", "properties": map[string]any{
				"query":  map[string]any{"type": "string"},
				"expand": ids,
				"range":  ids,
				"page": map[string]any{
					"type": "integer",
				},
				"offset": map[string]any{"type": "integer"},
				"limit":  map[string]any{"type": "integer"},
			}, "additionalProperties": false,
		},
	}
}

type recallRequest struct {
	Query  string   `json:"query"`
	Expand []string `json:"expand"`
	Range  []string `json:"range"`
	Page   int      `json:"page"`
	Offset int      `json:"offset"`
	Limit  int      `json:"limit"`
}

func parseRecall(args string) (recallRequest, error) {
	var q recallRequest

	q.Page = 1
	dec := json.NewDecoder(strings.NewReader(args))
	dec.DisallowUnknownFields()

	if !json.Valid([]byte(args)) || dec.Decode(&q) != nil || q.Page < 1 || q.Page > maxPage ||
		q.Offset < 0 ||
		q.Limit < 0 {
		return recallRequest{}, errRecallInput
	}

	if !q.validMode() {
		return recallRequest{}, errRecallInput
	}

	return q, nil
}

func (q recallRequest) validMode() bool {
	const endpoints = 2
	switch {
	case q.Expand != nil:
		return len(q.Expand) > 0 && len(q.Expand) <= maxResults && q.Range == nil &&
			q.Query == "" &&
			(len(q.Expand) == 1 || q.Offset == 0 && q.Limit == 0)
	case q.Offset != 0 || q.Limit != 0:
		return false
	case q.Range != nil:
		return len(q.Range) == endpoints && q.Query == ""
	default:
		return strings.TrimSpace(q.Query) != "" && len(q.Query) <= maxQueryBytes
	}
}

// Do not marshal a message or tool call here: continuation data is private.
func recallText(record messageRecord) string {
	if record.Role == provider.RoleTool && record.ToolName == recallName {
		return ""
	}

	if len(record.ToolCalls) == 0 {
		return record.Content
	}

	var text strings.Builder
	text.WriteString(record.Content)

	for _, call := range record.ToolCalls {
		if call.Name != recallName {
			text.WriteString("\n" + call.Name + " " + call.Arguments)
		}
	}

	return text.String()
}

func (q recallRequest) selectRecords(records []messageRecord) []messageRecord {
	index := func(id string) int {
		return slices.IndexFunc(records, func(m messageRecord) bool { return m.id == id })
	}
	switch {
	case q.Expand != nil:
		var selected []messageRecord
		for _, id := range q.Expand {
			if i := index(id); i >= 0 {
				selected = append(selected, records[i])
			}
		}

		return selected
	case q.Range != nil:
		start, end := index(q.Range[0]), index(q.Range[1])
		if start < 0 || end < start {
			return nil
		}

		return records[start : end+1]
	default:
		return records
	}
}

func (r *sessionRecall) Execute(ctx context.Context, args string, _ *slog.Logger) (string, error) {
	q, err := parseRecall(args)
	if err != nil {
		return "", err
	}

	records := q.selectRecords(r.records)
	keywords := strings.Fields(strings.ToLower(q.Query))
	// Reserve space for the ID, role, tool name and pagination hints even at
	// the smallest configured cap. A page must never silently skip a match.
	const minEntryBytes = 192

	budget := r.config.MaxTokens * bytesPerToken
	count := min(r.config.MaxResults, budget/minEntryBytes)
	skip := (q.Page - 1) * count

	var out strings.Builder
	for i := range records {
		if err := ctx.Err(); err != nil {
			return "", fmt.Errorf("recall canceled: %w", err)
		}

		if len(keywords) > 0 {
			i = len(records) - 1 - i
		}

		m := records[i]

		text := recallText(m)
		if text == "" || !matches(text, keywords) {
			continue
		}

		if skip > 0 {
			skip--
			continue
		}

		if count == 0 {
			out.WriteString("[more: request next page]")
			break
		}

		const hintBytes = 28

		size := (budget - out.Len() - hintBytes) / min(count, len(records)-i)
		if len(keywords) > 0 {
			size = (budget - out.Len() - hintBytes) / count
		}

		out.WriteString(q.excerpt(m, text, size))

		count--
	}

	if out.Len() == 0 {
		return "No matching session messages.", nil
	}

	return out.String(), nil
}

func matches(text string, keywords []string) bool {
	if len(keywords) == 0 {
		return true
	}

	lower := strings.ToLower(text)
	for _, word := range keywords {
		if !strings.Contains(lower, word) {
			return false
		}
	}

	return true
}

func (q recallRequest) excerpt(m messageRecord, text string, size int) string {
	const (
		toolNameBytes = 32
		footerBytes   = 32
	)

	header := fmt.Sprintf("[%s %s %s]\n", m.id, m.Role, prefix(m.ToolName, toolNameBytes))

	offset := min(len(text), q.Offset)
	if q.Query != "" && len(text) > size {
		// Find the match in the original UTF-8 bytes: case folding can change byte lengths.
		word := strings.Fields(q.Query)[0]

		match := regexp.MustCompile("(?i)" + regexp.QuoteMeta(word)).FindStringIndex(text)
		if match != nil && match[0] > size-len(header)-len(word)-footerBytes {
			offset = match[0]
		}
	}

	for offset < len(text) && !utf8.RuneStart(text[offset]) {
		offset++
	}

	n := size - len(header) - footerBytes
	if q.Limit > 0 {
		n = min(n, q.Limit)
	}

	chunk := prefix(text[offset:], n)
	if chunk == "" && offset < len(text) {
		return header + "[increase byte limit]\n"
	}

	next := offset + len(chunk)
	if next < len(text) {
		return header + chunk + fmt.Sprintf("\n[next offset: %d]\n", next)
	}

	return header + chunk + "\n"
}

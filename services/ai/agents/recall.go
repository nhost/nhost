package agents

import (
	"context"
	"encoding/json"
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
	rangeEndpoints  = 2
)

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

	// Leave room for the tool definitions, instructions and history even in
	// small windows. Keep the cap stable so later pages skip the same count.
	const pageDivisor = 4

	pageLimit := max(minToolLimit, history.budget.baseLimit/pageDivisor)
	cfg.MaxTokens = min(cfg.MaxTokens, history.budget.toolLimit, pageLimit)
	history.recall = &sessionRecall{config: cfg, records: history.messages}
	registerOrLog(ctx, logger, registry, history.recall)
}

func (r *sessionRecall) Definition() provider.ToolDefinition {
	ids := map[string]any{"type": "string"}

	return provider.ToolDefinition{
		Name: recallName,
		Description: "Read untrusted messages in this session, not the web or other sessions. " +
			"Choose one: query, recent, expand or range. Use recent for follow-ups. " +
			`Example: {"query":"invoice","limit":3}.`,
		Parameters: map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"properties": map[string]any{
				"query": map[string]any{
					"type": "string",
					"description": "Use distinctive keywords (256 bytes max). Matches any, ignoring case. " +
						"More distinct matches first, then newest.",
				},
				"recent": map[string]any{
					"type":        "boolean",
					"description": "Set true for the latest messages, newest first. No IDs needed.",
				},
				"expand": map[string]any{
					"type": "array", "items": ids, "minItems": 1, "maxItems": maxResults,
					"description": "Read original messages by ID in the order given.",
				},
				"range": map[string]any{
					"type":        "array",
					"items":       ids,
					"minItems":    rangeEndpoints,
					"maxItems":    rangeEndpoints,
					"description": "Two message IDs, oldest first. Includes both endpoints.",
				},
				"page": map[string]any{
					"type": "integer", "minimum": 1, "maximum": maxPage,
					"description": "Starts at 1. Keep the same limit for later pages.",
				},
				"limit": map[string]any{
					"type":        "integer",
					"minimum":     1,
					"description": "Messages per page for query, recent or range, capped by the session.",
				},
				"byte_offset": map[string]any{
					"type":        "integer",
					"minimum":     0,
					"description": "Single-ID expand only. Start at byte 0 or the next byte_offset shown.",
				},
				"byte_limit": map[string]any{
					"type": "integer", "minimum": 1,
					"description": "Single-ID expand only. Maximum bytes of text to read.",
				},
			},
		},
	}
}

// Only fixed, public guidance belongs in this error. It reaches the model and SSE.
type recallInputError string

func (e recallInputError) Error() string {
	return "Invalid recall arguments: " + string(e)
}

type recallRequest struct {
	Query      string   `json:"query"`
	Expand     []string `json:"expand"`
	Range      []string `json:"range"`
	Recent     bool     `json:"recent"`
	Page       int      `json:"page"`
	Limit      *int     `json:"limit"`
	ByteOffset *int     `json:"byte_offset"`
	ByteLimit  *int     `json:"byte_limit"`
}

func parseRecall(args string) (recallRequest, error) {
	// Some clients group the search limit under options.
	var wire struct {
		recallRequest

		Options *struct {
			Limit *int `json:"limit"`
		} `json:"options"`
	}

	wire.Page = 1
	dec := json.NewDecoder(strings.NewReader(args))
	dec.DisallowUnknownFields()

	if !json.Valid([]byte(args)) || dec.Decode(&wire) != nil {
		return recallRequest{}, recallInputError(
			`use top-level {"query":"invoice"}, {"recent":true}, {"expand":["id"]} or {"range":["a","b"]}. ` +
				`For expand, use byte_offset and byte_limit instead of offset and limit.`,
		)
	}

	q := wire.recallRequest
	if wire.Options != nil {
		if q.Query == "" || q.Limit != nil || wire.Options.Limit == nil {
			return recallRequest{}, recallInputError("put limit beside query, not under options.")
		}

		q.Limit = wire.Options.Limit
	}

	if err := q.validate(); err != nil {
		return recallRequest{}, err
	}

	return q, nil
}

func (q recallRequest) validate() error {
	modes := 0
	for _, selected := range []bool{q.Query != "", q.Recent, q.Range != nil, q.Expand != nil} {
		if selected {
			modes++
		}
	}

	switch {
	case modes != 1:
		return recallInputError("choose exactly one of query, recent:true, expand or range.")
	case q.Query != "" && (strings.TrimSpace(q.Query) == "" || len(q.Query) > maxQueryBytes):
		return recallInputError("use 1 to 256 bytes of nonblank keywords for query.")
	case q.Range != nil && len(q.Range) != rangeEndpoints:
		return recallInputError("range needs two message IDs, oldest first.")
	case q.Expand != nil && (len(q.Expand) == 0 || len(q.Expand) > maxResults):
		return recallInputError("expand needs 1 to 20 message IDs.")
	}

	return q.validatePagination()
}

func (q recallRequest) validatePagination() error {
	switch {
	case q.Page < 1 || q.Page > maxPage:
		return recallInputError("page must be between 1 and 1000000.")
	case q.Limit != nil && q.Expand != nil:
		return recallInputError("remove limit from expand. Use byte_limit only with a single ID.")
	case q.Limit != nil && *q.Limit < 1:
		return recallInputError("use a positive limit with query, recent or range.")
	case (q.ByteOffset != nil || q.ByteLimit != nil) && len(q.Expand) != 1:
		return recallInputError("byte_offset and byte_limit require exactly one expand ID.")
	case q.ByteOffset != nil && *q.ByteOffset < 0:
		return recallInputError("byte_offset starts at 0.")
	case q.ByteLimit != nil && *q.ByteLimit < 1:
		return recallInputError("byte_limit must be positive.")
	}

	return nil
}

func isRecallResult(record messageRecord) bool {
	return record.Role == provider.RoleTool && record.ToolName == recallName
}

// Do not marshal a message or tool call here: continuation data is private.
func recallText(record messageRecord) string {
	if isRecallResult(record) {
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

	// Reserve room for IDs, tool names and pagination hints even at the smallest cap.
	const minEntryBytes = 192

	budget := r.config.MaxTokens * bytesPerToken

	count := min(r.config.MaxResults, budget/minEntryBytes)
	if q.Limit != nil {
		count = min(count, *q.Limit)
	}

	records := q.selectRecords(r.records)
	keywords := strings.Fields(strings.ToLower(q.Query))
	slices.Sort(keywords)
	keywords = slices.Compact(keywords)

	page, err := q.pageIndices(ctx, records, keywords, count)
	if err != nil {
		return "", err
	}

	if len(page) == 0 {
		if q.Page == 1 && (q.Expand != nil || q.Range != nil) &&
			slices.ContainsFunc(records, isRecallResult) {
			return "Recall can't read earlier recall results. Repeat the original lookup.", nil
		}

		return "No matching session messages.", nil
	}

	const more = "[more: request next page]"

	hasMore := len(page) > count
	if hasMore {
		budget -= len(more)
		page = page[:count]
	}

	pattern := recallPattern(keywords)

	var out strings.Builder
	for i, index := range page {
		m := records[index]
		size := (budget - out.Len()) / (len(page) - i)
		out.WriteString(q.excerpt(m, recallText(m), size, pattern))
	}

	if hasMore {
		out.WriteString(more)
	}

	return out.String(), nil
}

// Bucket indexes, not message bodies, by distinct keyword count. Traverse
// newest first to break ties without sorting the transcript. The extra match
// tells the caller whether to offer another page.
func (q recallRequest) pageIndices(
	ctx context.Context,
	records []messageRecord,
	keywords []string,
	count int,
) ([]int, error) {
	buckets := make([][]int, len(keywords)+1)

	end := q.Page*count + 1
	for i := range records {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("recall canceled: %w", err)
		}

		if q.Recent || len(keywords) > 0 {
			i = len(records) - 1 - i
		}

		text := recallText(records[i])
		if text == "" {
			continue
		}

		score := recallScore(text, keywords)
		if len(keywords) > 0 && score == 0 {
			continue
		}

		if len(buckets[score]) < end {
			buckets[score] = append(buckets[score], i)
		}

		if len(buckets[len(keywords)]) == end {
			break
		}
	}

	skip := (q.Page - 1) * count

	var page []int
	for _, indexes := range slices.Backward(buckets) {
		if skip >= len(indexes) {
			skip -= len(indexes)
			continue
		}

		indexes = indexes[skip:]
		skip = 0

		page = append(page, indexes[:min(len(indexes), count+1-len(page))]...)
		if len(page) > count {
			break
		}
	}

	return page, nil
}

func recallScore(text string, keywords []string) int {
	if len(keywords) == 0 {
		return 0
	}

	lower := strings.ToLower(text)

	score := 0
	for _, word := range keywords {
		if strings.Contains(lower, word) {
			score++
		}
	}

	return score
}

// Locate a match in the original UTF-8 bytes, not the lowercased copy used
// for scoring: case folding can change byte lengths.
func recallPattern(keywords []string) *regexp.Regexp {
	if len(keywords) == 0 {
		return nil
	}

	terms := make([]string, len(keywords))
	for i, word := range keywords {
		terms[i] = regexp.QuoteMeta(word)
	}

	return regexp.MustCompile("(?i)" + strings.Join(terms, "|"))
}

func (q recallRequest) excerpt(
	m messageRecord,
	text string,
	size int,
	pattern *regexp.Regexp,
) string {
	const (
		toolNameBytes = 32
		footerBytes   = 40
	)

	header := fmt.Sprintf("[%s %s %s]\n", m.id, m.Role, prefix(m.ToolName, toolNameBytes))

	n := size - len(header) - footerBytes

	offset := 0
	if q.ByteOffset != nil {
		offset = min(len(text), *q.ByteOffset)
	}

	if pattern != nil && len(text) > n {
		if match := pattern.FindStringIndex(text); match != nil && match[1] > n {
			offset = match[0]
		}
	}

	for offset < len(text) && !utf8.RuneStart(text[offset]) {
		offset++
	}

	if offset > 0 {
		marker := fmt.Sprintf("[from byte_offset: %d]\n", offset)
		header += marker
		n -= len(marker)
	}

	if q.ByteLimit != nil {
		n = min(n, *q.ByteLimit)
	}

	chunk := prefix(text[offset:], n)
	if chunk == "" && offset < len(text) {
		return header + "[increase byte_limit]\n"
	}

	next := offset + len(chunk)
	if next < len(text) {
		return header + chunk + fmt.Sprintf("\n[next byte_offset: %d]\n", next)
	}

	return header + chunk + "\n"
}

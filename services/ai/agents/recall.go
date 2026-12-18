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

	"github.com/google/uuid"
	"github.com/nhost/nhost/services/ai/agents/provider"
	"github.com/nhost/nhost/services/ai/agents/tool"
	"github.com/nhost/nhost/services/ai/hasura"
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

var errRecallRead = errors.New("unable to read session history")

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
	archive *messageArchive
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
	history.recall = &sessionRecall{
		config:  cfg,
		records: history.messages,
		archive: history.archive,
	}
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

	// Preserve input order, including equal endpoints in a single-message range.
	unique := q.Expand[:0]
	for _, id := range q.Expand {
		id = canonicalMessageID(id)
		if !slices.Contains(unique, id) {
			unique = append(unique, id)
		}
	}

	q.Expand = unique
	for i, id := range q.Range {
		q.Range[i] = canonicalMessageID(id)
	}

	return q, nil
}

func canonicalMessageID(id string) string {
	if parsed, err := uuid.Parse(id); err == nil {
		return parsed.String()
	}

	return id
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

	record = record.forHistory()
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

func (r *sessionRecall) expand(ctx context.Context, ids []string) ([]messageRecord, error) {
	found := make(map[string]messageRecord, len(ids))
	for _, m := range r.records {
		if slices.Contains(ids, m.id) {
			found[m.id] = m
		}
	}

	// A single malformed UUID would fail Hasura's entire _in filter. Never
	// send an empty filter either: that would request the whole archive.
	var missing []string
	for _, id := range ids {
		if _, ok := found[id]; !ok && uuid.Validate(id) == nil && !slices.Contains(missing, id) {
			missing = append(missing, id)
		}
	}

	if r.archive != nil && len(missing) != 0 {
		for m, err := range r.archive.scan(ctx, hasura.OrderByAsc, missing, nil) {
			if err != nil {
				return nil, err
			}

			found[m.id] = m
		}
	}

	var records []messageRecord
	for _, id := range ids {
		if m, ok := found[id]; ok {
			records = append(records, m)
		}
	}

	return records, nil
}

type recallPage struct {
	skip     int
	count    int
	records  []messageRecord
	keywords []string
	partial  [][]string
	hidden   bool
}

func (q recallRequest) newPage(count int) *recallPage {
	keywords := strings.Fields(strings.ToLower(q.Query))
	slices.Sort(keywords)
	keywords = slices.Compact(keywords)

	return &recallPage{
		skip:     (q.Page - 1) * count,
		count:    count,
		records:  nil,
		keywords: keywords,
		partial:  make([][]string, len(keywords)),
		hidden:   false,
	}
}

func (p *recallPage) takeRecords(
	ctx context.Context,
	records []messageRecord,
) ([]messageRecord, error) {
	for _, m := range records {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("recall canceled: %w", err)
		}

		if !p.take(m) {
			break
		}
	}

	return p.records, nil
}

func (p *recallPage) take(m messageRecord) bool {
	text := recallText(m)
	if text == "" {
		p.hidden = p.hidden || isRecallResult(m)
		return true
	}

	// Full matches arrive in display order. Lower scores may be displaced
	// by older matches, so keep only IDs, not entire archived messages.
	score := recallScore(text, p.keywords)
	if score < len(p.keywords) {
		if score > 0 && len(p.partial[score]) < p.skip+p.count+1-len(p.records) {
			p.partial[score] = append(p.partial[score], m.id)
		}

		return true
	}

	if p.skip > 0 {
		p.skip--
		return true
	}

	p.records = append(p.records, m)

	return len(p.records) <= p.count
}

func (r *sessionRecall) selectPage(
	ctx context.Context,
	q recallRequest,
	page *recallPage,
) ([]messageRecord, error) {
	if q.Expand != nil {
		records, err := r.expand(ctx, q.Expand)
		if err != nil {
			return nil, err
		}

		return page.takeRecords(ctx, records)
	}

	if q.Range != nil {
		return r.rangePage(ctx, q.Range, page)
	}

	for _, m := range slices.Backward(r.records) {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("recall canceled: %w", err)
		}

		if !page.take(m) {
			return page.records, nil
		}
	}

	if r.archive != nil {
		for m, err := range r.archive.scan(ctx, hasura.OrderByDesc, nil, nil) {
			if err != nil {
				return nil, err
			}

			if !page.take(m) {
				break
			}
		}
	}

	return r.completePage(ctx, page)
}

func (r *sessionRecall) rangePage(
	ctx context.Context,
	ids []string,
	page *recallPage,
) ([]messageRecord, error) {
	start := slices.IndexFunc(r.records, func(m messageRecord) bool { return m.id == ids[0] })

	end := slices.IndexFunc(r.records, func(m messageRecord) bool { return m.id == ids[1] })
	if start >= 0 {
		if end < start {
			return nil, nil
		}

		return page.takeRecords(ctx, r.records[start:end+1])
	}

	if r.archive == nil {
		return nil, nil
	}

	// Validate both endpoints before paging so lookahead can stop the scan
	// without accepting a missing or reversed end.
	bounds, err := r.expand(ctx, ids)
	if err != nil || len(bounds) != len(ids) {
		return nil, err
	}

	// Narrow a local copy, not the checkpoint shared by other recall calls.
	archive := *r.archive
	if end < 0 {
		archive.through = bounds[1].cursor
	}

	first := bounds[0]
	if archive.through.before(first.cursor) {
		return nil, nil
	}

	if !page.take(first) {
		return page.records, nil
	}

	if first.cursor.before(archive.through) {
		for m, err := range archive.scan(ctx, hasura.OrderByAsc, nil, first.cursor) {
			if err != nil {
				return nil, err
			}

			if !page.take(m) {
				return page.records, nil
			}
		}
	}

	return page.takeRecords(ctx, r.records[:end+1])
}

func (r *sessionRecall) Execute(
	ctx context.Context,
	args string,
	logger *slog.Logger,
) (string, error) {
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

	selection := q.newPage(count)

	page, err := r.selectPage(ctx, q, selection)
	if err != nil {
		if r.archive != nil {
			logHistoryFailure(ctx, logger, r.archive.sessionID, "cannot read recall page", err)
		}

		return "", errRecallRead
	}

	if len(page) == 0 {
		if q.Page == 1 && (q.Expand != nil || q.Range != nil) && selection.hidden {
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

	pattern := recallPattern(selection.keywords)

	var out strings.Builder
	for i, m := range page {
		size := (budget - out.Len()) / (len(page) - i)
		out.WriteString(q.excerpt(m, recallText(m), size, pattern))
	}

	if hasMore {
		out.WriteString(more)
	}

	return out.String(), nil
}

// Only fetch the partial matches that made the page, in descending score
// order. The extra match tells the caller whether to offer another page.
func (r *sessionRecall) completePage(
	ctx context.Context,
	page *recallPage,
) ([]messageRecord, error) {
	need := page.count + 1 - len(page.records)
	skip := page.skip

	var ids []string
	for _, bucket := range slices.Backward(page.partial) {
		if skip >= len(bucket) {
			skip -= len(bucket)
			continue
		}

		bucket = bucket[skip:]
		skip = 0

		ids = append(ids, bucket[:min(len(bucket), need-len(ids))]...)
		if len(ids) == need {
			break
		}
	}

	if len(ids) == 0 {
		return page.records, nil
	}

	records, err := r.expand(ctx, ids)
	if err != nil {
		return nil, err
	}

	return append(page.records, records...), nil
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

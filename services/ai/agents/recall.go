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
)

var errRecallRead = errors.New("unable to read session history")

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

	// Leave room for the original request and the continuation. Otherwise
	// even a single archive page can force its own pagination hint out of context.
	const recallShare = 4

	pageBudget := max(minToolLimit, history.budget.limit/recallShare)
	cfg.MaxTokens = min(cfg.MaxTokens, history.budget.toolLimit, pageBudget)
	history.recall = &sessionRecall{
		config:  cfg,
		records: history.messages,
		archive: history.archive,
	}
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
	if text == "" || !matches(text, p.keywords) {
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
	count int,
) ([]messageRecord, error) {
	page := recallPage{
		skip:     (q.Page - 1) * count,
		keywords: strings.Fields(strings.ToLower(q.Query)),
		records:  nil,
		count:    count,
	}
	if q.Expand != nil {
		records, err := r.expand(ctx, q.Expand)
		if err != nil {
			return nil, err
		}

		return page.takeRecords(ctx, records)
	}

	if q.Range != nil {
		return r.rangePage(ctx, q.Range, &page)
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

	return page.records, nil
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

	const (
		minEntryBytes = 192
		hintBytes     = 28
	)

	budget := r.config.MaxTokens * bytesPerToken
	count := min(r.config.MaxResults, budget/minEntryBytes)

	records, err := r.selectPage(ctx, q, count)
	if err != nil {
		if r.archive != nil {
			logHistoryFailure(ctx, logger, r.archive.sessionID, "cannot read recall page", err)
		}

		return "", errRecallRead
	}

	if len(records) == 0 {
		return "No matching session messages.", nil
	}

	var out strings.Builder
	for i, m := range records {
		if i == count {
			out.WriteString("[more: request next page]")
			break
		}

		size := (budget - out.Len() - hintBytes) / (min(count, len(records)) - i)
		out.WriteString(q.excerpt(m, recallText(m), size))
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

package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/nhost/nhost/services/ai/hasura"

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

func (r *sessionRecall) expand(ctx context.Context, ids []string) ([]messageRecord, error) {
	found := make(map[string]messageRecord, len(ids))
	for _, m := range r.records {
		if slices.Contains(ids, m.id) {
			found[m.id] = m
		}
	}

	if r.archive != nil && len(found) < len(ids) {
		for m, err := range r.archive.scan(ctx, true, hasura.OrderByAsc, ids) {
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

// Iterate in display order. Search visits the newest results first and stops
// fetching pages as soon as the requested page and its lookahead are full.
func (r *sessionRecall) ordered(ctx context.Context, search bool) iter.Seq2[messageRecord, error] {
	return func(yield func(messageRecord, error) bool) {
		direction := hasura.OrderByAsc
		if search {
			direction = hasura.OrderByDesc

			for _, m := range slices.Backward(r.records) {
				if !yield(m, nil) {
					return
				}
			}
		}

		if r.archive != nil {
			for m, err := range r.archive.scan(ctx, true, direction, nil) {
				if !yield(m, err) {
					return
				}
			}
		}

		if !search {
			for _, m := range r.records {
				if !yield(m, nil) {
					return
				}
			}
		}
	}
}

type recallPage struct {
	skip     int
	count    int
	records  []messageRecord
	keywords []string
}

func (p *recallPage) take(m messageRecord) bool {
	if len(p.records) > p.count {
		return false
	}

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

		for _, m := range records {
			if !page.take(m) {
				break
			}
		}

		return page.records, nil
	}

	started := q.Range == nil
	for m, err := range r.ordered(ctx, q.Query != "") {
		if err != nil {
			return nil, err
		}

		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("recall canceled: %w", err)
		}

		if !started && m.id != q.Range[0] {
			continue
		}

		started = true

		if !page.take(m) && q.Range == nil {
			return page.records, nil
		}

		if q.Range != nil && m.id == q.Range[1] {
			return page.records, nil
		}
	}

	if q.Range != nil {
		return nil, nil
	}

	return page.records, nil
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

package knowledge

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/nhost/nhost/services/ai/knowledge/index"
)

const (
	autoTableLimit     = 4
	autoRows           = 1000
	autoBytes          = 16 << 20
	autoPage           = 64
	autoPages          = 32
	autoKeywordRows    = 128
	autoKeywordPages   = 4
	autoKeywordTimeout = time.Second
	autoTimeout        = 6 * time.Second
	maxVectorBytes     = 128 << 10
)

// Invalidation can race the last page or an independent native search.
// Discard the whole retired projection without hiding a credentials failure.
func (s *Service) currentAutoRanks(catalog *autoSnapshot, ranks []ranking) []ranking {
	if len(ranks) == 0 || catalog == s.auto.current.Load() {
		return ranks
	}

	for _, rank := range ranks {
		if errors.Is(rank.err, errCredentials) {
			return []ranking{rank}
		}
	}

	return []ranking{{err: errGraphQLUnavailable, partial: false, matches: nil}}
}

func (s *Service) rankAuto(
	ctx context.Context,
	headers http.Header,
	caps *capabilities,
	q searchRequest,
	query *index.Query,
) []ranking {
	if caps.autoErr != nil {
		return []ranking{{err: caps.autoErr, matches: nil, partial: false}}
	}

	tables := autoTables(caps.auto)
	if len(tables) == 0 {
		return nil
	}

	ctx, cancel := context.WithTimeout(ctx, autoTimeout)
	defer cancel()

	// Use inventory order, not goroutine scheduling, to allocate the remaining
	// query embedding slots. Limit fan-out only after caller discovery.
	literal := regexp.MustCompile("(?i)" + regexp.QuoteMeta(q.Query))

	var ranks []ranking
	for i, t := range tables {
		if i == autoTableLimit {
			ranks[0].partial = true
			break
		}

		transfer := s.client.transfer(headers)
		transfer.remaining = autoBytes
		scan := autoScan{
			table:    t,
			query:    query,
			literal:  literal,
			transfer: transfer,
			catalog:  caps.catalog,
			seen:     make(map[string]bool),
			pages:    0,
			rows:     0,
			keywords: ranking{
				matches: make([]match, 0),
				partial: false,
				err:     nil,
			},
			semantic: make([]ranking, len(t.vectors)),
		}

		ranks = append(ranks, s.scanTable(ctx, &scan, q)...)
		if errors.Is(scan.keywords.err, errCredentials) {
			break
		}
	}

	return ranks
}

type autoScan struct {
	table       autoTable
	query       *index.Query
	literal     *regexp.Regexp
	transfer    *transfer
	catalog     *autoSnapshot
	seen        map[string]bool // ID → whether the last visit was in the prefilter.
	pages, rows int
	keywords    ranking
	semantic    []ranking
}

func (s *Service) scanTable(ctx context.Context, scan *autoScan, q searchRequest) []ranking {
	ctx, cancel := context.WithTimeout(ctx, semanticTimeout)
	defer cancel()

	// Look beyond the primary-key window first. Both passes fetch the same
	// projection and rank only the text and vectors actually returned.
	if len(scan.table.ilike) > 0 {
		if err := s.scanRows(ctx, scan, keywordPattern(q.Query)); err != nil {
			if errors.Is(err, errCredentials) {
				scan.keywords.err = err
				return []ranking{scan.keywords}
			}

			scan.keywords.partial = true
		}
	}

	// Keep the ordered pass even for lexical-only roles: a literal can span
	// fields, or match a scalar without a compatible _ilike operator.
	if err := s.scanRows(ctx, scan, ""); err != nil {
		if errors.Is(err, errCredentials) || (scan.rows == 0 && !errors.Is(err, errGraphQLLimit)) {
			scan.keywords.err = err
			return []ranking{scan.keywords}
		}

		scan.keywords.partial = true
	}

	ranks := append([]ranking{scan.keywords}, scan.semantic...)
	for i, rank := range ranks {
		sortMatches(rank.matches)
		ranks[i].matches = rank.matches[:min(q.Limit, len(rank.matches))]
	}

	return ranks
}

func (s *Service) scanRows(ctx context.Context, scan *autoScan, pattern string) error {
	pageLimit, rowLimit := autoPages, autoRows
	where, keys := make(map[string]any), make(map[string]any)
	pageCtx := ctx

	if pattern != "" {
		where["_or"] = scan.table.keywordFilter(pattern)
		pageLimit, rowLimit = autoKeywordPages, autoKeywordRows

		var cancel context.CancelFunc

		pageCtx, cancel = context.WithTimeout(ctx, autoKeywordTimeout)
		defer cancel()
	} else if scan.table.excludeKeys && len(scan.seen) > 0 {
		// Avoid charging matching rows twice when Hasura can exclude them.
		ids := make([]any, 0, len(scan.seen))
		for id := range scan.seen {
			value, _ := keyVariable(scan.table.keyType, id) // Validated by item.
			ids = append(ids, value)
		}

		keys["_nin"] = ids
		where[scan.table.key] = keys
	}

	for scan.pages < pageLimit && scan.rows < rowLimit && pageCtx.Err() == nil {
		if scan.catalog != s.auto.current.Load() {
			scan.keywords.partial = true
			return nil
		}

		scan.pages++

		rows, err := scan.table.page(
			pageCtx,
			scan.transfer,
			where,
			min(autoPage, rowLimit-scan.rows),
		)
		if err != nil {
			return err
		}

		scan.rows += len(rows)

		after := s.visitRows(ctx, scan, rows, pattern != "")
		if after == "" {
			return nil
		}

		keys["_gt"], _ = keyVariable(scan.table.keyType, after)
		where[scan.table.key] = keys
	}

	// The optional prefilter cap alone doesn't imply missing results if the
	// ordered pass can still visit every remaining row.
	if pattern == "" {
		scan.keywords.partial = true
	}

	return nil
}

func (s *Service) visitRows(
	ctx context.Context,
	scan *autoScan,
	rows []autoRow,
	filtered bool,
) string {
	var after string
	for _, values := range rows {
		if ctx.Err() != nil || s.auto.current.Load() != scan.catalog {
			scan.keywords.partial = true
			return ""
		}

		item, err := scan.table.item(values)
		if err != nil {
			scan.keywords.partial = true
			return ""
		}

		if item.ID == "" { // Masked keys sort last.
			return ""
		}

		after = item.ID
		previous, seen := scan.seen[item.ID]

		scan.seen[item.ID] = filtered
		if seen {
			if previous == filtered { // No progress within this pass.
				scan.keywords.partial = true
				return ""
			}

			continue
		}

		if item.Content == "" {
			continue
		}

		scan.keywords.add(autoEmbeddings, item, scan.literal)

		if !scan.table.compatibleKey(values) {
			continue
		}

		for i, src := range scan.table.vectors {
			s.scoreRow(ctx, scan.query, src, values, item, &scan.semantic[i])
		}
	}

	return after
}

// The legacy worker decodes numeric keys through float64 before using them
// in its update. Beyond the safe integer range, a neighboring row can have
// supplied this vector. Stringified bigints stay exact throughout the worker.
func (t autoTable) compatibleKey(values autoRow) bool {
	const maxSafe = 1<<53 - 1

	raw := values.value(t.key)
	if len(raw) == 0 {
		return false
	}

	if t.keyType != "bigint" || raw[0] == '"' {
		return true
	}

	n, err := strconv.ParseInt(string(raw), 10, 64)

	return err == nil && n >= -maxSafe && n <= maxSafe
}

// A null may be a redaction, even for a non-nullable column. Do not use a
// vector if any of the values that the worker serialized is missing. In
// particular, the presence of the vector itself is not evidence of access.
func (s *Service) scoreRow(
	ctx context.Context,
	query *index.Query,
	src autoSource,
	values autoRow,
	item row,
	rank *ranking,
) {
	v := src.vector

	raw := values.value(v.column)
	if len(raw) == 0 {
		return
	}

	for _, input := range src.inputs {
		if !compatibleInput(values.value(input.Name), input.Scalar) {
			return
		}
	}

	if v.outdated != "" {
		flag := values.value(v.outdated)
		if len(flag) == 0 {
			return
		}

		if string(flag) != "false" {
			rank.partial = true
			return
		}
	}

	config := index.Config{Provider: v.provider, Model: v.model, Dimensions: 0}
	if v.dimensions != nil {
		if *v.dimensions <= 0 {
			rank.partial = true
			return
		}

		config.Dimensions = *v.dimensions
	}

	score, ok := query.Score(ctx, s.providers[v.provider], config, parseVector(raw))
	if !ok {
		rank.partial = true
		return
	}

	if score <= 0 {
		return
	}

	end := boundary(item.Content, excerptBytes)
	rank.matches = append(
		rank.matches,
		match{
			result: searchResult{
				citation: item.cite(autoEmbeddings, 0, end),
				Excerpt:  strings.Clone(item.Content[:end]),
			},
			score: score,
		},
	)
}

// Do not treat a malformed projection (for example an object instead of a
// scalar) as a readable input. Hasura may stringify numeric columns.
func compatibleInput(raw json.RawMessage, scalar string) bool {
	if len(raw) == 0 {
		return false
	}

	switch scalar {
	case "Boolean":
		return string(raw) == "true" || string(raw) == "false"
	case "Int", "bigint", "smallint", "Float", "numeric", "float8":
		var n json.Number
		return json.Unmarshal(raw, &n) == nil && n != ""
	default:
		return raw[0] == '"'
	}
}

// Hasura normally returns pgvector's text representation. Also accept an
// array, but never silently turn a null component into zero.
func parseVector(raw json.RawMessage) []float32 {
	if len(raw) == 0 || len(raw) > maxVectorBytes {
		return nil
	}

	if raw[0] == '"' {
		var text string
		if json.Unmarshal(raw, &text) != nil {
			return nil
		}

		raw = []byte(text)
	}

	var vector []float32
	if strings.Contains(string(raw), "null") || json.Unmarshal(raw, &vector) != nil {
		return nil
	}

	return vector
}

package knowledge

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
)

const (
	defaultLimit      = 5
	maxLimit          = 20
	maxQueryBytes     = 256
	maxRows           = 128
	documentPage      = 16
	documentPageBytes = 512 << 10
	documentBackoff   = 4
	memoryPage        = 32
	maxOccurrences    = 32
	excerptBytes      = 512
	excerptLead       = 96
	rankConstant      = 60
)

type searchRequest struct {
	Query   string   `json:"query"`
	Sources []string `json:"source_types"`
	Limit   int      `json:"limit"`
}

func (q searchRequest) valid() bool {
	if q.Query == "" || len(q.Query) > maxQueryBytes || strings.ContainsRune(q.Query, 0) ||
		q.Limit < 1 || q.Limit > maxLimit || len(q.Sources) == 0 {
		return false
	}

	for i, source := range q.Sources {
		if (source != document && source != memory) || slices.Contains(q.Sources[:i], source) {
			return false
		}
	}

	return true
}

type searchResult struct {
	citation

	Excerpt string `json:"excerpt"`
}

type searchResponse struct {
	Results []searchResult `json:"results"`
	Partial bool           `json:"partial"`
}

type match struct {
	result searchResult
	score  float64
}

type ranking struct {
	matches []match
	partial bool
	err     error
}

func (s *Service) search(
	ctx context.Context,
	headers http.Header,
	q searchRequest,
) (*searchResponse, error) {
	caps, err := s.discover(ctx, headers)
	if err != nil {
		return nil, err
	}

	// At most two independent scans; a slow source must not starve the other.
	var wg sync.WaitGroup

	ranks := make([]ranking, len(q.Sources))
	for i, source := range q.Sources {
		a := caps.sources[source]
		if !a.search {
			continue
		}

		wg.Go(func() {
			n := nativeSource{access: a, transfer: s.client.transfer(headers)}
			ranks[i] = n.scan(ctx, source, q)
		})
	}

	wg.Wait()

	return merge(ranks, q.Limit)
}

type nativePages struct {
	nativeSource

	pattern   string
	documents bool
	size      int
}

// Shrink document batches at the same cursor and keep the smaller size for
// the rest of the scan. At most two discarded 512 KiB probes (16 → 4 → 1)
// leave room for a single 1 MiB document escaped to 6 MiB in JSON.
func (p *nativePages) next(ctx context.Context, after string, remaining int) ([]row, error) {
	for {
		limit := min(p.size, remaining)
		batch := p.documents && limit > 1

		budget := int64(graphqlResponseLimit)
		if batch {
			budget = documentPageBytes
		}

		rows, err := p.page(ctx, after, limit, budget)
		if !batch || !errors.Is(err, errGraphQLLimit) || p.transfer.remaining <= 0 ||
			ctx.Err() != nil {
			return rows, err
		}

		p.size = max(1, limit/documentBackoff)
	}
}

func (p *nativePages) page(
	ctx context.Context,
	after string,
	limit int,
	budget int64,
) ([]row, error) {
	where := map[string]any{"content": map[string]string{"_ilike": p.pattern}}
	if after != "" {
		where["id"] = map[string]string{"_gt": after}
	}

	query := fmt.Sprintf(`query KnowledgeSearch($where:%s_bool_exp!, $limit:Int!) {
  rows: %s(where:$where, order_by:{id:asc}, limit:$limit) { id content }
}`, p.table.list, p.table.list)

	variables := map[string]any{"where": where, "limit": limit}

	data, err := p.transfer.executeLimited(ctx, query, variables, budget)
	if err != nil {
		return nil, err
	}

	var page struct {
		Rows []row `json:"rows"`
	}
	if json.Unmarshal(data, &page) != nil || page.Rows == nil || len(page.Rows) > limit {
		return nil, errGraphQLUnavailable
	}

	for _, r := range page.Rows {
		if r.ID != "" && (!validID(r.ID) || r.ID <= after) {
			return nil, errGraphQLUnavailable
		}

		after = r.ID
	}

	return page.Rows, nil
}

func (n nativeSource) scan(ctx context.Context, source string, q searchRequest) ranking {
	escape := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

	pages := nativePages{
		nativeSource: n,
		pattern:      "%" + escape.Replace(q.Query) + "%",
		documents:    source == document,
		size:         memoryPage,
	}
	if pages.documents {
		pages.size = documentPage
	}

	literal := regexp.MustCompile("(?i)" + regexp.QuoteMeta(q.Query))
	rank := ranking{matches: make([]match, 0), partial: false, err: nil}

	cursor := ""
	for scanned := 0; ; {
		if scanned >= maxRows {
			rank.partial = true
			break
		}

		rows, err := pages.next(ctx, cursor, maxRows-scanned)
		if err != nil {
			if errors.Is(err, errCredentials) ||
				(scanned == 0 && !errors.Is(err, errGraphQLLimit)) {
				rank.err = err
				return rank
			}

			rank.partial = true

			break
		}

		if len(rows) == 0 {
			break
		}

		for _, r := range rows {
			if r.ID != "" && r.Content != "" {
				rank.add(source, r, literal)
			}
		}

		scanned += len(rows)

		cursor = rows[len(rows)-1].ID
		if cursor == "" { // Redacted IDs sort last in ascending order.
			break
		}
	}

	sortMatches(rank.matches)
	rank.matches = rank.matches[:min(q.Limit, len(rank.matches))]

	items := make([]*citation, len(rank.matches))
	for i := range rank.matches {
		items[i] = &rank.matches[i].result.citation
	}

	rank.err = n.enrich(ctx, items)

	return rank
}

func (rank *ranking) add(source string, r row, literal *regexp.Regexp) {
	// The predicate is just a prefilter. Score and excerpt only the actual
	// field values returned to this caller, including conditional masking.
	hits := literal.FindAllStringIndex(r.Content, maxOccurrences)
	if len(hits) == 0 {
		return
	}

	start := boundary(r.Content, max(0, hits[0][0]-excerptLead))
	end := boundary(r.Content, start+excerptBytes)
	rank.matches = append(rank.matches, match{
		result: searchResult{citation: r.cite(source, start, end), Excerpt: r.Content[start:end]},
		score:  float64(len(hits)),
	})
}

func sortMatches(matches []match) {
	slices.SortFunc(matches, func(a, b match) int {
		return cmp.Or(cmp.Compare(b.score, a.score), cmp.Compare(a.result.Source, b.result.Source),
			cmp.Compare(a.result.Ref.ID, b.result.Ref.ID))
	})
}

// Reciprocal ranks keep source-specific score scales independent. A nil
// ranking means the caller had no search root, not a failed/partial scan.
func merge(ranks []ranking, limit int) (*searchResponse, error) {
	out := &searchResponse{Results: make([]searchResult, 0, limit), Partial: false}
	byRef := make(map[reference]int)

	var (
		combined          []match
		failed, succeeded bool
	)
	for _, rank := range ranks {
		if errors.Is(rank.err, errCredentials) {
			return nil, errCredentials
		}

		if rank.err != nil {
			failed = true
			continue
		}

		succeeded = succeeded || rank.matches != nil

		out.Partial = out.Partial || rank.partial
		for i, item := range rank.matches {
			item.score = 1 / float64(rankConstant+i+1)
			if j, found := byRef[item.result.Ref]; found {
				combined[j].score += item.score
				continue
			}

			byRef[item.result.Ref] = len(combined)
			combined = append(combined, item)
		}
	}

	if failed && !succeeded {
		return nil, errGraphQLUnavailable
	}

	out.Partial = out.Partial || failed

	sortMatches(combined)

	for _, item := range combined[:min(limit, len(combined))] {
		out.Results = append(out.Results, item.result)
	}

	return out, nil
}

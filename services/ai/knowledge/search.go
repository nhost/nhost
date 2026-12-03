package knowledge

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/blevesearch/bleve/v2"
	"github.com/blevesearch/bleve/v2/search/query"
)

var (
	errSearchQuery = errors.New("query is required")
	errResultLimit = errors.New("search limit must be positive")
)

// Results lists passages in rank order for each search method.
type Results struct {
	Keyword  []Chunk `json:"keyword"`
	Semantic []Chunk `json:"semantic"`
	Hybrid   []Chunk `json:"hybrid"`
}

type ranking struct {
	chunk int
	exact int
	score float64
}

// Search ranks matching chunks by keyword, vector similarity, and their combined ranks.
// Keyword and hybrid rankings prioritize the number of exact identifier matches;
// bare numbers are not identifiers. Within each exact-match tier, hybrid results
// use reciprocal rank fusion of the keyword and semantic rankings.
func (index *Index) Search(ctx context.Context, text string, limit int) (Results, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return Results{}, errSearchQuery
	}

	if limit <= 0 {
		return Results{}, errResultLimit
	}

	keywords, err := index.keywordSearch(ctx, text)
	if err != nil {
		return Results{}, err
	}

	vector, err := embed(ctx, index.embedder, index.model, text, len(index.chunks[0].vector))
	if err != nil {
		return Results{}, fmt.Errorf("embedding search query: %w", err)
	}

	semantic := index.semanticSearch(vector)
	hybrid := combineRanks(keywords, semantic)

	return Results{
		Keyword:  index.results(keywords, limit),
		Semantic: index.results(semantic, limit),
		Hybrid:   index.results(hybrid, limit),
	}, nil
}

func (index *Index) keywordSearch(ctx context.Context, text string) ([]ranking, error) {
	terms := identifiers(text)
	request := bleve.NewSearchRequestOptions(keywordQuery(text, terms), len(index.chunks), 0, false)

	result, err := index.keywords.SearchInContext(ctx, request)
	if err != nil {
		return nil, fmt.Errorf("searching keywords: %w", err)
	}

	ranks := make([]ranking, 0, len(result.Hits))
	for _, hit := range result.Hits {
		position, err := strconv.Atoi(hit.ID)
		if err != nil {
			return nil, fmt.Errorf("reading keyword result ID: %w", err)
		}

		exact := 0
		for _, term := range terms {
			if _, ok := slices.BinarySearch(index.chunks[position].identifiers, term); ok {
				exact++
			}
		}

		ranks = append(ranks, ranking{chunk: position, exact: exact, score: hit.Score})
	}

	slices.SortFunc(ranks, compareRanks)

	return ranks, nil
}

func keywordQuery(text string, terms []string) *query.DisjunctionQuery {
	const (
		phraseBoost  = 5
		headingBoost = 2
	)

	phrase := bleve.NewMatchPhraseQuery(text)
	phrase.SetField("text")
	phrase.SetBoost(phraseBoost)

	content := bleve.NewMatchQuery(text)
	content.SetField("text")

	heading := bleve.NewMatchQuery(text)
	heading.SetField("heading")
	heading.SetBoost(headingBoost)

	queries := slices.Grow([]query.Query{phrase, content, heading}, len(terms))
	for _, term := range terms {
		literal := bleve.NewTermQuery(term)
		literal.SetField("identifiers")
		queries = append(queries, literal)
	}

	return bleve.NewDisjunctionQuery(queries...)
}

func identifiers(text string) []string {
	const separators = "-_/."

	tokens := strings.FieldsFunc(strings.ToLower(text), func(value rune) bool {
		return !unicode.IsLetter(value) && !unicode.IsDigit(value) &&
			!strings.ContainsRune(separators, value)
	})
	terms := tokens[:0]

	for _, token := range tokens {
		term := strings.Trim(token, separators)
		if strings.ContainsAny(term, "-_/.0123456789") && strings.Trim(term, "0123456789") != "" {
			terms = append(terms, term)
		}
	}

	slices.Sort(terms)

	return slices.Compact(terms)
}

func (index *Index) semanticSearch(vector []float64) []ranking {
	ranks := make([]ranking, len(index.chunks))
	for i, chunk := range index.chunks {
		score := 0.0
		for dimension, value := range vector {
			score += value * chunk.vector[dimension]
		}

		ranks[i] = ranking{chunk: i, exact: 0, score: score}
	}

	slices.SortFunc(ranks, compareRanks)

	return ranks
}

func combineRanks(keyword, semantic []ranking) []ranking {
	// Reciprocal ranks combine the signals without comparing their raw scores.
	const rankOffset = 60

	combined := make([]ranking, len(semantic))
	for position, result := range semantic {
		combined[result.chunk] = ranking{
			chunk: result.chunk,
			exact: 0,
			score: 1 / float64(rankOffset+position+1),
		}
	}

	for position, result := range keyword {
		combined[result.chunk].score += 1 / float64(rankOffset+position+1)
		combined[result.chunk].exact = result.exact
	}

	slices.SortFunc(combined, compareRanks)

	return combined
}

func compareRanks(left, right ranking) int {
	return cmp.Or(
		cmp.Compare(right.exact, left.exact),
		cmp.Compare(right.score, left.score),
		cmp.Compare(left.chunk, right.chunk),
	)
}

func (index *Index) results(ranks []ranking, limit int) []Chunk {
	selected := ranks[:min(len(ranks), limit)]
	chunks := make([]Chunk, len(selected))

	for i, rank := range selected {
		chunks[i] = index.chunks[rank.chunk].chunk
	}

	return chunks
}

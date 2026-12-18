package index

import (
	"context"
	"crypto/sha256"
	"math"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	queryTimeout   = 2 * time.Second
	maxQuerySpaces = 3
)

// Query shares lazy query embeddings and one immutable, bounded snapshot
// across a request. It never consults PostgreSQL.
type Query struct {
	index  *Index
	view   *snapshot
	text   string
	mu     sync.Mutex
	spaces map[Config]*queryVector
}

type queryVector struct {
	once   sync.Once
	vector []float32
}

// Query prepares a request-local scorer. A nil index supports only external
// vectors. Reserve a slot for an active managed index before scans race.
func (i *Index) Query(text string) *Query {
	var q Query

	q.index, q.text = i, text

	q.spaces = make(map[Config]*queryVector)
	if i != nil {
		q.view = i.current.Load()
		if q.view != nil {
			q.spaces[i.config] = new(queryVector)
		}
	}

	return &q
}

// Current reports whether the replica still serves the captured generation.
func (q *Query) Current() bool {
	if q.view == nil {
		return false
	}

	active := q.index.current.Load()

	return active != nil && active.generation == q.view.generation
}

func (q *Query) embedding(ctx context.Context, provider generator, config Config) []float32 {
	q.mu.Lock()

	space := q.spaces[config]
	if space == nil && len(q.spaces) < maxQuerySpaces {
		space = new(queryVector)
		q.spaces[config] = space
	}
	q.mu.Unlock()

	if space == nil {
		return nil
	}

	space.once.Do(func() {
		ctx, cancel := context.WithTimeout(ctx, queryTimeout)
		defer cancel()
		// Cache failures too. Provider errors may contain private text.
		if v, err := embed(ctx, provider, config, q.text); err == nil && ctx.Err() == nil {
			space.vector = v
		}
	})

	return space.vector
}

// Score compares a caller-visible auto-embedding to the query. Zero dimensions
// requests the provider default, a distinct space from an explicit size.
func (q *Query) Score(
	ctx context.Context,
	provider generator,
	config Config,
	vector []float32,
) (float64, bool) {
	if provider == nil || config.Provider == "" || strings.TrimSpace(config.Model) == "" ||
		len(config.Model) > maxModelBytes || config.Dimensions < 0 ||
		(config.Dimensions != 0 && config.Dimensions != int64(len(vector))) ||
		len(vector) > maxDimensions || ctx.Err() != nil {
		return 0, false
	}

	if _, ok := cosine(vector, vector); !ok {
		return 0, false
	}

	query := q.embedding(ctx, provider, config)
	if ctx.Err() != nil {
		return 0, false
	}

	return cosine(query, vector)
}

// Best scores only passages matching the caller's complete, readable parent.
// A false result means coverage is incomplete, not that the text is unrelated.
func (q *Query) Best(
	ctx context.Context,
	source, id string,
	version int64,
	content string,
) (int, int, float64, bool) {
	if ctx.Err() != nil || version < 1 || content == "" || !q.Current() {
		return 0, 0, 0, false
	}

	key := parent{id: id, version: version, digest: sha256.Sum256([]byte(content))}

	passages := q.view.lookup(source, key)
	if len(passages) == 0 {
		return 0, 0, 0, false
	}

	vector := q.embedding(ctx, q.index.provider, q.index.config)
	if vector == nil || !q.Current() {
		return 0, 0, 0, false
	}

	return bestPassage(ctx, content, passages, vector)
}

func bestPassage(
	ctx context.Context,
	content string,
	passages []Passage,
	query []float32,
) (int, int, float64, bool) {
	var start, end, covered int

	best := math.Inf(-1)

	for _, p := range passages {
		if ctx.Err() != nil || p.Start < 0 || p.Start > covered || p.End <= covered ||
			p.End > len(content) || !utf8.RuneStart(content[p.Start]) ||
			(p.End < len(content) && !utf8.RuneStart(content[p.End])) {
			return 0, 0, 0, false
		}

		score, ok := cosine(query, p.Vector)
		if !ok {
			return 0, 0, 0, false
		}

		if score > best {
			start, end, best = p.Start, p.End, score
		}

		covered = p.End
	}

	return start, end, best, covered == len(content)
}

func cosine(a, b []float32) (float64, bool) {
	if len(a) != len(b) {
		return 0, false
	}

	// Accumulate in float64 so even the largest finite float32 values fit.
	var dot, aa, bb float64
	for j, v := range a {
		x, y := float64(v), float64(b[j])
		dot += x * y
		aa += x * x
		bb += y * y
	}

	score := dot / math.Sqrt(aa*bb)

	return score, !math.IsNaN(score) && !math.IsInf(score, 0)
}

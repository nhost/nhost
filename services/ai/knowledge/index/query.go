package index

import (
	"context"
	"crypto/sha256"
	"math"
	"sync"
	"time"
	"unicode/utf8"
)

const queryTimeout = 2 * time.Second

// Query shares one lazy query embedding and one immutable, bounded snapshot
// across the caller's document and memory scans. It never consults PostgreSQL.
type Query struct {
	index  *Index
	view   *snapshot
	text   string
	once   sync.Once
	vector []float32
}

// Query prepares a request-local scorer. Merely creating it sends no text.
func (i *Index) Query(text string) *Query {
	return &Query{index: i, view: i.current.Load(), text: text, once: sync.Once{}, vector: nil}
}

// Current reports whether the replica still serves the captured generation.
func (q *Query) Current() bool {
	active := q.index.current.Load()
	return active != nil && q.view != nil && active.generation == q.view.generation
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

	q.once.Do(func() {
		ctx, cancel := context.WithTimeout(ctx, queryTimeout)
		defer cancel()

		// Provider errors can contain the query. Only report missing coverage.
		if vector, err := q.index.embed(ctx, q.text); err == nil && ctx.Err() == nil {
			q.vector = vector
		}
	})

	if q.vector == nil || !q.Current() {
		return 0, 0, 0, false
	}

	return bestPassage(ctx, content, passages, q.vector)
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

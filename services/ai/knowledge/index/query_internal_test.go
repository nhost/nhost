package index

import (
	"context"
	"math"
	"testing"
)

func TestBestPassage(t *testing.T) {
	t.Parallel()

	const content = "a🔵bc"

	first := Passage{Start: 0, End: 6, Vector: []float32{100, 100}}
	last := Passage{Start: 5, End: 7, Vector: []float32{1, 0}}
	whole := func(v ...float32) []Passage {
		return []Passage{{Start: 0, End: len(content), Vector: v}}
	}

	tests := []struct {
		name       string
		passages   []Passage
		canceled   bool
		start, end int
		score      float64
	}{
		{
			name:     "cosine not dot product",
			passages: []Passage{first, last},
			start:    5,
			end:      7,
			score:    1,
		},
		{
			name:     "earliest tie",
			passages: []Passage{{Start: 0, End: 6, Vector: last.Vector}, last},
			end:      6,
			score:    1,
		},
		{name: "negative", passages: whole(-3, 4), end: 7, score: -0.6},
		{name: "orthogonal", passages: whole(0, 1), end: 7},
		{name: "finite extremes", passages: whole(math.MaxFloat32, 0), end: 7, score: 1},
		{name: "missing tail", passages: []Passage{first}},
		{name: "missing prefix", passages: []Passage{last}},
		{name: "split rune", passages: []Passage{first, {Start: 3, End: 7, Vector: last.Vector}}},
		{name: "beyond text", passages: []Passage{{Start: 0, End: 8, Vector: last.Vector}}},
		{name: "wrong dimensions", passages: whole(1)},
		{name: "zero vector", passages: whole(0, 0)},
		{name: "non-finite vector", passages: whole(1, float32(math.NaN()))},
		{name: "expired", passages: whole(1, 0), canceled: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			if tt.canceled {
				cancel()
			}

			start, end, score, ok := bestPassage(ctx, content, tt.passages, []float32{1, 0})
			if ok != (tt.end > 0) ||
				ok && (start != tt.start || end != tt.end || math.Abs(score-tt.score) > 1e-10) {
				t.Fatalf("bestPassage: %d..%d, score %f, ok %t", start, end, score, ok)
			}
		})
	}
}

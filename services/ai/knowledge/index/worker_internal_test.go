package index

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestKnowledgeIndexChunking(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		content string
	}{
		{"short", "a"},
		{"boundary", strings.Repeat("x", chunkBytes)},
		{"one extra", strings.Repeat("x", chunkBytes+1)},
		{"multibyte", strings.Repeat("€🌍", 900)},
		{"maximum", strings.Repeat("a", 1<<20)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			content := tt.content

			var end int
			for start := 0; start < len(content); {
				j := job{
					start: start,
					size:  len(content),
					input: []byte(content[start:min(len(content), start+chunkBytes)]),
				}

				text, next := j.window()
				if next <= start || !utf8.ValidString(text) || len(text) > chunkBytes ||
					text != content[start:start+len(text)] {
					t.Fatalf("invalid window %d..%d next %d", start, start+len(text), next)
				}

				end = start + len(text)
				if end < len(content) &&
					(end-next > overlapBytes || end-next <= overlapBytes-utf8.UTFMax) {
					t.Fatalf("unexpected overlap %d", end-next)
				}

				start = next
			}

			if end != len(content) {
				t.Fatal("incomplete document")
			}
		})
	}
}

type fixedVector []float64

func (v fixedVector) EmbeddingsGenerate(
	context.Context,
	string,
	string,
	*int64,
) ([]float64, error) {
	return v, nil
}

func TestKnowledgeIndexValidateEmbedding(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		vector fixedVector
		valid  bool
	}{
		{"valid", fixedVector{1, -0.5}, true},
		{"short", fixedVector{1}, false},
		{"long", fixedVector{1, 2, 3}, false},
		{"nan", fixedVector{math.NaN(), 1}, false},
		{"infinite", fixedVector{1, math.Inf(-1)}, false},
		{"overflow", fixedVector{math.MaxFloat64, 1}, false},
		{"zero", fixedVector{0, 0}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			w := &Index{config: Config{Dimensions: 2}, provider: tt.vector}

			_, err := w.embed(t.Context(), "chunk")
			if errors.Is(err, errEmbedding) == tt.valid {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestKnowledgeIndexSnapshotLimit(t *testing.T) {
	t.Parallel()

	for dims := int64(1); dims <= maxDimensions; dims++ {
		limits := passageLimits(dims)
		limit := limits["document"] + limits["memory"]

		const progress = chunkBytes - overlapBytes - utf8.UTFMax
		if limit > maxPassages || limit*(passageOverhead+dims*floatBytes) > snapshotBytes ||
			limits["document"]*progress < 1<<20 || limits["memory"]*progress < 8<<10 {
			t.Fatalf("budget invalid at %d dimensions: %v", dims, limits)
		}
	}
}

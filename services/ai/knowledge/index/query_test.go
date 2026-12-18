package index_test

import (
	"context"
	"fmt"
	"math"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nhost/nhost/services/ai/knowledge/index"
	"github.com/nhost/nhost/services/ai/knowledge/index/mock"
	"go.uber.org/mock/gomock"
)

func TestKnowledgeEmbeddingSpaces(t *testing.T) {
	t.Parallel()
	ctrl := gomock.NewController(t)
	a, b := mock.NewMockgenerator(ctrl), mock.NewMockgenerator(ctrl)
	a.EXPECT().
		EmbeddingsGenerate(gomock.Any(), "query", "first", new(int64(2))).
		Return([]float64{1, 0}, nil)
	a.EXPECT().EmbeddingsGenerate(gomock.Any(), "query", "first", nil).Return([]float64{0, 1}, nil)
	b.EXPECT().
		EmbeddingsGenerate(gomock.Any(), "query", "first", new(int64(2))).
		Return([]float64{-1, 0}, nil)

	var disabled *index.Index

	q := disabled.Query("query")

	tests := []struct {
		provider, model string
		dimensions      int64
		want            float64
		valid           bool
	}{
		{"a", "first", 2, 0.6, true},
		{"a", "first", 0, 0.8, true},
		{"b", "first", 2, -0.6, true},
		{"a", "second", 2, 0, false},
		{"a", "first", 2, 0.6, true},
	}
	for _, tt := range tests {
		provider := a
		if tt.provider == "b" {
			provider = b
		}

		score, ok := q.Score(
			t.Context(),
			provider,
			index.Config{Provider: tt.provider, Model: tt.model, Dimensions: tt.dimensions},
			[]float32{3, 4},
		)
		if ok != tt.valid || math.Abs(score-tt.want) > 1e-10 {
			t.Fatalf("unexpected score for %+v: %v, %t", tt, score, ok)
		}
	}
}

func TestKnowledgeEmbeddingTimeout(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		provider := mock.NewMockgenerator(gomock.NewController(t))
		provider.EXPECT().
			EmbeddingsGenerate(gomock.Any(), "query", "model", new(int64(2))).
			DoAndReturn(func(ctx context.Context, _ string, _ string, _ *int64) ([]float64, error) {
				<-ctx.Done()
				return nil, fmt.Errorf("private: %w", ctx.Err())
			})

		config := index.Config{Provider: "example", Model: "model", Dimensions: 2}

		var disabled *index.Index

		q := disabled.Query("query")
		start := time.Now()

		for _, v := range [][]float32{nil, {1}, {0, 0}, {float32(math.Inf(1)), 1}, {3, 4}, {1, 0}} {
			if _, ok := q.Score(t.Context(), provider, config, v); ok {
				t.Fatal("scored incompatible or unavailable vector")
			}
		}

		if time.Since(start) != 2*time.Second {
			t.Fatal("failed query embedding retried or unbounded")
		}
	})
}

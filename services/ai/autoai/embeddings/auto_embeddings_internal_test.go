package embeddings

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"testing"

	"github.com/nhost/nhost/services/ai/hasura"
)

type fakeHasura struct {
	SynchWorkerHasuraClient

	queries, mutations int
}

func (f *fakeHasura) RawQuery(_ context.Context, query string, _ map[string]any, res any) error {
	if query != "query" {
		f.mutations++
		return nil
	}

	f.queries++

	if err := json.Unmarshal([]byte(`{"data":{"rows":[{"id":1}]}}`), res); err != nil {
		return fmt.Errorf("decoding test rows: %w", err)
	}

	return nil
}

type generatorFunc func(ctx context.Context, input, model string, dimensions *int64) ([]float64, error)

func (f generatorFunc) EmbeddingsGenerate(
	ctx context.Context,
	input, model string,
	dimensions *int64,
) ([]float64, error) {
	return f(ctx, input, model, dimensions)
}

func TestRunSelectsProvider(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name          string
		provider      string
		wantMutations int
	}{
		{name: "configured provider", provider: "openai", wantMutations: 1},
		{name: "unconfigured provider is skipped", provider: "voyage", wantMutations: 0},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			client := &fakeHasura{SynchWorkerHasuraClient: nil, queries: 0, mutations: 0}
			providers := map[string]EmbeddingsGenerator{
				"openai": generatorFunc(func(
					_ context.Context,
					_, model string,
					dimensions *int64,
				) ([]float64, error) {
					if model != "text-embedding-3-small" || dimensions == nil ||
						*dimensions != 512 {
						t.Errorf(
							"model/dimensions = %q/%v, want text-embedding-3-small/512",
							model,
							dimensions,
						)
					}

					return []float64{0.25}, nil
				}),
			}
			process := New(0, client, providers, slog.New(slog.DiscardHandler))

			query, mutation := "query", "mutation"
			process.run(t.Context(), &hasura.AiAutoEmbeddingsConfigurationFragment{
				ID:         "id",
				Name:       "documents",
				SchemaName: "public",
				TableName:  "documents",
				ColumnName: "embedding",
				Model:      "text-embedding-3-small",
				Query:      &query,
				Mutation:   &mutation,
				LastRun:    nil,
				Provider:   testCase.provider,
				Dimensions: new(int64(512)),
			}, slog.New(slog.DiscardHandler))

			if client.mutations != testCase.wantMutations {
				t.Errorf("mutations = %d, want %d", client.mutations, testCase.wantMutations)
			}
		})
	}
}

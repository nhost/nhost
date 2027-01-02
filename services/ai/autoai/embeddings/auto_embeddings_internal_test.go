package embeddings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/gqlgo/gqlgenc/clientv2"
	"github.com/nhost/nhost/services/ai/hasura"
)

var errTestGetJobs = errors.New("failed to fetch jobs")

type fakeHasura struct {
	SynchWorkerHasuraClient

	response   string
	queries    int
	mutations  int
	mutatedIDs []float64
	getJobsFn  func(ctx context.Context) (*hasura.GetAiAutoEmbeddingsConfigurations, error)
}

func (f *fakeHasura) GetAiAutoEmbeddingsConfigurations(
	ctx context.Context,
	_ *hasura.AiAutoEmbeddingsConfigurationBoolExp,
	_ ...clientv2.RequestInterceptor,
) (*hasura.GetAiAutoEmbeddingsConfigurations, error) {
	return f.getJobsFn(ctx)
}

func (f *fakeHasura) RawQuery(
	_ context.Context,
	query string,
	vars map[string]any,
	res any,
) error {
	if query != "query" {
		f.mutations++

		if id, ok := vars["id"].(float64); ok {
			f.mutatedIDs = append(f.mutatedIDs, id)
		}

		return nil
	}

	f.queries++

	payload := f.response
	if payload == "" {
		payload = `{"data":{"rows":[{"id":1}]}}`
	}

	if err := json.Unmarshal([]byte(payload), res); err != nil {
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
		wantQueries   int
		wantMutations int
	}{
		{name: "configured provider", provider: "openai", wantQueries: 1, wantMutations: 1},
		{
			name:          "unconfigured provider is skipped",
			provider:      "voyage",
			wantQueries:   0,
			wantMutations: 0,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			client := &fakeHasura{}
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

			if client.queries != testCase.wantQueries {
				t.Errorf("queries = %d, want %d", client.queries, testCase.wantQueries)
			}

			if client.mutations != testCase.wantMutations {
				t.Errorf("mutations = %d, want %d", client.mutations, testCase.wantMutations)
			}
		})
	}
}

func TestRunQueriesOncePerBatch(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name     string
		response string
		wantIDs  []float64
	}{
		{
			name:     "single row",
			response: `{"data":{"rows":[{"id":1,"text":"a"}]}}`,
			wantIDs:  []float64{1},
		},
		{
			name:     "multiple rows",
			response: `{"data":{"rows":[{"id":1,"text":"a"},{"id":2,"text":"b"},{"id":3,"text":"c"}]}}`,
			wantIDs:  []float64{1, 2, 3},
		},
		{
			name:     "multiple result sets",
			response: `{"data":{"first":[{"id":1}],"second":[{"id":2},{"id":3}]}}`,
			wantIDs:  []float64{1, 2, 3},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			client := &fakeHasura{response: testCase.response}
			providers := map[string]EmbeddingsGenerator{
				"openai": generatorFunc(func(
					_ context.Context,
					_, _ string,
					_ *int64,
				) ([]float64, error) {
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
				Provider:   "openai",
			}, slog.New(slog.DiscardHandler))

			if client.queries != 1 {
				t.Errorf("queries = %d, want 1", client.queries)
			}

			if client.mutations != len(testCase.wantIDs) {
				t.Errorf("mutations = %d, want %d", client.mutations, len(testCase.wantIDs))
			}

			slices.Sort(client.mutatedIDs)

			if diff := cmp.Diff(testCase.wantIDs, client.mutatedIDs); diff != "" {
				t.Errorf("mutated IDs mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestRunSkipsJobsWhenGetJobsFails(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	query, mutation := "query", "mutation"
	client := &fakeHasura{
		getJobsFn: func(_ context.Context) (*hasura.GetAiAutoEmbeddingsConfigurations, error) {
			cancel()

			return &hasura.GetAiAutoEmbeddingsConfigurations{
				AiAutoEmbeddingsConfigurations: []*hasura.AiAutoEmbeddingsConfigurationFragment{
					{
						ID:       "id",
						Name:     "documents",
						Query:    &query,
						Mutation: &mutation,
						Provider: "openai",
					},
				},
			}, errTestGetJobs
		},
	}
	providers := map[string]EmbeddingsGenerator{
		"openai": generatorFunc(func(
			_ context.Context,
			_, _ string,
			_ *int64,
		) ([]float64, error) {
			return []float64{0.25}, nil
		}),
	}

	process := New(time.Millisecond, client, providers, slog.New(slog.DiscardHandler))
	process.Run(ctx)

	if client.queries != 0 {
		t.Errorf("queries = %d, want 0", client.queries)
	}

	if client.mutations != 0 {
		t.Errorf("mutations = %d, want 0", client.mutations)
	}
}

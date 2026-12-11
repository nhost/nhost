package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/nhost/nhost/services/ai/knowledge"
	"github.com/nhost/nhost/services/ai/knowledge/mock"
	oai "github.com/openai/openai-go"
	"github.com/urfave/cli/v2"
	"go.uber.org/mock/gomock"
)

func TestKnowledgeCommandResults(t *testing.T) {
	t.Parallel()

	const (
		passage = "# Storage\n\nUse the download role to read a private file."
		query   = "download role"
		model   = "fixture-model"
	)

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "guide.md"), []byte(passage), 0o600); err != nil {
		t.Fatal(err)
	}

	embeddings := mock.NewMockEmbeddingsGenerator(gomock.NewController(t))
	embeddings.EXPECT().EmbeddingsGenerate(gomock.Any(), passage, model).Return([]float64{1}, nil)
	embeddings.EXPECT().EmbeddingsGenerate(gomock.Any(), query, model).Return([]float64{1}, nil)

	command := CommandKnowledge()
	command.Action = func(ctx *cli.Context) error { return writeKnowledgeResults(ctx, embeddings) }

	var output bytes.Buffer

	app := cli.App{Commands: []*cli.Command{command}, Writer: &output}
	args := []string{
		"ai",
		"knowledge",
		"--dir",
		dir,
		"--query",
		query,
		"--embedding-model",
		model,
		"--limit",
		"1",
	}

	if err := app.RunContext(t.Context(), args); err != nil {
		t.Fatal(err)
	}

	var results knowledge.Results
	if err := json.Unmarshal(output.Bytes(), &results); err != nil {
		t.Fatal(err)
	}

	expected := []knowledge.Chunk{{
		Path: "guide.md", Heading: "Storage", StartLine: 1, EndLine: 3, Text: passage,
	}}
	if diff := cmp.Diff(
		knowledge.Results{Keyword: expected, Semantic: expected, Hybrid: expected},
		results,
	); diff != "" {
		t.Errorf("unexpected command output (-want +got):\n%s", diff)
	}
}

//nolint:paralleltest // cli.App runs mutate the global help command; keep this test and its subtests serial.
func TestRunKnowledge(t *testing.T) {
	const providerBodyMarker = "private-provider-body-marker"

	providerError := &oai.Error{
		StatusCode: http.StatusUnauthorized,
		Request: httptest.NewRequest(
			http.MethodPost,
			"https://provider.invalid/embeddings",
			nil,
		),
		Response: &http.Response{
			StatusCode: http.StatusUnauthorized,
		},
	}
	if err := providerError.UnmarshalJSON(
		[]byte(`{"message":"` + providerBodyMarker + `"}`),
	); err != nil {
		t.Fatal(err)
	}

	wrappedProviderError := fmt.Errorf(
		"outer context: %w",
		fmt.Errorf("inner context: %w", providerError),
	)
	if !strings.Contains(wrappedProviderError.Error(), providerBodyMarker) {
		t.Fatal("provider error fixture must expose the private response body before sanitization")
	}

	plainError := io.ErrUnexpectedEOF

	tests := []struct {
		name        string
		query       string
		limit       int
		apiKey      string
		embedError  error
		wantError   error
		wantMessage string
	}{
		{
			name:        "blank query",
			query:       "",
			limit:       1,
			apiKey:      "fixture-key",
			embedError:  nil,
			wantError:   errKnowledgeSearchInput,
			wantMessage: errKnowledgeSearchInput.Error(),
		},
		{
			name:        "whitespace query",
			query:       " \t ",
			limit:       1,
			apiKey:      "fixture-key",
			embedError:  nil,
			wantError:   errKnowledgeSearchInput,
			wantMessage: errKnowledgeSearchInput.Error(),
		},
		{
			name:        "zero limit",
			query:       "query",
			limit:       0,
			apiKey:      "fixture-key",
			embedError:  nil,
			wantError:   errKnowledgeSearchInput,
			wantMessage: errKnowledgeSearchInput.Error(),
		},
		{
			name:        "negative limit",
			query:       "query",
			limit:       -1,
			apiKey:      "fixture-key",
			embedError:  nil,
			wantError:   errKnowledgeSearchInput,
			wantMessage: errKnowledgeSearchInput.Error(),
		},
		{
			name:        "missing key",
			query:       "query",
			limit:       1,
			apiKey:      "",
			embedError:  nil,
			wantError:   errKnowledgeEmbeddings,
			wantMessage: errKnowledgeEmbeddings.Error(),
		},
		{
			name:        "whitespace key",
			query:       "query",
			limit:       1,
			apiKey:      " \t ",
			embedError:  nil,
			wantError:   errKnowledgeEmbeddings,
			wantMessage: errKnowledgeEmbeddings.Error(),
		},
		{
			name: "provider error", query: "query", limit: 1, apiKey: "fixture-key",
			embedError: wrappedProviderError, wantError: errKnowledgeProvider,
			wantMessage: "embedding provider request failed (HTTP 401)",
		},
		{
			name:        "non-provider error",
			query:       "query",
			limit:       1,
			apiKey:      "fixture-key",
			embedError:  plainError,
			wantError:   plainError,
			wantMessage: "building knowledge index: embedding guide.txt:1: generating embedding: unexpected EOF",
		},
		{
			name: "success with trimmed key", query: "query", limit: 1, apiKey: " fixture-key \t",
			embedError: nil, wantError: nil, wantMessage: "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(
				filepath.Join(dir, "guide.txt"),
				[]byte("passage"),
				0o600,
			); err != nil {
				t.Fatal(err)
			}

			embeddings := mock.NewMockEmbeddingsGenerator(gomock.NewController(t))

			guarded := errors.Is(tt.wantError, errKnowledgeSearchInput) ||
				errors.Is(tt.wantError, errKnowledgeEmbeddings)
			if !guarded {
				embeddings.EXPECT().EmbeddingsGenerate(gomock.Any(), "passage", gomock.Any()).
					Return([]float64{1}, tt.embedError)

				if tt.embedError == nil {
					embeddings.EXPECT().EmbeddingsGenerate(gomock.Any(), tt.query, gomock.Any()).
						Return([]float64{1}, nil)
				}
			}

			command := CommandKnowledge()
			command.Action = func(ctx *cli.Context) error {
				return runKnowledge(
					ctx,
					tt.apiKey,
					func(apiKey string) knowledge.EmbeddingsGenerator {
						if guarded {
							t.Fatal("invalid input must not construct an embedder")
						}

						if apiKey != "fixture-key" {
							t.Fatal("embedder must receive the trimmed key")
						}

						return embeddings
					},
				)
			}

			var output bytes.Buffer

			app := cli.App{Commands: []*cli.Command{command}, Writer: &output}

			err := app.RunContext(t.Context(), []string{
				"ai",
				"knowledge",
				"--dir",
				dir,
				"--query",
				tt.query,
				"--limit",
				strconv.Itoa(tt.limit),
			})
			if !errors.Is(err, tt.wantError) {
				t.Fatalf("expected error identity %v, got %v", tt.wantError, err)
			}

			if err != nil {
				if strings.Contains(err.Error(), providerBodyMarker) {
					t.Fatal("command error exposes private provider response body")
				}

				if diff := cmp.Diff(tt.wantMessage, err.Error()); diff != "" {
					t.Errorf("unexpected error message (-want +got):\n%s", diff)
				}
			}
		})
	}
}

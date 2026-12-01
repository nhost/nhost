package voyage

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	oai "github.com/openai/openai-go"
	"github.com/openai/openai-go/option"
)

type embeddingClientFunc func(
	ctx context.Context,
	params oai.EmbeddingNewParams,
	opts ...option.RequestOption,
) (*oai.CreateEmbeddingResponse, error)

func (f embeddingClientFunc) New(
	ctx context.Context,
	params oai.EmbeddingNewParams,
	opts ...option.RequestOption,
) (*oai.CreateEmbeddingResponse, error) {
	return f(ctx, params, opts...)
}

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func TestEmbeddingsGenerate(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name     string
		response *oai.CreateEmbeddingResponse
		err      error
		want     []float64
		wantErr  error
	}{
		{
			name: "success",
			response: &oai.CreateEmbeddingResponse{
				Data: []oai.Embedding{{Embedding: []float64{0.25, 0.5}}},
			},
			err:     nil,
			want:    []float64{0.25, 0.5},
			wantErr: nil,
		},
		{
			name:     "provider error",
			response: nil,
			err:      io.ErrUnexpectedEOF,
			want:     nil,
			wantErr:  io.ErrUnexpectedEOF,
		},
		{
			name:     "nil response",
			response: nil,
			err:      nil,
			want:     nil,
			wantErr:  errEmptyEmbeddingResponse,
		},
		{
			name:     "no data",
			response: &oai.CreateEmbeddingResponse{},
			err:      nil,
			want:     nil,
			wantErr:  errEmptyEmbeddingResponse,
		},
		{
			name: "empty embedding",
			response: &oai.CreateEmbeddingResponse{
				Data: []oai.Embedding{{Embedding: []float64{}}},
			},
			err:     nil,
			want:    nil,
			wantErr: errEmptyEmbeddingResponse,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			client := &Client{
				embeddings: embeddingClientFunc(func(
					_ context.Context,
					params oai.EmbeddingNewParams,
					_ ...option.RequestOption,
				) (*oai.CreateEmbeddingResponse, error) {
					if params.Model != "model" || params.Input.OfString.Value != "input" {
						t.Errorf(
							"request = %q/%q, want model/input",
							params.Model,
							params.Input.OfString.Value,
						)
					}

					return testCase.response, testCase.err
				}),
			}

			got, err := client.EmbeddingsGenerate(t.Context(), "input", "model", nil)
			if !errors.Is(err, testCase.wantErr) {
				t.Fatalf("error = %v, want %v", err, testCase.wantErr)
			}

			if diff := cmp.Diff(testCase.want, got); diff != "" {
				t.Errorf("embeddings diff (-want +got):\n%s", diff)
			}
		})
	}
}

func TestEmbeddingsGenerateRequest(t *testing.T) {
	// Sets an SDK environment variable to prove it is ignored.
	t.Setenv("OPENAI_BASE_URL", "https://example.invalid/")

	testCases := []struct {
		name       string
		dimensions *int64
		want       map[string]any
	}{
		{
			name:       "output_dimension sent when set",
			dimensions: new(int64(256)),
			want: map[string]any{
				"input":            "hello",
				"model":            "voyage-3-large",
				"output_dimension": float64(256),
			},
		},
		{
			name:       "nil uses the model default",
			dimensions: nil,
			want:       map[string]any{"input": "hello", "model": "voyage-3-large"},
		},
	}

	//nolint:paralleltest // t.Setenv in the parent forbids parallel subtests.
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			var (
				requestURL string
				auth       string
				body       map[string]any
			)

			client := New("test-key", option.WithHTTPClient(&http.Client{
				Transport: roundTripperFunc(func(request *http.Request) (*http.Response, error) {
					requestURL = request.URL.String()
					auth = request.Header.Get("Authorization")

					if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
						return nil, err //nolint:wrapcheck // Test transport.
					}

					response := httptest.NewRecorder()
					response.Header().Set("Content-Type", "application/json")
					_, _ = response.WriteString(
						`{"object":"list","data":[{"object":"embedding","embedding":[0.25,0.5],"index":0}],` +
							`"model":"voyage-3-large","usage":{"total_tokens":1}}`,
					)

					return response.Result(), nil
				}),
			}))

			got, err := client.EmbeddingsGenerate(
				t.Context(), "hello", "voyage-3-large", testCase.dimensions,
			)
			if err != nil {
				t.Fatalf("EmbeddingsGenerate() error = %v", err)
			}

			if diff := cmp.Diff([]float64{0.25, 0.5}, got); diff != "" {
				t.Errorf("embeddings diff (-want +got):\n%s", diff)
			}

			if requestURL != "https://api.voyageai.com/v1/embeddings" {
				t.Errorf(
					"request URL = %q, want https://api.voyageai.com/v1/embeddings",
					requestURL,
				)
			}

			if auth != "Bearer test-key" {
				t.Errorf("Authorization = %q, want Bearer test-key", auth)
			}

			if diff := cmp.Diff(testCase.want, body); diff != "" {
				t.Errorf("request body diff (-want +got):\n%s", diff)
			}
		})
	}
}

func TestEmbeddingsGenerateErrorDetail(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name string
		body string
		want string
	}{
		{
			name: "detail appended",
			body: `{"detail":"output_dimension is not valid"}`,
			want: ": output_dimension is not valid",
		},
		{
			name: "non-string detail ignored",
			body: `{"detail":[{"msg":"invalid"}]}`,
			want: "400 Bad Request",
		},
		{name: "non-JSON body ignored", body: "bad gateway", want: "400 Bad Request"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			client := New("test-key", option.WithHTTPClient(&http.Client{
				Transport: roundTripperFunc(func(*http.Request) (*http.Response, error) {
					response := httptest.NewRecorder()
					response.Header().Set("Content-Type", "application/json")
					response.WriteHeader(http.StatusBadRequest)
					_, _ = response.WriteString(testCase.body)

					return response.Result(), nil
				}),
			}))

			_, err := client.EmbeddingsGenerate(t.Context(), "hello", "voyage-3-large", nil)

			var apiErr *oai.Error
			if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusBadRequest {
				t.Fatalf("error = %v, want a wrapped 400 *openai.Error", err)
			}

			if !strings.HasSuffix(strings.TrimSpace(err.Error()), testCase.want) {
				t.Errorf("error = %q, want suffix %q", err, testCase.want)
			}
		})
	}
}

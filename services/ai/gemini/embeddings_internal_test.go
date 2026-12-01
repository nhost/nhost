package gemini

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/go-cmp/cmp"
	"google.golang.org/genai"
)

type embeddingsClientFunc func(
	ctx context.Context,
	model string,
	contents []*genai.Content,
	config *genai.EmbedContentConfig,
) (*genai.EmbedContentResponse, error)

func (f embeddingsClientFunc) EmbedContent(
	ctx context.Context,
	model string,
	contents []*genai.Content,
	config *genai.EmbedContentConfig,
) (*genai.EmbedContentResponse, error) {
	return f(ctx, model, contents, config)
}

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func TestEmbeddingsGenerate(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name     string
		response *genai.EmbedContentResponse
		err      error
		want     []float64
		wantErr  error
	}{
		{
			name: "success",
			response: &genai.EmbedContentResponse{
				Embeddings: []*genai.ContentEmbedding{
					{Values: []float32{0.25, 0.5}, Statistics: nil},
				},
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
			name:     "no embeddings",
			response: &genai.EmbedContentResponse{Embeddings: nil},
			err:      nil,
			want:     nil,
			wantErr:  errEmptyEmbeddingResponse,
		},
		{
			name: "nil embedding",
			response: &genai.EmbedContentResponse{
				Embeddings: []*genai.ContentEmbedding{nil},
			},
			err:     nil,
			want:    nil,
			wantErr: errEmptyEmbeddingResponse,
		},
		{
			name: "empty values",
			response: &genai.EmbedContentResponse{
				Embeddings: []*genai.ContentEmbedding{{Values: []float32{}, Statistics: nil}},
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
				embeddings: embeddingsClientFunc(func(
					_ context.Context,
					model string,
					contents []*genai.Content,
					_ *genai.EmbedContentConfig,
				) (*genai.EmbedContentResponse, error) {
					if diff := cmp.Diff(
						genai.Text("input"),
						contents,
					); model != "model" ||
						diff != "" {
						t.Errorf("request model = %q, contents diff (-want +got):\n%s", model, diff)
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

func TestEmbeddingsGenerateDimensions(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name       string
		dimensions *int64
		want       *int32
		wantErr    error
	}{
		{name: "set", dimensions: new(int64(768)), want: new(int32(768)), wantErr: nil},
		{name: "nil uses the model default", dimensions: nil, want: nil, wantErr: nil},
		{
			name:       "zero",
			dimensions: new(int64(0)),
			want:       nil,
			wantErr:    errDimensionsOutOfRange,
		},
		{
			name:       "negative",
			dimensions: new(int64(-1)),
			want:       nil,
			wantErr:    errDimensionsOutOfRange,
		},
		{
			name:       "above int32",
			dimensions: new(int64(math.MaxInt32 + 1)),
			want:       nil,
			wantErr:    errDimensionsOutOfRange,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			called := false
			client := &Client{
				embeddings: embeddingsClientFunc(func(
					_ context.Context,
					_ string,
					_ []*genai.Content,
					config *genai.EmbedContentConfig,
				) (*genai.EmbedContentResponse, error) {
					called = true

					if diff := cmp.Diff(testCase.want, config.OutputDimensionality); diff != "" {
						t.Errorf("dimensions diff (-want +got):\n%s", diff)
					}

					return &genai.EmbedContentResponse{
						Embeddings: []*genai.ContentEmbedding{
							{Values: []float32{0.25}, Statistics: nil},
						},
					}, nil
				}),
			}

			_, err := client.EmbeddingsGenerate(
				t.Context(), "input", "gemini-embedding-001", testCase.dimensions,
			)
			if !errors.Is(err, testCase.wantErr) {
				t.Fatalf("error = %v, want %v", err, testCase.wantErr)
			}

			if wantCalled := testCase.wantErr == nil; called != wantCalled {
				t.Errorf("provider called = %t, want %t", called, wantCalled)
			}
		})
	}
}

func TestNewSendsRequestToGeminiAPI(t *testing.T) {
	t.Setenv("GOOGLE_GEMINI_BASE_URL", "https://example.invalid/")
	t.Setenv("GOOGLE_GENAI_USE_VERTEXAI", "true")
	t.Setenv("GOOGLE_API_KEY", "ambient-key")
	t.Setenv("GEMINI_API_KEY", "ambient-key")

	var (
		requestURL string
		apiKey     string
		body       struct {
			Requests []struct {
				Model                string         `json:"model"`
				Content              *genai.Content `json:"content"`
				OutputDimensionality int32          `json:"outputDimensionality"`
			} `json:"requests"`
		}
	)

	httpClient := &http.Client{
		Transport: roundTripperFunc(func(request *http.Request) (*http.Response, error) {
			requestURL = request.URL.String()
			apiKey = request.Header.Get("X-Goog-Api-Key")

			b, err := io.ReadAll(request.Body)
			if err != nil {
				return nil, err //nolint:wrapcheck // Test transport.
			}

			if err := json.Unmarshal(b, &body); err != nil {
				return nil, err //nolint:wrapcheck // Test transport.
			}

			response := httptest.NewRecorder()
			response.Header().Set("Content-Type", "application/json")
			_, _ = response.WriteString(`{"embeddings":[{"values":[0.25,0.5]}]}`)

			return response.Result(), nil
		}),
	}

	client, err := newClient(t.Context(), "test-key", httpClient)
	if err != nil {
		t.Fatalf("newClient() error = %v", err)
	}

	got, err := client.EmbeddingsGenerate(
		t.Context(), "hello", "gemini-embedding-001", new(int64(768)),
	)
	if err != nil {
		t.Fatalf("EmbeddingsGenerate() error = %v", err)
	}

	if diff := cmp.Diff([]float64{0.25, 0.5}, got); diff != "" {
		t.Errorf("embeddings diff (-want +got):\n%s", diff)
	}

	wantURL := "https://generativelanguage.googleapis.com/v1beta/models/gemini-embedding-001:batchEmbedContents"
	if requestURL != wantURL {
		t.Errorf("request URL = %q, want %q", requestURL, wantURL)
	}

	if apiKey != "test-key" {
		t.Errorf("API key header = %q, want test-key", apiKey)
	}

	if len(body.Requests) != 1 {
		t.Fatalf("requests = %d, want 1", len(body.Requests))
	}

	request := body.Requests[0]
	if request.Model != "models/gemini-embedding-001" || request.OutputDimensionality != 768 ||
		request.Content == nil || len(request.Content.Parts) != 1 ||
		request.Content.Parts[0].Text != "hello" {
		t.Errorf("request = %+v, want hello with 768 dimensions", request)
	}
}

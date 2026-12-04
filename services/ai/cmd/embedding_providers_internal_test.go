package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
)

func TestBuildEmbeddingProviders(t *testing.T) {
	t.Parallel()

	const secret = "SENSITIVE-EMBEDDING-KEY"

	testCases := []struct {
		name      string
		raw       string
		legacyKey string
		wantNames []string
		wantErr   error
		wantLog   string
	}{
		{
			name:      "unset",
			raw:       "",
			legacyKey: "",
			wantNames: []string{},
			wantErr:   nil,
			wantLog:   "",
		},
		{
			name:      "legacy OPENAI_API_KEY registers openai",
			raw:       "  ",
			legacyKey: secret,
			wantNames: []string{"openai"},
			wantErr:   nil,
			wantLog:   "",
		},
		{
			name:      "declared openai",
			raw:       `[{"name":"openai","api_key":"` + secret + `"}]`,
			legacyKey: "",
			wantNames: []string{"openai"},
			wantErr:   nil,
			wantLog:   "",
		},
		{
			name:      "declared gemini with legacy openai",
			raw:       `[{"name":"gemini","api_key":"` + secret + `"}]`,
			legacyKey: "legacy-key",
			wantNames: []string{"gemini", "openai"},
			wantErr:   nil,
			wantLog:   "",
		},
		{
			name: "declared gemini and voyage",
			raw: `[{"name":"gemini","api_key":"` + secret + `"},` +
				`{"name":"voyage","api_key":"` + secret + `"}]`,
			legacyKey: "",
			wantNames: []string{"gemini", "voyage"},
			wantErr:   nil,
			wantLog:   "",
		},
		{
			name:      "voyage missing api_key",
			raw:       `[{"name":"voyage"}]`,
			legacyKey: "",
			wantNames: nil,
			wantErr:   errInvalidEmbeddingProviders,
			wantLog:   "",
		},
		{
			name:      "gemini missing api_key",
			raw:       `[{"name":"gemini"}]`,
			legacyKey: "",
			wantNames: nil,
			wantErr:   errInvalidEmbeddingProviders,
			wantLog:   "",
		},
		{
			name:      "declared openai wins over OPENAI_API_KEY",
			raw:       `[{"name":"openai","api_key":"` + secret + `"}]`,
			legacyKey: "legacy-key",
			wantNames: []string{"openai"},
			wantErr:   nil,
			wantLog:   "OPENAI_API_KEY and OPENAI_ORG are ignored",
		},
		{
			name:      "empty array",
			raw:       `[]`,
			legacyKey: "",
			wantNames: []string{},
			wantErr:   nil,
			wantLog:   "",
		},
		{
			name:      "invalid JSON",
			raw:       `[{"name":"openai","api_key":"` + secret + `"`,
			legacyKey: "",
			wantNames: nil,
			wantErr:   errInvalidEmbeddingProviders,
			wantLog:   "",
		},
		{
			name:      "unknown field",
			raw:       `[{"name":"openai","api_key":"` + secret + `","organization":"org"}]`,
			legacyKey: "",
			wantNames: nil,
			wantErr:   errInvalidEmbeddingProviders,
			wantLog:   "",
		},
		{
			name:      "trailing data",
			raw:       `[] []`,
			legacyKey: "",
			wantNames: nil,
			wantErr:   errInvalidEmbeddingProviders,
			wantLog:   "",
		},
		{
			name:      "empty name",
			raw:       `[{"name":"","api_key":"` + secret + `"}]`,
			legacyKey: "",
			wantNames: nil,
			wantErr:   errInvalidEmbeddingProviders,
			wantLog:   "",
		},
		{
			name:      "name too long",
			raw:       `[{"name":"` + strings.Repeat("a", 64) + `","api_key":"` + secret + `"}]`,
			legacyKey: "",
			wantNames: nil,
			wantErr:   errInvalidEmbeddingProviders,
			wantLog:   "",
		},
		{
			name: "duplicate name",
			raw: `[{"name":"openai","api_key":"` + secret + `"},` +
				`{"name":"openai","api_key":"` + secret + `"}]`,
			legacyKey: "",
			wantNames: nil,
			wantErr:   errInvalidEmbeddingProviders,
			wantLog:   "",
		},
		{
			name:      "missing api_key",
			raw:       `[{"name":"openai"}]`,
			legacyKey: "",
			wantNames: nil,
			wantErr:   errInvalidEmbeddingProviders,
			wantLog:   "",
		},
		{
			name:      "known provider rejects base_url",
			raw:       `[{"name":"openai","api_key":"` + secret + `","base_url":"https://example.com/v1"}]`,
			legacyKey: "",
			wantNames: nil,
			wantErr:   errInvalidEmbeddingProviders,
			wantLog:   "",
		},
		{
			name: "OpenAI-compatible providers",
			raw: `[{"name":"ollama","base_url":"http://ollama:11434/v1"},` +
				`{"name":"vllm","api_key":"` + secret + `","base_url":"https://vllm.internal/v1/"}]`,
			legacyKey: "",
			wantNames: []string{"ollama", "vllm"},
			wantErr:   nil,
			wantLog:   "",
		},
		{
			name:      "OpenAI-compatible provider missing base_url",
			raw:       `[{"name":"other","api_key":"` + secret + `"}]`,
			legacyKey: "",
			wantNames: nil,
			wantErr:   errInvalidEmbeddingProviders,
			wantLog:   "",
		},
		{
			name:      "OpenAI-compatible provider with relative base_url",
			raw:       `[{"name":"other","base_url":"ollama:11434/v1"}]`,
			legacyKey: "",
			wantNames: nil,
			wantErr:   errInvalidEmbeddingProviders,
			wantLog:   "",
		},
		{
			name:      "OpenAI-compatible provider with credentials in base_url",
			raw:       `[{"name":"other","base_url":"https://user:` + secret + `@vllm.internal/v1"}]`,
			legacyKey: "",
			wantNames: nil,
			wantErr:   errInvalidEmbeddingProviders,
			wantLog:   "",
		},
		{
			name:      "OpenAI-compatible provider with query in base_url",
			raw:       `[{"name":"other","base_url":"https://vllm.internal/v1?api-key=` + secret + `"}]`,
			legacyKey: "",
			wantNames: nil,
			wantErr:   errInvalidEmbeddingProviders,
			wantLog:   "",
		},
		{
			name:      "OpenAI-compatible provider with non-http base_url",
			raw:       `[{"name":"other","base_url":"ftp://example.com/v1"}]`,
			legacyKey: "",
			wantNames: nil,
			wantErr:   errInvalidEmbeddingProviders,
			wantLog:   "",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			var logs bytes.Buffer

			logger := slog.New(slog.NewJSONHandler(&logs, nil))

			providers, err := buildEmbeddingProviders(
				t.Context(), logger, testCase.raw, testCase.legacyKey, "",
			)
			if !errors.Is(err, testCase.wantErr) {
				t.Fatalf("error = %v, want %v", err, testCase.wantErr)
			}

			if err != nil && strings.Contains(err.Error(), secret) {
				t.Errorf("error contains the API key: %v", err)
			}

			if strings.Contains(logs.String(), secret) {
				t.Errorf("logs contain the API key: %s", logs.String())
			}

			if testCase.wantErr == nil {
				got := slices.Sorted(maps.Keys(providers))
				if diff := cmp.Diff(testCase.wantNames, got, cmpopts.EquateEmpty()); diff != "" {
					t.Errorf("provider names diff (-want +got):\n%s", diff)
				}
			}

			if testCase.wantLog != "" && !strings.Contains(logs.String(), testCase.wantLog) {
				t.Errorf("logs = %s, want %q", logs.String(), testCase.wantLog)
			}
		})
	}
}

func TestBuildEmbeddingProvidersWarnsWhenOpenAIOrgIsIgnored(t *testing.T) {
	t.Parallel()

	var logs bytes.Buffer

	logger := slog.New(slog.NewJSONHandler(&logs, nil))

	if _, err := buildEmbeddingProviders(
		t.Context(), logger, `[{"name":"openai","api_key":"key"}]`, "", "legacy-org",
	); err != nil {
		t.Fatalf("buildEmbeddingProviders() error = %v", err)
	}

	if !strings.Contains(logs.String(), "OPENAI_API_KEY and OPENAI_ORG are ignored") {
		t.Errorf("logs = %s, want the ignored OPENAI_ORG warning", logs.String())
	}
}

func TestOpenAICompatibleEmbeddingProviderRequest(t *testing.T) {
	t.Parallel()

	var (
		path  string
		auth  []string
		model string
		dims  float64
	)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		auth = r.Header.Values("Authorization")

		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decoding request: %v", err)
		}

		model, _ = body["model"].(string)
		dims, _ = body["dimensions"].(float64)

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(
			[]byte(
				`{"object":"list","data":[{"object":"embedding","embedding":[0.25],"index":0}]}`,
			),
		)
	}))
	defer server.Close()

	providers, err := buildEmbeddingProviders(
		t.Context(),
		slog.New(slog.DiscardHandler),
		`[{"name":"local","base_url":"`+server.URL+`/v1"}]`,
		"",
		"",
	)
	if err != nil {
		t.Fatalf("buildEmbeddingProviders() error = %v", err)
	}

	got, err := providers["local"].EmbeddingsGenerate(
		t.Context(), "hello", "nomic-embed-text", new(int64(256)),
	)
	if err != nil {
		t.Fatalf("EmbeddingsGenerate() error = %v", err)
	}

	if diff := cmp.Diff([]float64{0.25}, got); diff != "" {
		t.Errorf("embeddings diff (-want +got):\n%s", diff)
	}

	if path != "/v1/embeddings" || auth != nil || model != "nomic-embed-text" || dims != 256 {
		t.Errorf(
			"request path/auth/model/dimensions = %q/%q/%q/%v, want /v1/embeddings/none/nomic-embed-text/256",
			path,
			auth,
			model,
			dims,
		)
	}
}

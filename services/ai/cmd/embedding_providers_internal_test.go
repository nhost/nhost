package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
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

func TestEmbeddingProviderRejectsInvalidBearerTokenFile(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "secret-marker")
	if err := os.WriteFile(path, []byte("secret-marker"), 0o600); err != nil {
		t.Fatal(err)
	}

	file := fmt.Sprintf(`%q`, path)

	const custom = `"name":"custom","base_url":"https://example.com/v1"`

	tests := []struct {
		name   string
		fields string
		value  string
	}{
		{"openai", `"name":"openai","api_key":"key"`, file},
		{"gemini", `"name":"gemini","api_key":"key"`, file},
		{"conflicting key", custom + `,"api_key":"key"`, file},
		{"null", custom, `null`},
		{"empty", custom, `""`},
		{"non-string", custom, `true`},
		{"missing", custom, fmt.Sprintf(`%q`, path+"-missing")},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			raw := `[{` + tt.fields + `,"bearer_token_file":` + tt.value + `}]`

			providers, err := buildEmbeddingProviders(
				t.Context(),
				slog.New(slog.DiscardHandler),
				raw,
				"",
				"",
			)
			if providers != nil || !errors.Is(err, errInvalidEmbeddingProviders) {
				t.Fatalf("got %v, %v; want invalid embedding providers", providers, err)
			}

			if strings.Contains(err.Error(), "secret-marker") {
				t.Errorf("error exposed a token or path: %v", err)
			}
		})
	}
}

func TestEmbeddingProviderBearerTokenFileRetryAndIsolation(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(path, []byte("initial\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var calls atomic.Int32

	want := [][]string{{"Bearer initial"}, {"Bearer rotated"}, {"Bearer static"}, nil}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		i := int(calls.Add(1)) - 1
		if i >= len(want) {
			t.Errorf("unexpected request %d", i)
			w.WriteHeader(http.StatusBadRequest)

			return
		}

		if diff := cmp.Diff(want[i], r.Header.Values("Authorization")); diff != "" {
			t.Errorf("request %d authorization (-want +got):\n%s", i, diff)
		}

		if i == 0 {
			if err := os.WriteFile(path, []byte("rotated"), 0o600); err != nil {
				t.Error(err)
			}

			w.Header().Set("Retry-After-Ms", "1")
			w.WriteHeader(http.StatusServiceUnavailable)

			return
		}

		w.Header().Set("Content-Type", "application/json")

		if _, err := fmt.Fprint(w, `{"data":[{"embedding":[0.25]}]}`); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()

	raw := fmt.Sprintf(`[
		{"name":"rotating","base_url":%[1]q,"bearer_token_file":%[2]q},
		{"name":"static","base_url":%[1]q,"api_key":"static"},
		{"name":"anonymous","base_url":%[1]q}
	]`, server.URL, path)

	providers, err := buildEmbeddingProviders(
		t.Context(),
		slog.New(slog.DiscardHandler),
		raw,
		"",
		"",
	)
	if err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{"rotating", "static", "anonymous"} {
		if _, err := providers[name].EmbeddingsGenerate(
			t.Context(),
			"hello",
			"model",
			nil,
		); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}

	if got := int(calls.Load()); got != len(want) {
		t.Errorf("requests = %d, want %d", got, len(want))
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

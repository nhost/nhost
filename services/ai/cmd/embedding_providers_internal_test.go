package cmd

import (
	"bytes"
	"errors"
	"log/slog"
	"maps"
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
			raw:       `[{"name":"openai","api_key":"` + secret + `","base_url":"https://example.com"}]`,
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
			name:      "unsupported name",
			raw:       `[{"name":"other","api_key":"` + secret + `"}]`,
			legacyKey: "",
			wantNames: nil,
			wantErr:   errUnsupportedEmbeddingProvider,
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

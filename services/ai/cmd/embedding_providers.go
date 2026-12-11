package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/nhost/nhost/services/ai/gemini"
	"github.com/nhost/nhost/services/ai/openai"
	"github.com/openai/openai-go/option"
)

const (
	embeddingProviderOpenAI = "openai"
	embeddingProviderGemini = "gemini"
	maxProviderNameBytes    = 63
)

var (
	errInvalidEmbeddingProviders    = errors.New("invalid embedding providers")
	errUnsupportedEmbeddingProvider = errors.New("unsupported embedding provider")
	errEmbeddingProviderRedirect    = errors.New("embedding provider redirects are not allowed")
)

// embeddingProviderDeclaration is one EMBEDDING_PROVIDERS entry. The name is the
// value stored in a configuration's provider column and selects the client.
type embeddingProviderDeclaration struct {
	Name   string `json:"name"`
	APIKey string `json:"api_key"`
}

// buildEmbeddingProviders creates the embedding clients declared in raw, keyed
// by name. When no openai entry is declared, legacyOpenAIKey (OPENAI_API_KEY)
// and legacyOpenAIOrg register openai as before; a declared openai entry
// replaces both, with a warning.
// Errors never include declared values.
func buildEmbeddingProviders(
	ctx context.Context,
	logger *slog.Logger,
	raw string,
	legacyOpenAIKey string,
	legacyOpenAIOrg string,
) (map[string]embeddingsGenerator, error) {
	declarations, err := parseEmbeddingProviders(raw)
	if err != nil {
		return nil, err
	}

	httpClient := newEmbeddingHTTPClient()

	providers := make(map[string]embeddingsGenerator, len(declarations)+1)
	for _, declaration := range declarations {
		provider, err := newEmbeddingProvider(ctx, declaration, httpClient)
		if err != nil {
			return nil, err
		}

		providers[declaration.Name] = provider
	}

	_, declaredOpenAI := providers[embeddingProviderOpenAI]

	switch {
	case declaredOpenAI && (legacyOpenAIKey != "" || legacyOpenAIOrg != ""):
		logger.WarnContext(
			ctx,
			"OPENAI_API_KEY and OPENAI_ORG are ignored because EMBEDDING_PROVIDERS declares openai",
		)
	case !declaredOpenAI && legacyOpenAIKey != "":
		providers[embeddingProviderOpenAI] = openai.New(
			legacyOpenAIKey, legacyOpenAIOrg, option.WithHTTPClient(httpClient),
		)
	}

	logger.InfoContext(
		ctx,
		"configured embedding providers",
		slog.Any("providers", slices.Sorted(maps.Keys(providers))),
	)

	return providers, nil
}

func parseEmbeddingProviders(raw string) ([]embeddingProviderDeclaration, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}

	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()

	var declarations []embeddingProviderDeclaration
	if err := decoder.Decode(&declarations); err != nil {
		return nil, fmt.Errorf("%w: %w", errInvalidEmbeddingProviders, err)
	}

	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%w: trailing data after the array", errInvalidEmbeddingProviders)
	}

	seen := make(map[string]struct{}, len(declarations))
	for i, declaration := range declarations {
		if len(declaration.Name) < 1 || len(declaration.Name) > maxProviderNameBytes {
			return nil, fmt.Errorf(
				"%w: entry %d: name must be 1 to %d bytes",
				errInvalidEmbeddingProviders, i, maxProviderNameBytes,
			)
		}

		if _, ok := seen[declaration.Name]; ok {
			return nil, fmt.Errorf(
				"%w: duplicate name %q", errInvalidEmbeddingProviders, declaration.Name,
			)
		}

		seen[declaration.Name] = struct{}{}
	}

	return declarations, nil
}

// newEmbeddingHTTPClient returns the client shared by all embedding providers
// instead of the SDKs' default http.DefaultClient. It refuses redirects so
// requests only reach the configured endpoint, like the agent providers.
func newEmbeddingHTTPClient() *http.Client {
	return &http.Client{
		Transport: nil,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return errEmbeddingProviderRedirect
		},
		Jar:     nil,
		Timeout: 0,
	}
}

func newEmbeddingProvider( //nolint:ireturn // Each provider name selects a different client.
	ctx context.Context,
	declaration embeddingProviderDeclaration,
	httpClient *http.Client,
) (embeddingsGenerator, error) {
	switch declaration.Name {
	case embeddingProviderOpenAI, embeddingProviderGemini:
	default:
		return nil, fmt.Errorf("%w: %q", errUnsupportedEmbeddingProvider, declaration.Name)
	}

	if declaration.APIKey == "" {
		return nil, fmt.Errorf(
			"%w: %q requires api_key", errInvalidEmbeddingProviders, declaration.Name,
		)
	}

	if declaration.Name == embeddingProviderGemini {
		client, err := gemini.New(ctx, declaration.APIKey, httpClient)
		if err != nil {
			return nil, fmt.Errorf("configuring %q: %w", declaration.Name, err)
		}

		return client, nil
	}

	return openai.New(declaration.APIKey, "", option.WithHTTPClient(httpClient)), nil
}

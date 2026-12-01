package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/url"
	"slices"
	"strings"

	"github.com/nhost/nhost/services/ai/gemini"
	"github.com/nhost/nhost/services/ai/openai"
	"github.com/nhost/nhost/services/ai/voyage"
)

const (
	embeddingProviderOpenAI = "openai"
	embeddingProviderGemini = "gemini"
	embeddingProviderVoyage = "voyage"
	maxProviderNameBytes    = 63
)

var errInvalidEmbeddingProviders = errors.New("invalid embedding providers")

// embeddingProviderDeclaration is one EMBEDDING_PROVIDERS entry. The name is the
// value stored in a configuration's provider column and selects the client:
// openai, gemini and voyage use their fixed endpoints, and any other name is an
// OpenAI-compatible server at BaseURL.
type embeddingProviderDeclaration struct {
	Name    string `json:"name"`
	APIKey  string `json:"api_key"`
	BaseURL string `json:"base_url"`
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

	providers := make(map[string]embeddingsGenerator, len(declarations)+1)
	for _, declaration := range declarations {
		provider, err := newEmbeddingProvider(ctx, declaration)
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
		providers[embeddingProviderOpenAI] = openai.New(legacyOpenAIKey, legacyOpenAIOrg)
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

func newEmbeddingProvider( //nolint:ireturn // Each provider name selects a different client.
	ctx context.Context,
	declaration embeddingProviderDeclaration,
) (embeddingsGenerator, error) {
	switch declaration.Name {
	case embeddingProviderOpenAI, embeddingProviderGemini, embeddingProviderVoyage:
	default:
		return newCompatibleEmbeddingProvider(declaration)
	}

	if declaration.BaseURL != "" {
		return nil, fmt.Errorf(
			"%w: %q does not accept base_url", errInvalidEmbeddingProviders, declaration.Name,
		)
	}

	if declaration.APIKey == "" {
		return nil, fmt.Errorf(
			"%w: %q requires api_key", errInvalidEmbeddingProviders, declaration.Name,
		)
	}

	if declaration.Name == embeddingProviderGemini {
		client, err := gemini.New(ctx, declaration.APIKey)
		if err != nil {
			return nil, fmt.Errorf("configuring %q: %w", declaration.Name, err)
		}

		return client, nil
	}

	if declaration.Name == embeddingProviderVoyage {
		return voyage.New(declaration.APIKey), nil
	}

	return openai.New(declaration.APIKey, ""), nil
}

// newCompatibleEmbeddingProvider requires an absolute http(s) base_url without
// credentials, query, or fragment; api_key is optional for servers such as
// Ollama that need none.
func newCompatibleEmbeddingProvider(
	declaration embeddingProviderDeclaration,
) (*openai.Client, error) {
	parsed, err := url.Parse(declaration.BaseURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, fmt.Errorf(
			"%w: %q requires an absolute http(s) base_url",
			errInvalidEmbeddingProviders,
			declaration.Name,
		)
	}

	// SDK errors include the request URL, so it must not carry secrets.
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, fmt.Errorf(
			"%w: %q base_url must not contain credentials, a query, or a fragment; use api_key",
			errInvalidEmbeddingProviders,
			declaration.Name,
		)
	}

	// openai-go resolves request paths relative to the base URL, which therefore
	// needs a trailing slash.
	if !strings.HasSuffix(parsed.Path, "/") {
		parsed.Path += "/"
	}

	return openai.NewCompatible(parsed.String(), declaration.APIKey), nil
}

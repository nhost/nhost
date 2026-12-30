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
	"net/url"
	"slices"
	"strings"

	"github.com/nhost/nhost/services/ai/gemini"
	"github.com/nhost/nhost/services/ai/internal/bearertoken"
	"github.com/nhost/nhost/services/ai/openai"
	"github.com/openai/openai-go/option"
)

const (
	embeddingProviderOpenAI = "openai"
	embeddingProviderGemini = "gemini"
	maxProviderNameBytes    = 63
)

var (
	errInvalidEmbeddingProviders = errors.New("invalid embedding providers")
	errEmbeddingProviderRedirect = errors.New("embedding provider redirects are not allowed")
)

// embeddingProviderDeclaration is one EMBEDDING_PROVIDERS entry. The name is the
// value stored in a configuration's provider column and selects the client:
// openai and gemini use their fixed endpoints, and any other name is an
// OpenAI-compatible server at BaseURL.
type embeddingProviderDeclaration struct {
	Name    string `json:"name"`
	APIKey  string `json:"api_key"`
	BaseURL string `json:"base_url"`
	// Distinguish an omitted credential from explicit null or an empty path.
	BearerTokenFile json.RawMessage `json:"bearer_token_file"`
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

// newEmbeddingHTTPClient refuses redirects so credentials only reach the
// configured endpoint. Providers with a token file get their own client.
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
		return newCompatibleEmbeddingProvider(declaration, httpClient)
	}

	if declaration.BearerTokenFile != nil {
		return nil, fmt.Errorf(
			"%w: %q does not accept bearer_token_file",
			errInvalidEmbeddingProviders,
			declaration.Name,
		)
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
		client, err := gemini.New(ctx, declaration.APIKey, httpClient)
		if err != nil {
			return nil, fmt.Errorf("configuring %q: %w", declaration.Name, err)
		}

		return client, nil
	}

	return openai.New(declaration.APIKey, "", option.WithHTTPClient(httpClient)), nil
}

// newCompatibleEmbeddingProvider requires an absolute http(s) base_url without
// credentials, query, or fragment. Servers can use a static key, a rotating
// bearer token, or no credentials.
func newCompatibleEmbeddingProvider(
	declaration embeddingProviderDeclaration,
	httpClient *http.Client,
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
			"%w: %q base_url must not contain credentials, a query, or a fragment",
			errInvalidEmbeddingProviders,
			declaration.Name,
		)
	}

	// openai-go resolves request paths relative to the base URL, which therefore
	// needs a trailing slash.
	if !strings.HasSuffix(parsed.Path, "/") {
		parsed.Path += "/"
	}

	if declaration.BearerTokenFile != nil {
		if declaration.APIKey != "" {
			return nil, fmt.Errorf(
				"%w: %q cannot combine api_key and bearer_token_file",
				errInvalidEmbeddingProviders, declaration.Name,
			)
		}

		var path string
		if err := json.Unmarshal(declaration.BearerTokenFile, &path); err != nil {
			return nil, fmt.Errorf(
				"%w: %q bearer_token_file must be a string",
				errInvalidEmbeddingProviders,
				declaration.Name,
			)
		}

		file, err := bearertoken.NewFile(path)
		if err != nil {
			return nil, fmt.Errorf(
				"%w: %q: %w",
				errInvalidEmbeddingProviders,
				declaration.Name,
				err,
			)
		}

		httpClient = newEmbeddingHTTPClient()
		httpClient.Transport = file.Wrap(httpClient.Transport)
	}

	return openai.NewCompatible(
		parsed.String(), declaration.APIKey, option.WithHTTPClient(httpClient),
	), nil
}

package cmd

import (
	"context"
	"database/sql"
	"encoding/json"
	jsonv2 "encoding/json/v2"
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
	"github.com/nhost/nhost/services/ai/knowledge/index"
	"github.com/nhost/nhost/services/ai/openai"
	"github.com/openai/openai-go/option"
	"github.com/urfave/cli/v2"
)

const (
	embeddingProviderOpenAI = "openai"
	embeddingProviderGemini = "gemini"
	maxProviderNameBytes    = 63
)

var (
	errKnowledgeEmbedding = errors.New(
		"invalid KNOWLEDGE_EMBEDDING: expected a declared provider, model and dimensions",
	)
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
		return newCompatibleEmbeddingProvider(declaration, httpClient)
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
// credentials, query, or fragment; api_key is optional for servers such as
// Ollama that need none.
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

	return openai.NewCompatible(
		parsed.String(), declaration.APIKey, option.WithHTTPClient(httpClient),
	), nil
}

// A legacy OPENAI_API_KEY registers an auto-embeddings client, but does not
// declare a destination for managed documents or memories.
func buildKnowledgeIndex(
	cCtx *cli.Context,
	providers map[string]embeddingsGenerator,
) (*index.Index, *sql.DB, error) {
	raw := cCtx.String(flagKnowledgeEmbedding)
	if strings.TrimSpace(raw) == "" {
		return nil, nil, nil
	}

	var config index.Config
	if jsonv2.Unmarshal([]byte(raw), &config, jsonv2.RejectUnknownMembers(true)) != nil {
		return nil, nil, errKnowledgeEmbedding
	}

	declarations, err := parseEmbeddingProviders(cCtx.String(flagEmbeddingProviders))
	if err != nil {
		return nil, nil, errKnowledgeEmbedding
	}

	for _, declaration := range declarations {
		if declaration.Name != config.Provider {
			continue
		}

		db, err := openPostgres(cCtx.String(flagPostgresConnection))
		if err != nil {
			return nil, nil, fmt.Errorf("opening index pool: %w", err)
		}

		const connections = 2 // One worker and one concurrent snapshot refresh.
		db.SetMaxOpenConns(connections)
		db.SetMaxIdleConns(connections)

		managed, err := index.New(db, providers[config.Provider], config, declaration.BaseURL)
		if err != nil {
			if closeErr := db.Close(); closeErr != nil {
				return nil, nil, fmt.Errorf("closing index pool: %w", closeErr)
			}

			return nil, nil, errKnowledgeEmbedding
		}

		return managed, db, nil
	}

	return nil, nil, errUnknownProvider
}

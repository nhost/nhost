// Package gemini is the Gemini API embeddings client for auto-embeddings. It is
// pinned to the production endpoint and is never used for agent providers.
package gemini

import (
	"context"
	"fmt"
	"net/http"

	"google.golang.org/genai"
)

type embeddingsClient interface {
	EmbedContent(
		ctx context.Context,
		model string,
		contents []*genai.Content,
		config *genai.EmbedContentConfig,
	) (*genai.EmbedContentResponse, error)
}

// Client generates auto-embeddings through the Gemini API.
type Client struct {
	embeddings embeddingsClient
}

// New constructs an embeddings client pinned to the Gemini API's production
// endpoint, ignoring the SDK's environment overrides.
func New(ctx context.Context, apiKey string) (*Client, error) {
	return newClient(ctx, apiKey, nil)
}

func newClient(ctx context.Context, apiKey string, httpClient *http.Client) (*Client, error) {
	client, err := genai.NewClient(
		ctx,
		&genai.ClientConfig{ //nolint:exhaustruct // Optional SDK fields use zero values.
			APIKey:     apiKey,
			Backend:    genai.BackendGeminiAPI,
			HTTPClient: httpClient,
			HTTPOptions: genai.HTTPOptions{ //nolint:exhaustruct // Optional SDK fields use zero values.
				BaseURL:    "https://generativelanguage.googleapis.com/",
				APIVersion: "v1beta",
			},
		},
	)
	if err != nil {
		return nil, fmt.Errorf("creating Gemini client: %w", err)
	}

	return &Client{
		embeddings: client.Models,
	}, nil
}

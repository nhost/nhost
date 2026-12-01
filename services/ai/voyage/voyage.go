// Package voyage is the Voyage AI embeddings client for auto-embeddings. Voyage
// serves an OpenAI-shaped embeddings endpoint, so it reuses the openai-go
// client pinned to Voyage's production endpoint.
package voyage

import (
	"context"

	oai "github.com/openai/openai-go"
	"github.com/openai/openai-go/option"
)

type embeddingsClient interface {
	New(
		ctx context.Context,
		params oai.EmbeddingNewParams,
		opts ...option.RequestOption,
	) (*oai.CreateEmbeddingResponse, error)
}

// Client generates auto-embeddings through the Voyage AI API.
type Client struct {
	embeddings embeddingsClient
}

// New constructs an embeddings client pinned to Voyage's production endpoint.
// Request options are applied last and must only contain trusted overrides.
func New(apiKey string, opts ...option.RequestOption) *Client {
	options := append([]option.RequestOption{
		option.WithBaseURL("https://api.voyageai.com/v1/"),
		option.WithAPIKey(apiKey),
	}, opts...)

	embeddings := oai.NewEmbeddingService(options...)

	return &Client{
		embeddings: &embeddings,
	}
}

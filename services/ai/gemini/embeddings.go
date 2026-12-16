package gemini

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"

	"google.golang.org/genai"
)

var (
	errEmptyEmbeddingResponse = errors.New("gemini returned no embeddings")
	errDimensionsOutOfRange   = errors.New("dimensions out of range")
	errEmbeddingRequest       = errors.New("embedding provider request failed")
)

// sanitizeError drops the response message and details that SDK errors carry,
// keeping only the HTTP status or the underlying transport error, like the
// agent providers.
func sanitizeError(err error) error {
	if apiErr, ok := errors.AsType[genai.APIError](err); ok {
		return fmt.Errorf("%w: HTTP status %d", errEmbeddingRequest, apiErr.Code)
	}

	if urlErr, ok := errors.AsType[*url.Error](err); ok && urlErr.Err != nil {
		return fmt.Errorf("%w: %w", errEmbeddingRequest, urlErr.Err)
	}

	return err
}

// EmbeddingsGenerate returns the embedding of input from embeddingsModel. A nil
// dimensions uses the model's default size; values outside 1..MaxInt32 return
// errDimensionsOutOfRange, and an empty response returns errEmptyEmbeddingResponse.
func (cl *Client) EmbeddingsGenerate(
	ctx context.Context,
	input string,
	embeddingsModel string,
	dimensions *int64,
) ([]float64, error) {
	config := &genai.EmbedContentConfig{} //nolint:exhaustruct // Optional SDK fields use zero values.
	if dimensions != nil {
		if *dimensions < 1 || *dimensions > math.MaxInt32 {
			return nil, fmt.Errorf("%w: %d", errDimensionsOutOfRange, *dimensions)
		}

		config.OutputDimensionality = new(int32(*dimensions))
	}

	response, err := cl.embeddings.EmbedContent(
		ctx, embeddingsModel, genai.Text(input), config,
	)
	if err != nil {
		return nil, fmt.Errorf("generating embeddings: %w", sanitizeError(err))
	}

	if response == nil || len(response.Embeddings) == 0 || response.Embeddings[0] == nil ||
		len(response.Embeddings[0].Values) == 0 {
		return nil, errEmptyEmbeddingResponse
	}

	values := response.Embeddings[0].Values
	embeddings := make([]float64, len(values))

	for i, value := range values {
		embeddings[i] = float64(value)
	}

	return embeddings, nil
}

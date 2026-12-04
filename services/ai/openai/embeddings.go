package openai

import (
	"context"
	"errors"
	"fmt"
	"strings"

	oai "github.com/openai/openai-go"
	"github.com/openai/openai-go/packages/param"
)

var errEmptyEmbeddingResponse = errors.New("OpenAI returned no embeddings")

func (cl *Client) EmbeddingsGenerate(
	ctx context.Context,
	input string,
	embeddingsModel string,
	dimensions *int64,
) ([]float64, error) {
	params := oai.EmbeddingNewParams{ //nolint:exhaustruct // Optional SDK fields use zero values.
		Input: oai.EmbeddingNewParamsInputUnion{ //nolint:exhaustruct // One input variant is required.
			OfString: param.NewOpt(input),
		},
		Model: embeddingsModel,
	}

	// nil dimensions means the model's default size. On OpenAI only
	// text-embedding-3 models accept a custom size; older models such as
	// text-embedding-ada-002 reject the parameter.
	if dimensions != nil &&
		(cl.compatible || strings.HasPrefix(embeddingsModel, "text-embedding-3-")) {
		params.Dimensions = param.NewOpt(*dimensions)
	}

	response, err := cl.embeddings.New(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("generating embeddings: %w", err)
	}

	if response == nil || len(response.Data) == 0 {
		return nil, errEmptyEmbeddingResponse
	}

	return response.Data[0].Embedding, nil
}

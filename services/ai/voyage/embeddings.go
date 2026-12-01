package voyage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	oai "github.com/openai/openai-go"
	"github.com/openai/openai-go/option"
	"github.com/openai/openai-go/packages/param"
)

const maxErrorBodyBytes = 4096

var errEmptyEmbeddingResponse = errors.New("voyage returned no embeddings")

// EmbeddingsGenerate returns the embedding of input from embeddingsModel. A nil
// dimensions uses the model's default size; otherwise it is sent as Voyage's
// output_dimension, which Voyage validates per model. An empty response returns
// errEmptyEmbeddingResponse.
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

	var opts []option.RequestOption
	if dimensions != nil {
		opts = append(opts, option.WithJSONSet("output_dimension", *dimensions))
	}

	response, err := cl.embeddings.New(ctx, params, opts...)
	if err != nil {
		return nil, fmt.Errorf("generating embeddings: %w", withDetail(err))
	}

	if response == nil || len(response.Data) == 0 || len(response.Data[0].Embedding) == 0 {
		return nil, errEmptyEmbeddingResponse
	}

	return response.Data[0].Embedding, nil
}

// withDetail appends Voyage's {"detail": "..."} error message, which openai-go
// does not parse because OpenAI reports errors under "error".
func withDetail(err error) error {
	var apiErr *oai.Error
	if !errors.As(err, &apiErr) || apiErr.Response == nil || apiErr.Response.Body == nil {
		return err
	}

	var body struct {
		Detail string `json:"detail"`
	}

	decoder := json.NewDecoder(io.LimitReader(apiErr.Response.Body, maxErrorBodyBytes))
	if decoder.Decode(&body) != nil || body.Detail == "" {
		return err
	}

	return fmt.Errorf("%w: %s", err, body.Detail)
}

package knowledge

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"strconv"
	"strings"

	"github.com/blevesearch/bleve/v2"
)

var (
	errInvalidDocument = errors.New("invalid document")
	errEmptyCorpus     = errors.New("document corpus contains no non-empty TXT or Markdown files")
	errEmbeddingModel  = errors.New("embedding model is required")
	errEmbeddingVector = errors.New("invalid embedding vector")
)

// EmbeddingsGenerator produces a vector for text using the index's embedding model.
//
//go:generate mockgen -package mock -destination mock/embeddings_generator.go . EmbeddingsGenerator
type EmbeddingsGenerator interface {
	EmbeddingsGenerate(ctx context.Context, input, model string) ([]float64, error)
}

type indexedChunk struct {
	chunk       Chunk
	vector      []float64
	identifiers []string
}

// Index holds the chunk text, keyword index, and vectors in memory.
type Index struct {
	chunks   []indexedChunk
	keywords bleve.Index
	embedder EmbeddingsGenerator
	model    string
}

// NewIndex indexes regular .txt and .md files under files using a single embedding model.
func NewIndex(
	ctx context.Context,
	files fs.FS,
	embedder EmbeddingsGenerator,
	model string,
) (*Index, error) {
	model = strings.TrimSpace(model)
	if model == "" {
		return nil, errEmbeddingModel
	}

	chunks, err := readChunks(ctx, files)
	if err != nil {
		return nil, err
	}

	if len(chunks) == 0 {
		return nil, errEmptyCorpus
	}

	indexed, err := embedChunks(ctx, embedder, model, chunks)
	if err != nil {
		return nil, err
	}

	keywords, err := buildKeywordIndex(indexed)
	if err != nil {
		return nil, err
	}

	return &Index{chunks: indexed, keywords: keywords, embedder: embedder, model: model}, nil
}

// Close releases the index after its last search.
func (index *Index) Close() error {
	if err := index.keywords.Close(); err != nil {
		return fmt.Errorf("closing keyword index: %w", err)
	}

	return nil
}

func embedChunks(
	ctx context.Context,
	embedder EmbeddingsGenerator,
	model string,
	chunks []Chunk,
) ([]indexedChunk, error) {
	indexed := make([]indexedChunk, 0, len(chunks))
	dimensions := 0

	for _, chunk := range chunks {
		vector, err := embed(ctx, embedder, model, chunk.Text, dimensions)
		if err != nil {
			return nil, fmt.Errorf("embedding %s:%d: %w", chunk.Path, chunk.StartLine, err)
		}

		dimensions = len(vector)
		indexed = append(indexed, indexedChunk{
			chunk:       chunk,
			vector:      vector,
			identifiers: identifiers(chunk.Heading + "\n" + chunk.Text),
		})
	}

	return indexed, nil
}

func embed(
	ctx context.Context,
	embedder EmbeddingsGenerator,
	model, text string,
	dimensions int,
) ([]float64, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("embedding canceled: %w", err)
	}

	vector, err := embedder.EmbeddingsGenerate(ctx, text, model)
	if err != nil {
		return nil, fmt.Errorf("generating embedding: %w", err)
	}

	if dimensions != 0 && len(vector) != dimensions {
		return nil, fmt.Errorf(
			"%w: got %d dimensions, expected %d",
			errEmbeddingVector,
			len(vector),
			dimensions,
		)
	}

	norm := 0.0
	for _, value := range vector {
		norm = math.Hypot(norm, value)
	}

	if norm == 0 || math.IsNaN(norm) || math.IsInf(norm, 0) {
		return nil, errEmbeddingVector
	}

	normalized := make([]float64, len(vector))
	for i, value := range vector {
		normalized[i] = value / norm
	}

	return normalized, nil
}

//nolint:ireturn // Bleve exposes its index as an interface.
func buildKeywordIndex(chunks []indexedChunk) (bleve.Index, error) {
	mapping := bleve.NewIndexMapping()
	mapping.IndexDynamic = false

	textField := bleve.NewTextFieldMapping()
	textField.Analyzer = "en"
	textField.Store = false

	keywordField := bleve.NewKeywordFieldMapping()
	keywordField.Store = false

	mapping.DefaultMapping.AddFieldMappingsAt("text", textField)
	mapping.DefaultMapping.AddFieldMappingsAt("heading", textField)
	mapping.DefaultMapping.AddFieldMappingsAt("identifiers", keywordField)

	index, err := bleve.NewMemOnly(mapping)
	if err != nil {
		return nil, fmt.Errorf("creating keyword index: %w", err)
	}

	batch := index.NewBatch()
	for i, chunk := range chunks {
		document := map[string]any{
			"text":        chunk.chunk.Text,
			"heading":     chunk.chunk.Heading,
			"identifiers": chunk.identifiers,
		}
		if err := batch.Index(strconv.Itoa(i), document); err != nil {
			return nil, errors.Join(
				fmt.Errorf("adding chunk to keyword index: %w", err),
				index.Close(),
			)
		}
	}

	if err := index.Batch(batch); err != nil {
		return nil, errors.Join(
			fmt.Errorf("indexing chunks for keyword search: %w", err),
			index.Close(),
		)
	}

	return index, nil
}

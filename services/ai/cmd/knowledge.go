package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/nhost/nhost/services/ai/knowledge"
	"github.com/nhost/nhost/services/ai/openai"
	oai "github.com/openai/openai-go"
	"github.com/urfave/cli/v2"
)

var (
	errKnowledgeSearchInput = errors.New("provide a nonblank query and a positive limit")
	errKnowledgeEmbeddings  = errors.New(
		"set OPENAI_API_KEY to generate document and query embeddings",
	)
	errKnowledgeProvider = errors.New("embedding provider request failed")
)

// CommandKnowledge searches local TXT and Markdown documents.
func CommandKnowledge() *cli.Command {
	return &cli.Command{ //nolint:exhaustruct // Optional CLI fields use their defaults.
		Name:  "knowledge",
		Usage: "Search local TXT and Markdown documents",
		Flags: []cli.Flag{
			&cli.StringFlag{ //nolint:exhaustruct // Optional CLI fields use their defaults.
				Name:     "dir",
				Usage:    "directory containing TXT and Markdown files",
				Required: true,
			},
			&cli.StringFlag{ //nolint:exhaustruct // Optional CLI fields use their defaults.
				Name:     "query",
				Usage:    "text to search for",
				Required: true,
			},
			&cli.StringFlag{ //nolint:exhaustruct // Optional CLI fields use their defaults.
				Name:  "embedding-model",
				Usage: "model used to embed documents and the search query",
				Value: "text-embedding-3-small",
			},
			&cli.IntFlag{ //nolint:exhaustruct // Optional CLI fields use their defaults.
				Name:  "limit",
				Usage: "maximum results per search method",
				Value: 5, //nolint:mnd // Default result count.
			},
		},
		Action: knowledgeAction,
	}
}

func knowledgeAction(c *cli.Context) error {
	return runKnowledge(
		c,
		os.Getenv("OPENAI_API_KEY"),
		func(apiKey string) knowledge.EmbeddingsGenerator {
			return openai.New(apiKey, os.Getenv("OPENAI_ORG"))
		},
	)
}

func runKnowledge(
	c *cli.Context,
	apiKey string,
	newEmbedder func(string) knowledge.EmbeddingsGenerator,
) error {
	if strings.TrimSpace(c.String("query")) == "" || c.Int("limit") <= 0 {
		return errKnowledgeSearchInput
	}

	apiKey = strings.TrimSpace(apiKey)
	if apiKey == "" {
		return errKnowledgeEmbeddings
	}

	client := newEmbedder(apiKey)
	if err := writeKnowledgeResults(c, client); err != nil {
		if apiError, ok := errors.AsType[*oai.Error](err); ok {
			return fmt.Errorf("%w (HTTP %d)", errKnowledgeProvider, apiError.StatusCode)
		}

		return err
	}

	return nil
}

func writeKnowledgeResults(c *cli.Context, embedder knowledge.EmbeddingsGenerator) (err error) {
	index, err := knowledge.NewIndex(
		c.Context,
		os.DirFS(c.String("dir")),
		embedder,
		c.String("embedding-model"),
	)
	if err != nil {
		return fmt.Errorf("building knowledge index: %w", err)
	}

	defer func() {
		err = errors.Join(err, index.Close())
	}()

	results, err := index.Search(c.Context, c.String("query"), c.Int("limit"))
	if err != nil {
		return fmt.Errorf("searching knowledge index: %w", err)
	}

	output := json.NewEncoder(c.App.Writer)
	output.SetIndent("", "  ")

	if err := output.Encode(results); err != nil {
		return fmt.Errorf("writing search results: %w", err)
	}

	return nil
}

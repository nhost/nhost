package cmd

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/nhost/nhost/services/ai/knowledge"
	"github.com/nhost/nhost/services/ai/knowledge/mock"
	"github.com/urfave/cli/v2"
	"go.uber.org/mock/gomock"
)

func TestKnowledgeCommandResults(t *testing.T) {
	t.Parallel()

	const (
		passage = "# Storage\n\nUse the download role to read a private file."
		query   = "download role"
		model   = "fixture-model"
	)

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "guide.md"), []byte(passage), 0o600); err != nil {
		t.Fatal(err)
	}

	embeddings := mock.NewMockEmbeddingsGenerator(gomock.NewController(t))
	embeddings.EXPECT().EmbeddingsGenerate(gomock.Any(), passage, model).Return([]float64{1}, nil)
	embeddings.EXPECT().EmbeddingsGenerate(gomock.Any(), query, model).Return([]float64{1}, nil)

	command := CommandKnowledge()
	command.Action = func(ctx *cli.Context) error { return writeKnowledgeResults(ctx, embeddings) }

	var output bytes.Buffer

	app := cli.App{Commands: []*cli.Command{command}, Writer: &output}
	args := []string{
		"ai",
		"knowledge",
		"--dir",
		dir,
		"--query",
		query,
		"--embedding-model",
		model,
		"--limit",
		"1",
	}

	if err := app.RunContext(t.Context(), args); err != nil {
		t.Fatal(err)
	}

	var results knowledge.Results
	if err := json.Unmarshal(output.Bytes(), &results); err != nil {
		t.Fatal(err)
	}

	expected := []knowledge.Chunk{{
		Path: "guide.md", Heading: "Storage", StartLine: 1, EndLine: 3, Text: passage,
	}}
	if diff := cmp.Diff(
		knowledge.Results{Keyword: expected, Semantic: expected, Hybrid: expected},
		results,
	); diff != "" {
		t.Errorf("unexpected command output (-want +got):\n%s", diff)
	}
}

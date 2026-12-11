package knowledge_test

import (
	"context"
	"errors"
	"io/fs"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"unicode/utf8"

	"github.com/google/go-cmp/cmp"
	"github.com/nhost/nhost/services/ai/knowledge"
	"github.com/nhost/nhost/services/ai/knowledge/mock"
	"go.uber.org/mock/gomock"
)

const testModel = "fixture-embedding-model"

func TestHybridRetrieval(t *testing.T) {
	t.Parallel()

	const (
		role       = "# Request headers\n\nSend `X-Hasura-Role` to choose an allowed role."
		decoy      = "## Default role\n\nThe `X-Hasura-Default-Role` claim supplies the fallback role."
		private    = "Organization-scoped downloads require an authenticated principal to belong to the owning organization."
		public     = "The public bucket holds distributable images."
		oldInvoice = "Invoice INV-2047 describes coffee for the annual picnic."
		newInvoice = "Invoice INV-2048 covers espresso beans for the office pantry."
		oauth      = "Configure OAuth providers by setting the client ID and secret in the dashboard."
		billing    = "Section 2 covers billing invoices."
	)

	files := fstest.MapFS{
		"auth/headers.md": {Data: []byte(role + "\n\n" + decoy + "\n")},
		"files.txt":       {Data: []byte(private + "\n\n" + public + "\n")},
		"invoices.txt":    {Data: []byte(oldInvoice + "\n\n" + newInvoice + "\n")},
		"ignored.pdf":     {Data: []byte("Unsupported fixture.")},
		"oauth.txt":       {Data: []byte(oauth + "\n\n" + billing + "\n")},
	}
	embeddings := mock.NewMockEmbeddingsGenerator(gomock.NewController(t))
	embeddings.EXPECT().
		EmbeddingsGenerate(gomock.Any(), role, testModel).
		Return([]float64{2, 1, 0}, nil)
	embeddings.EXPECT().
		EmbeddingsGenerate(gomock.Any(), decoy, testModel).
		Return([]float64{1, 0, 0}, nil)
	embeddings.EXPECT().
		EmbeddingsGenerate(gomock.Any(), private, testModel).
		Return([]float64{0, 1, 0}, nil)
	embeddings.EXPECT().
		EmbeddingsGenerate(gomock.Any(), public, testModel).
		Return([]float64{0, 1, 1}, nil)
	embeddings.EXPECT().
		EmbeddingsGenerate(gomock.Any(), oldInvoice, testModel).
		Return([]float64{0, 0, 1}, nil)
	embeddings.EXPECT().
		EmbeddingsGenerate(gomock.Any(), newInvoice, testModel).
		Return([]float64{1, 0, 2}, nil)

	embeddings.EXPECT().
		EmbeddingsGenerate(gomock.Any(), oauth, testModel).
		Return([]float64{0, -1, 0}, nil)
	embeddings.EXPECT().
		EmbeddingsGenerate(gomock.Any(), billing, testModel).
		Return([]float64{0, 0, -1}, nil)

	index := newTestIndex(t, files, embeddings)

	tests := []struct {
		query        string
		queryVector  []float64
		expected     knowledge.Chunk
		expectedRank [3]int
	}{
		{
			query:       "X-Hasura-Role",
			queryVector: []float64{1, 0, 0},
			expected: knowledge.Chunk{
				Path:      "auth/headers.md",
				Heading:   "Request headers",
				Text:      role,
				StartLine: 1,
				EndLine:   3,
			},
			expectedRank: [3]int{1, 2, 1},
		},
		{
			query:       "prevent one customer reading another's documents",
			queryVector: []float64{0, 1, 0},
			expected: knowledge.Chunk{
				Path: "files.txt", Text: private, StartLine: 1, EndLine: 1,
			},
			expectedRank: [3]int{0, 1, 1},
		},
		{
			query:       "How do I configure OAuth 2 providers?",
			queryVector: []float64{0, -1, 0},
			expected: knowledge.Chunk{
				Path: "oauth.txt", Text: oauth, StartLine: 1, EndLine: 1,
			},
			expectedRank: [3]int{1, 1, 1},
		},
		{
			query:       "INV-2048 coffee spend",
			queryVector: []float64{0, 0, 1},
			expected: knowledge.Chunk{
				Path: "invoices.txt", Text: newInvoice, StartLine: 3, EndLine: 3,
			},
			expectedRank: [3]int{1, 2, 1},
		},
	}
	for _, test := range tests {
		t.Run(test.query, func(t *testing.T) {
			t.Parallel()

			embeddings.EXPECT().
				EmbeddingsGenerate(gomock.Any(), test.query, testModel).
				Return(test.queryVector, nil)

			results, err := index.Search(t.Context(), test.query, 3)
			if err != nil {
				t.Fatal(err)
			}

			ranks := [3]int{
				fixtureRank(results.Keyword, test.expected),
				fixtureRank(results.Semantic, test.expected),
				fixtureRank(results.Hybrid, test.expected),
			}
			t.Logf("%s:%d ranks %v (keyword, semantic, hybrid; 0 means absent)",
				test.expected.Path, test.expected.StartLine, ranks,
			)

			if diff := cmp.Diff(test.expectedRank, ranks); diff != "" {
				t.Errorf("unexpected ranks (-want +got):\n%s", diff)
			}

			if ranks[2] == 0 {
				t.Fatalf("expected cited passage in hybrid results: %+v", results.Hybrid)
			}

			if diff := cmp.Diff(test.expected, results.Hybrid[ranks[2]-1]); diff != "" {
				t.Errorf("unexpected citation or text (-want +got):\n%s", diff)
			}
		})
	}
}

func fixtureRank(results []knowledge.Chunk, expected knowledge.Chunk) int {
	return slices.IndexFunc(results, func(result knowledge.Chunk) bool {
		return result.Path == expected.Path && result.StartLine == expected.StartLine
	}) + 1
}

func TestMarkdownFences(t *testing.T) {
	t.Parallel()

	const (
		first  = "# Settings ###\n\n```sh\n# inside a code block\n```"
		second = "## Downloads\n\nStorage permissions apply."
	)

	files := fstest.MapFS{"guide.MD": {Data: []byte(first + "\n\n" + second + "\n")}}
	embeddings := mock.NewMockEmbeddingsGenerator(gomock.NewController(t))
	embeddings.EXPECT().
		EmbeddingsGenerate(gomock.Any(), first, testModel).
		Return([]float64{1, 0}, nil)
	embeddings.EXPECT().
		EmbeddingsGenerate(gomock.Any(), second, testModel).
		Return([]float64{0, 1}, nil)
	embeddings.EXPECT().
		EmbeddingsGenerate(gomock.Any(), "Settings", testModel).
		Return([]float64{1, 0}, nil)

	index := newTestIndex(t, files, embeddings)

	results, err := index.Search(t.Context(), "Settings", 2)
	if err != nil {
		t.Fatal(err)
	}

	expected := []knowledge.Chunk{
		{Path: "guide.MD", Heading: "Settings", StartLine: 1, EndLine: 5, Text: first},
		{Path: "guide.MD", Heading: "Downloads", StartLine: 7, EndLine: 9, Text: second},
	}
	if diff := cmp.Diff(expected, results.Hybrid); diff != "" {
		t.Errorf("unexpected Markdown sections (-want +got):\n%s", diff)
	}
}

func TestOversizedUTF8Line(t *testing.T) {
	t.Parallel()

	line := strings.Repeat("€", 1500)
	files := fstest.MapFS{"long.txt": {Data: []byte("\n" + line)}}
	embeddings := mock.NewMockEmbeddingsGenerator(gomock.NewController(t))
	embeddings.EXPECT().EmbeddingsGenerate(gomock.Any(), gomock.Any(), testModel).
		DoAndReturn(func(_ context.Context, text, _ string) ([]float64, error) {
			if len(text) > 4096 || !utf8.ValidString(text) {
				t.Errorf("got invalid or oversized embedding input")
			}

			return []float64{1}, nil
		}).Times(2)
	index := newTestIndex(t, files, embeddings)
	embeddings.EXPECT().
		EmbeddingsGenerate(gomock.Any(), "price", testModel).
		Return([]float64{1}, nil)

	results, err := index.Search(t.Context(), "price", 3)
	if err != nil {
		t.Fatal(err)
	}

	var reconstructed strings.Builder
	for _, chunk := range results.Semantic {
		if chunk.StartLine != 2 || chunk.EndLine != 2 {
			t.Errorf("unexpected citation: %s:%d-%d", chunk.Path, chunk.StartLine, chunk.EndLine)
		}

		reconstructed.WriteString(chunk.Text)
	}

	if reconstructed.String() != line {
		t.Error("chunks did not reconstruct the source line")
	}
}

func TestSearchRejectsWrongVectorSize(t *testing.T) {
	t.Parallel()

	embeddings := mock.NewMockEmbeddingsGenerator(gomock.NewController(t))
	embeddings.EXPECT().
		EmbeddingsGenerate(gomock.Any(), "Text", testModel).
		Return([]float64{1, 0}, nil)
	embeddings.EXPECT().
		EmbeddingsGenerate(gomock.Any(), "query", testModel).
		Return([]float64{1}, nil)
	index := newTestIndex(t, fstest.MapFS{"file.txt": {Data: []byte("Text")}}, embeddings)

	if _, err := index.Search(
		t.Context(),
		"query",
		1,
	); err == nil ||
		!strings.Contains(err.Error(), "expected 2") {
		t.Fatalf("expected embedding dimension error, got %v", err)
	}
}

func TestIndexRequiresDocuments(t *testing.T) {
	t.Parallel()

	embeddings := mock.NewMockEmbeddingsGenerator(gomock.NewController(t))

	files := fstest.MapFS{
		"empty.txt":   {Data: []byte("\n   \n")},
		"ignored.pdf": {Data: []byte("Ignored")},
	}
	if _, err := knowledge.NewIndex(t.Context(), files, embeddings, testModel); err == nil {
		t.Fatal("expected an error for an empty corpus")
	}

	if _, err := knowledge.NewIndex(
		t.Context(),
		missingFS{},
		embeddings,
		testModel,
	); !errors.Is(
		err,
		fs.ErrNotExist,
	) {
		t.Fatalf("expected filesystem error, got %v", err)
	}
}

type missingFS struct{}

func (missingFS) Open(string) (fs.File, error) { return nil, fs.ErrNotExist }

func newTestIndex(
	t *testing.T,
	files fs.FS,
	embedder knowledge.EmbeddingsGenerator,
) *knowledge.Index {
	t.Helper()

	index, err := knowledge.NewIndex(t.Context(), files, embedder, testModel)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := index.Close(); err != nil {
			t.Error(err)
		}
	})

	return index
}

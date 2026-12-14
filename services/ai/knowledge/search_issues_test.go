package knowledge_test

// These tests document search-quality issues in the knowledge index. Each one
// asserts the behaviour retrieval should have, so it fails until the issue is
// fixed. They go through the public Index API only and do not prescribe a fix.
//
// Local TXT and Markdown files are only a cheap corpus for now: documents will
// later come from the storage service in other formats. Every issue below is
// about ranking, chunking or analysis, and applies to any source format.
//
// Embeddings are fixture vectors, so semantic rankings are set by each test;
// what is under test is how the index chunks, matches and combines rankings.
//
// Not covered by a test: queries and documents are embedded the same way.
// EmbeddingsGenerator takes only the input text and the model, so the index
// cannot tell the provider whether an input is a search query or a passage.
// Gemini embeddings take a task type for this (RETRIEVAL_QUERY and
// RETRIEVAL_DOCUMENT), and many models served through OpenAI-compatible
// servers expect a query or document prefix (e5, bge and nomic-embed each
// define their own). Without it, semantic retrieval is noticeably worse on
// those providers. OpenAI's text-embedding-3 models make no such distinction,
// so the current OpenAI-only command is unaffected. A test needs the interface
// to carry each input's purpose first, which is a change to the API rather than
// an assertion about its behaviour.

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/google/go-cmp/cmp"
	"github.com/nhost/nhost/services/ai/knowledge"
	"github.com/nhost/nhost/services/ai/knowledge/mock"
	"go.uber.org/mock/gomock"
)

// embeddingFixture returns listed vectors for listed texts and an unrelated
// vector for every other text, and records every input it receives.
type embeddingFixture struct {
	embeddings *mock.MockEmbeddingsGenerator
	mu         sync.Mutex
	inputs     []string
}

func newEmbeddingFixture(t *testing.T, vectors map[string][]float64) *embeddingFixture {
	t.Helper()

	fixture := &embeddingFixture{
		embeddings: mock.NewMockEmbeddingsGenerator(gomock.NewController(t)),
		mu:         sync.Mutex{},
		inputs:     nil,
	}
	fixture.embeddings.EXPECT().
		EmbeddingsGenerate(gomock.Any(), gomock.Any(), testModel).
		DoAndReturn(func(_ context.Context, text, _ string) ([]float64, error) {
			fixture.mu.Lock()
			fixture.inputs = append(fixture.inputs, text)
			fixture.mu.Unlock()

			if vector, ok := vectors[text]; ok {
				return vector, nil
			}

			return []float64{0, 0, 0, 1}, nil
		}).
		AnyTimes()

	return fixture
}

func (fixture *embeddingFixture) recorded() []string {
	fixture.mu.Lock()
	defer fixture.mu.Unlock()

	return slices.Clone(fixture.inputs)
}

func searchFixture(
	t *testing.T,
	files fstest.MapFS,
	vectors map[string][]float64,
	query string,
	limit int,
) knowledge.Results {
	t.Helper()

	index := newTestIndex(t, files, newEmbeddingFixture(t, vectors).embeddings)

	results, err := index.Search(t.Context(), query, limit)
	if err != nil {
		t.Fatal(err)
	}

	return results
}

func chunkTexts(chunks []knowledge.Chunk) []string {
	texts := make([]string, len(chunks))
	for i, chunk := range chunks {
		texts[i] = chunk.Text
	}

	return texts
}

func textRank(chunks []knowledge.Chunk, text string) int {
	return slices.IndexFunc(chunks, func(chunk knowledge.Chunk) bool {
		return chunk.Text == text
	}) + 1
}

// Issue: identifiers() counts every token that contains "-", "_", "/", "." or
// a digit as an exact identifier, so ordinary English such as "sign-in",
// "e.g." or "and/or" qualifies. Each query identifier then has two effects: the
// keyword query adds an exact-term clause for it, which scores a rare word
// highly, and Search sorts keyword and hybrid results by the number of
// identifier matches before any score. In each case below the relevant passage
// matches more query terms and is the closest embedding, yet the decoy that
// merely repeats the word ranks first in both lists. Removing the tier alone
// is not enough: the exact-term clause still puts the decoy first in keyword
// results. Exact identifiers are a useful signal for names such as
// X-Hasura-Role or INV-2048, but ordinary words should not qualify, and a match
// should boost the score by how rare the term is rather than override
// relevance. The decoy comes first in each file so that a tie never passes.
func TestOrdinaryHyphenatedWordsDoNotOverrideRelevance(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		query    string
		relevant string
		decoy    string
	}{
		{
			name:     "hyphenated word",
			query:    "how does sign-in work with passwords",
			relevant: "Sign in works with an email address and a password, and returns a session.",
			decoy:    "The sign-in button uses the brand colour.",
		},
		{
			name:     "abbreviation",
			query:    "which providers send email, e.g. password resets",
			relevant: "Password resets send email through the configured SMTP providers.",
			decoy:    "Labels are free text, e.g. colours.",
		},
		{
			name:     "slash",
			query:    "grant read and/or write access to a bucket",
			relevant: "Bucket permissions grant read access, write access, or both.",
			decoy:    "Pick light and/or dark themes.",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			files := fstest.MapFS{
				"guide.txt": {Data: []byte(tt.decoy + "\n\n" + tt.relevant + "\n")},
			}
			vectors := map[string][]float64{
				tt.query:    {1, 0, 0, 0},
				tt.relevant: {1, 0, 0, 0},
				tt.decoy:    {0, 1, 0, 0},
			}

			results := searchFixture(t, files, vectors, tt.query, 2)

			if diff := cmp.Diff(tt.relevant, results.Keyword[0].Text); diff != "" {
				t.Errorf("decoy outranks the relevant passage in keyword results (-want +got):\n%s",
					diff)
			}

			if diff := cmp.Diff(tt.relevant, results.Hybrid[0].Text); diff != "" {
				t.Errorf("decoy outranks the relevant passage in hybrid results (-want +got):\n%s",
					diff)
			}
		})
	}
}

// Issue: identifier priority depends on how a name is spelled. kebab-case and
// snake_case names contain separators, so identifiers() picks them up and the
// passage that contains the name is pinned first. camelCase and PascalCase
// names, the most common identifiers in SDK documentation, contain no
// separator or digit, so the same passage is ranked by score alone and loses.
// Whatever the fix for the identifier tier, the same scenario should rank the
// same way whatever the naming style. The competing passage comes first in the
// file so that a tie never ranks the identifier passage first.
func TestIdentifierRankingIgnoresNamingStyle(t *testing.T) {
	t.Parallel()

	const other = "Add a redirect URL so users return to your app after they use the form."

	styles := []struct {
		name       string
		identifier string
	}{
		{name: "kebab-case", identifier: "sign-in-email-password"},
		{name: "snake_case", identifier: "sign_in_email_password"},
		{name: "camelCase", identifier: "signInEmailPassword"},
		{name: "PascalCase", identifier: "NhostClient"},
	}

	ranks := make(map[string]int, len(styles))

	for _, style := range styles {
		query := "use " + style.identifier + " with a redirect URL"
		target := "Call " + style.identifier + " to start a session."
		files := fstest.MapFS{"guide.txt": {Data: []byte(other + "\n\n" + target + "\n")}}
		vectors := map[string][]float64{
			query:  {1, 0, 0, 0},
			other:  {1, 0, 0, 0},
			target: {0.6, 0.8, 0, 0},
		}

		results := searchFixture(t, files, vectors, query, 2)
		ranks[style.name] = textRank(results.Hybrid, target)
	}

	want := make(map[string]int, len(styles))
	for _, style := range styles {
		want[style.name] = ranks[styles[0].name]
	}

	if diff := cmp.Diff(want, ranks); diff != "" {
		t.Errorf(
			"hybrid rank of the identifier passage depends on naming style (-want +got):\n%s",
			diff,
		)
	}
}

// Issue: a heading followed directly by a subheading becomes a chunk whose
// whole text is the heading. It carries no information, yet it is the
// strongest keyword match for its heading words: the one-token field gets the
// largest length normalisation, and the heading field boost adds to it. Here
// "# Storage" ranks first for "storage", above the passages that actually
// describe storage. Every structured format (HTML, DOCX, PDF outlines) will
// produce such sections, so the chunker should attach a heading-only section to
// the content that follows it.
func TestSearchDoesNotReturnHeadingOnlyChunks(t *testing.T) {
	t.Parallel()

	const document = "# Storage\n\n" +
		"## Permissions\n\n" +
		"Permission rules decide who can download each stored file.\n\n" +
		"## Buckets\n\n" +
		"Buckets group stored files and set upload limits.\n"

	files := fstest.MapFS{"storage.md": {Data: []byte(document)}}
	results := searchFixture(t, files, nil, "storage", 10)

	for name, chunks := range map[string][]knowledge.Chunk{
		"keyword":  results.Keyword,
		"semantic": results.Semantic,
		"hybrid":   results.Hybrid,
	} {
		for rank, chunk := range chunks {
			if headingOnly(chunk.Text) {
				t.Errorf("%s result %d is a heading with no content: %q", name, rank+1, chunk.Text)
			}
		}
	}
}

func headingOnly(text string) bool {
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") {
			return false
		}
	}

	return true
}

// Issue: each chunk is embedded from its own text only. The first chunk of a
// section includes its own heading line but not the parent headings, and the
// following chunks of a long section include no heading at all. Their vectors
// lose what the passage is about: "Rules are evaluated for every request"
// could belong to storage, database or function permissions. The keyword
// index has the same gap, as its heading field holds only the nearest
// heading. Every embedding input should carry the chunk's full heading path.
func TestEmbeddingsIncludeHeadingPath(t *testing.T) {
	t.Parallel()

	const line = "Rules are evaluated for every request and decide who may read each object."

	body := strings.Repeat(line+"\n", 80)
	document := "# Storage\n\n## Permissions\n\n" + body

	fixture := newEmbeddingFixture(t, nil)
	newTestIndex(t, fstest.MapFS{"storage.md": {Data: []byte(document)}}, fixture.embeddings)

	sectionChunks := 0

	for _, input := range fixture.recorded() {
		if !strings.Contains(input, line) {
			continue
		}

		sectionChunks++

		for _, heading := range []string{"Storage", "Permissions"} {
			if !strings.Contains(input, heading) {
				t.Errorf(
					"embedding input for section chunk %d lacks heading %q; it starts with %q",
					sectionChunks, heading, input[:min(len(input), 60)],
				)
			}
		}
	}

	if sectionChunks < 2 {
		t.Fatalf("fixture should split the section into several chunks, got %d", sectionChunks)
	}
}

// Issue: chunk size depends on the source format. A TXT file becomes one chunk
// per paragraph, however short, while a Markdown file becomes one chunk per
// section of up to 4 KiB. The same text is therefore indexed differently by
// file extension. Tiny chunks embed poorly ("Ask support to raise it." says
// nothing about uploads on its own) and get boosted by keyword length
// normalisation, while large ones dilute the topic. Chunk size should be a
// chunker setting that every extracted format shares.
func TestChunkingDoesNotDependOnSourceFormat(t *testing.T) {
	t.Parallel()

	const text = "Uploads are limited to 50 MB per file.\n\n" +
		"Larger files fail with an error.\n\n" +
		"Ask support to raise it.\n"

	chunksFor := func(name string) []string {
		fixture := newEmbeddingFixture(t, nil)
		newTestIndex(t, fstest.MapFS{name: {Data: []byte(text)}}, fixture.embeddings)

		return fixture.recorded()
	}

	if diff := cmp.Diff(chunksFor("limits.md"), chunksFor("limits.txt")); diff != "" {
		t.Errorf("the same text is chunked differently by format (-markdown +txt):\n%s", diff)
	}
}

// Issue: reciprocal rank fusion ignores how strong a match is, and the keyword
// list holds every chunk that shares any single word with the query. Being in
// that list at all adds 1/(60+rank), so a passage that shares only "download"
// with a seven-word question and is the fifth-closest embedding outranks the
// closest embedding:
//
//	best: 1/61         = 0.0164
//	weak: 1/61 + 1/65  = 0.0318
//
// Since every hit is kept, even keyword rank 200 adds 1/260, more than the
// gap between semantic ranks 1 and 5. Natural-language questions share some
// word with most chunks, so hybrid order becomes noisy. Fixes include requiring
// a share of the query terms to match, capping each list before fusion, or
// fusing by score.
func TestWeakKeywordMatchDoesNotOutrankBestSemanticMatch(t *testing.T) {
	t.Parallel()

	const (
		query = "prevent other customers from downloading private documents"
		best  = "Each tenant can only read records that belong to its organization."
		weak  = "Download the CLI from the releases page."
	)

	fillers := []string{
		"Functions run on Node.",
		"Webhooks fire after each insert.",
		"Backups run every night.",
	}
	files := fstest.MapFS{
		"docs.txt": {Data: []byte(strings.Join(append([]string{best, weak}, fillers...), "\n\n"))},
	}
	vectors := map[string][]float64{
		query:      {1, 0, 0, 0},
		best:       {1, 0, 0, 0},
		fillers[0]: {0.6, 1, 0, 0},
		fillers[1]: {0.5, 1, 0, 0},
		fillers[2]: {0.4, 1, 0, 0},
		weak:       {0.2, 1, 0, 0},
	}

	results := searchFixture(t, files, vectors, query, 3)

	if rank := textRank(results.Semantic, best); rank != 1 {
		t.Fatalf("fixture should make %q the closest embedding, got rank %d", best, rank)
	}

	if diff := cmp.Diff(best, results.Hybrid[0].Text); diff != "" {
		t.Errorf("a one-word keyword match outranks the closest embedding (-want +got):\n%s", diff)
	}
}

// Issue: Search always returns up to limit passages. Semantic search ranks
// every chunk, and hybrid fills its list from that ranking, so a query that
// shares no word with the corpus and whose embedding is orthogonal to every
// chunk still gets a full, confidently ordered answer. An LLM tool given these
// passages will answer from them. Passages with no evidence of relevance
// should not be returned.
func TestIrrelevantQueryReturnsNoResults(t *testing.T) {
	t.Parallel()

	const (
		query   = "pizza recipe with basil"
		buckets = "Buckets hold uploads."
		hooks   = "Webhooks fire on insert."
	)

	files := fstest.MapFS{"docs.txt": {Data: []byte(buckets + "\n\n" + hooks + "\n")}}
	vectors := map[string][]float64{
		query:   {0, 0, 1, 0},
		buckets: {1, 0, 0, 0},
		hooks:   {0, 1, 0, 0},
	}

	results := searchFixture(t, files, vectors, query, 2)

	for name, chunks := range map[string][]knowledge.Chunk{
		"keyword":  results.Keyword,
		"semantic": results.Semantic,
		"hybrid":   results.Hybrid,
	} {
		if len(chunks) != 0 {
			t.Errorf("%s returned passages with no relevance: %q", name, chunkTexts(chunks))
		}
	}
}

// Issue: results carry no scores. A caller cannot tell a strong match from the
// least bad one, cannot apply a threshold, and cannot see why fusion ordered
// passages as it did. The LLM tool, and anyone tuning ranking, needs at least
// the score of each passage in each list.
func TestResultsIncludeScores(t *testing.T) {
	t.Parallel()

	const passage = "Buckets group uploaded files and set size limits."

	files := fstest.MapFS{"buckets.txt": {Data: []byte(passage + "\n")}}
	vectors := map[string][]float64{
		passage:         {1, 0, 0, 0},
		"bucket limits": {1, 0, 0, 0},
	}

	results := searchFixture(t, files, vectors, "bucket limits", 1)

	encoded, err := json.Marshal(results)
	if err != nil {
		t.Fatal(err)
	}

	var lists map[string][]map[string]any
	if err := json.Unmarshal(encoded, &lists); err != nil {
		t.Fatal(err)
	}

	for name, entries := range lists {
		for rank, entry := range entries {
			keys := slices.Sorted(maps.Keys(entry))
			if !slices.ContainsFunc(keys, func(key string) bool {
				return strings.Contains(strings.ToLower(key), "score")
			}) {
				t.Errorf("%s result %d has no score: %v", name, rank+1, keys)
			}
		}
	}
}

// Issue: bleve's "en" analyser keeps dotted and underscored names as single
// tokens and then stems them: storage.files becomes "storage.fil" and Node.js
// becomes "node.j". A search for one part of the name misses every passage
// that only uses the full name. Technical documents are full of such names
// (tables, columns, packages, hosts). The keyword index should index both the
// whole name and its parts.
func TestKeywordSearchMatchesPartsOfTechnicalNames(t *testing.T) {
	t.Parallel()

	const unrelated = "Buckets hold uploads."

	tests := []struct {
		name   string
		query  string
		target string
	}{
		{
			name:   "dotted table name",
			query:  "files",
			target: "Metadata rows live in storage.files.",
		},
		{
			name:   "snake_case column",
			query:  "user id",
			target: "Every row stores its owner in user_id.",
		},
		{
			name:   "dotted product name",
			query:  "node",
			target: "Functions run on Node.js.",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			files := fstest.MapFS{
				"docs.txt": {Data: []byte(tt.target + "\n\n" + unrelated + "\n")},
			}
			results := searchFixture(t, files, nil, tt.query, 2)

			if textRank(results.Keyword, tt.target) == 0 {
				t.Errorf(
					"keyword search for %q misses %q; got %q",
					tt.query, tt.target, chunkTexts(results.Keyword),
				)
			}
		})
	}
}

// Issue: chunk text is indexed and embedded with its markup. Link targets and
// image paths become keywords, so a passage about webhooks matches "storage"
// because it links to a storage page. Extraction should keep the visible text
// and drop markup; every format has an equivalent (HTML attributes, DOCX field
// codes, PDF annotations).
func TestMarkupIsNotIndexedAsContent(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		document string
	}{
		{
			name: "link target",
			document: "Webhooks fire after each insert. " +
				"See [the guide](https://docs.nhost.io/products/storage/overview).\n",
		},
		{
			name: "image path",
			document: "Webhooks fire after each insert.\n\n" +
				"![Diagram](./images/storage-architecture.png)\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			files := fstest.MapFS{"webhooks.md": {Data: []byte(tt.document)}}
			results := searchFixture(t, files, nil, "storage", 2)

			if len(results.Keyword) != 0 {
				t.Errorf(
					"keyword search for %q matches markup only: %q",
					"storage", chunkTexts(results.Keyword),
				)
			}
		})
	}
}

// Issue: identical passages are returned separately. Copied READMEs, versioned
// documentation and boilerplate repeat the same paragraph across files, and
// every copy ranks the same, so they take every result slot and push out the
// passage with new information. Results should not repeat a passage.
func TestDuplicatePassagesDoNotFillResults(t *testing.T) {
	t.Parallel()

	const (
		query     = "upload cap"
		duplicate = "Uploads are capped at 50 MB per file."
		distinct  = "Ask support to raise the upload cap for your project."
	)

	files := fstest.MapFS{
		"v1/limits.txt": {Data: []byte(duplicate + "\n")},
		"v2/limits.txt": {Data: []byte(duplicate + "\n")},
		"v3/limits.txt": {Data: []byte(duplicate + "\n")},
		"support.txt":   {Data: []byte(distinct + "\n")},
	}
	vectors := map[string][]float64{
		query:     {1, 0, 0, 0},
		duplicate: {1, 0, 0, 0},
		distinct:  {0.9, 0.1, 0, 0},
	}

	results := searchFixture(t, files, vectors, query, 3)

	for name, chunks := range map[string][]knowledge.Chunk{
		"keyword":  results.Keyword,
		"semantic": results.Semantic,
		"hybrid":   results.Hybrid,
	} {
		texts := chunkTexts(chunks)

		unique := slices.Compact(slices.Sorted(slices.Values(texts)))
		if len(unique) != len(texts) {
			t.Errorf("%s results repeat a passage: %q", name, texts)
		}
	}
}

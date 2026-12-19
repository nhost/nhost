package cmd

import (
	"errors"
	"flag"
	"testing"

	"github.com/nhost/nhost/services/ai/cmd/mock"
	"github.com/urfave/cli/v2"
	"go.uber.org/mock/gomock"
)

func TestKnowledgeIndexConfiguration(t *testing.T) {
	t.Parallel()

	const (
		declared = `[{"name":"local","base_url":"http://localhost:11434/v1"}]`
		valid    = `{"provider":"local","model":"test","dimensions":3}`
	)

	tests := []struct {
		name    string
		raw     string
		enabled bool
		wantErr error
	}{
		{name: "disabled"},
		{name: "blank", raw: "  "},
		{name: "enabled", raw: valid, enabled: true},
		{
			name:    "unknown",
			raw:     `{"provider":"other","model":"test","dimensions":1}`,
			wantErr: errUnknownProvider,
		},
		{
			name:    "legacy key only",
			raw:     `{"provider":"openai","model":"test","dimensions":1}`,
			wantErr: errUnknownProvider,
		},
		{
			name:    "missing model",
			raw:     `{"provider":"local","dimensions":1}`,
			wantErr: errKnowledgeEmbedding,
		},
		{
			name:    "missing dimensions",
			raw:     `{"provider":"local","model":"test"}`,
			wantErr: errKnowledgeEmbedding,
		},
		{
			name:    "duplicate",
			raw:     `{"provider":"local","provider":"local","model":"test","dimensions":1}`,
			wantErr: errKnowledgeEmbedding,
		},
		{
			name:    "unknown field",
			raw:     `{"provider":"local","url":"hidden"}`,
			wantErr: errKnowledgeEmbedding,
		},
		{name: "invalid JSON", raw: valid + valid, wantErr: errKnowledgeEmbedding},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			set := flag.NewFlagSet("test", flag.ContinueOnError)
			set.String(flagEmbeddingProviders, declared, "")
			set.String(flagKnowledgeEmbedding, tt.raw, "")
			// No calls expected: even a declared provider must never receive
			// managed input without a separately enabled worker.
			provider := mock.NewMockembeddingsGenerator(gomock.NewController(t))

			idx, db, err := buildKnowledgeIndex(
				cli.NewContext(nil, set, nil),
				map[string]embeddingsGenerator{
					"local": provider, "openai": provider,
				},
			)
			if db != nil {
				defer db.Close()

				if db.Stats().MaxOpenConnections != 2 {
					t.Fatal("index pool must be bounded independently")
				}
			}

			if !errors.Is(err, tt.wantErr) || (idx != nil) != tt.enabled ||
				(db != nil) != tt.enabled {
				t.Fatalf("index=%t pool=%t error=%v", idx != nil, db != nil, err)
			}
		})
	}
}

func TestKnowledgeIndexFlags(t *testing.T) {
	t.Setenv("KNOWLEDGE_EMBEDDING", "environment")
	t.Setenv("KNOWLEDGE_STORAGE_URL", "environment")

	command := CommandServe()
	want := "environment"
	command.Action = func(c *cli.Context) error {
		for _, name := range []string{flagKnowledgeEmbedding, flagKnowledgeStorageURL} {
			if got := c.String(name); got != want {
				t.Errorf("%s: expected %q", name, want)
			}
		}

		return nil
	}
	app := cli.NewApp()

	app.Commands = []*cli.Command{command}
	if err := app.Run([]string{"ai", "serve"}); err != nil {
		t.Fatal(err)
	}

	want = "cli"

	if err := app.Run(
		[]string{"ai", "serve", "--knowledge-embedding=cli", "--knowledge-storage-url=cli"},
	); err != nil {
		t.Fatal(err)
	}
}

func TestKnowledgeFileWorker(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name, endpoint   string
		enabled, invalid bool
	}{
		{name: "disabled"},
		{name: "enabled", endpoint: "http://storage:8000/v1", enabled: true},
		{name: "invalid", endpoint: "not a URL", invalid: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			set := flag.NewFlagSet("test", flag.ContinueOnError)
			set.String(flagKnowledgeStorageURL, tt.endpoint, "")
			set.String(flagHasuraGraphqlAdminSecret, "fixture", "")

			worker, db, err := buildKnowledgeFiles(cli.NewContext(nil, set, nil))
			if db != nil {
				defer db.Close()

				if db.Stats().MaxOpenConnections != 2 {
					t.Fatal("expected bounded file index pool")
				}
			}

			if (worker != nil) != tt.enabled || (db != nil) != tt.enabled ||
				(err != nil) != tt.invalid {
				t.Fatalf("file worker=%t pool=%t error=%v", worker != nil, db != nil, err)
			}
		})
	}
}

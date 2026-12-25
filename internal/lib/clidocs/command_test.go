package clidocs_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nhost/nhost/internal/lib/clidocs"
	"github.com/urfave/cli/v3"
)

const renderedDocs = "# reference\n"

var errRender = errors.New("render failed")

// runDocs runs "<root> docs args..." with MarkdownCommand as the root's docs
// subcommand and returns the command the renderer received and the command error.
func runDocs(
	t *testing.T, render func(*cli.Command) (string, error), args ...string,
) (*cli.Command, error) {
	t.Helper()

	var rendered *cli.Command

	root := &cli.Command{
		Name: "service",
		Commands: []*cli.Command{
			clidocs.MarkdownCommand(func(cmd *cli.Command) (string, error) {
				rendered = cmd

				return render(cmd)
			}),
		},
		ExitErrHandler: func(context.Context, *cli.Command, error) {},
	}

	if err := root.Run(t.Context(), append([]string{"service", "docs"}, args...)); err != nil {
		return rendered, fmt.Errorf("running docs: %w", err)
	}

	return rendered, nil
}

func TestMarkdownCommandOutputFile(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		existing string
	}{
		{name: "creates the file", existing: ""},
		{name: "truncates a longer file", existing: strings.Repeat("stale\n", 10)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			output := filepath.Join(t.TempDir(), "docs.md")
			if tt.existing != "" {
				if err := os.WriteFile(output, []byte(tt.existing), 0o600); err != nil {
					t.Fatal(err)
				}
			}

			root, err := runDocs(t, func(*cli.Command) (string, error) {
				return renderedDocs, nil
			}, "--output", output)
			if err != nil {
				t.Fatalf("docs --output: %v", err)
			}

			if root == nil || root.Name != "service" {
				t.Errorf("rendered command %q, want the root command", root.Name)
			}

			got, err := os.ReadFile(output)
			if err != nil {
				t.Fatal(err)
			}

			if string(got) != renderedDocs {
				t.Errorf("output file = %q, want %q", got, renderedDocs)
			}
		})
	}
}

func TestMarkdownCommandErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		render  func(*cli.Command) (string, error)
		intoDir bool
		message string
	}{
		{
			name:    "render error",
			render:  func(*cli.Command) (string, error) { return "", errRender },
			intoDir: false,
			message: "failed to generate markdown documentation: render failed",
		},
		{
			name:    "output is a directory",
			render:  func(*cli.Command) (string, error) { return renderedDocs, nil },
			intoDir: true,
			message: "failed to open output file: ",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var args []string
			if tt.intoDir {
				args = []string{"--output", t.TempDir()}
			}

			_, err := runDocs(t, tt.render, args...)

			var exit cli.ExitCoder
			if !errors.As(err, &exit) || exit.ExitCode() != 1 {
				t.Fatalf("error = %v, want exit status 1", err)
			}

			if !strings.Contains(err.Error(), tt.message) {
				t.Errorf("error = %q, want it to contain %q", err, tt.message)
			}
		})
	}
}

// Replacing os.Stdout is process-wide, so this test does not run in parallel.
func TestMarkdownCommandStdout(t *testing.T) { //nolint:paralleltest // Replaces os.Stdout.
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}

	stdout := os.Stdout
	os.Stdout = writer

	t.Cleanup(func() { os.Stdout = stdout })

	_, runErr := runDocs(t, func(*cli.Command) (string, error) {
		return renderedDocs, nil
	})

	os.Stdout = stdout

	// The command closes the stdout it wrote to, which ends the pipe.
	got, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}

	if runErr != nil {
		t.Fatalf("docs: %v", runErr)
	}

	if string(got) != renderedDocs {
		t.Errorf("stdout = %q, want %q", got, renderedDocs)
	}
}

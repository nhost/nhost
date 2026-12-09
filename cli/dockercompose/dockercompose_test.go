package dockercompose_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nhost/nhost/cli/dockercompose"
)

func TestWrapperForwardsStdin(t *testing.T) {
	root := t.TempDir()
	t.Setenv("PATH", root+string(os.PathListSeparator)+os.Getenv("PATH"))
	out := filepath.Join(root, "out")
	t.Setenv("OUTPUT_FILE", out)

	if err := os.WriteFile(
		filepath.Join(root, "docker"),
		[]byte("#!/bin/sh\ncat > \"$OUTPUT_FILE\"\n"),
		0o700,
	); err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(root, "input")

	const input = `{"type":"export_metadata"}`
	if err := os.WriteFile(path, []byte(input), 0o600); err != nil {
		t.Fatal(err)
	}

	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}

	stdin := os.Stdin
	os.Stdin = file
	t.Cleanup(func() {
		os.Stdin = stdin

		if err := file.Close(); err != nil {
			t.Error(err)
		}
	})

	dc := dockercompose.New(root, filepath.Join(root, "compose.yml"), "test")
	if err := dc.Wrapper(t.Context(), "exec", "-T", "graphql", "cat"); err != nil {
		t.Fatal(err)
	}

	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}

	if string(got) != input {
		t.Errorf("Docker received %q, want %q", got, input)
	}
}

package dockercompose_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/nhost/nhost/cli/dockercompose"
)

func TestRemoveEngineTraefik(t *testing.T) {
	const (
		lookup = "ps --all --quiet --filter label=com.docker.compose.project=other-project " +
			"--filter label=com.docker.compose.service=traefik --filter label=io.nhost.cli.engine-routes=true\n"
		remove = "compose --project-directory /project -f /project/compose.yaml -p other-project rm --stop --force traefik\n"
	)

	tests := []struct {
		name    string
		found   bool
		fail    string
		want    string
		wantErr string
	}{
		{"no match", false, "", lookup, ""},
		{"match", true, "", lookup + remove, ""},
		{"lookup fails", false, "ps", lookup, "looking up engine Traefik"},
		{"removal fails", true, "compose", lookup + remove, "removing engine Traefik"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			log := filepath.Join(root, "commands")
			t.Setenv("PATH", root)
			t.Setenv("DOCKER_LOG", log)
			t.Setenv("FAIL", tt.fail)
			t.Setenv("FOUND", strconv.FormatBool(tt.found))

			const docker = `#!/bin/sh
printf '%s\n' "$*" >> "$DOCKER_LOG"
if [ "$1" = ps ] && [ "$FOUND" = true ]; then echo abc123; fi
[ "$1" != "$FAIL" ]
`
			if err := os.WriteFile(
				filepath.Join(root, "docker"),
				[]byte(docker),
				0o700,
			); err != nil {
				t.Fatal(err)
			}

			dc := dockercompose.New("/project", "/project/compose.yaml", "other-project")

			err := dc.RemoveEngineTraefik(t.Context())
			if tt.wantErr == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if _, ok := errors.AsType[*exec.ExitError](err); !ok || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("got %v, want wrapped exit error about %s", err, tt.wantErr)
			}

			data, err := os.ReadFile(log)
			if err != nil {
				t.Fatal(err)
			}

			if string(data) != tt.want {
				t.Errorf("got %q, want %q", data, tt.want)
			}
		})
	}
}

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

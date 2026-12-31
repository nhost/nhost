package dockercompose_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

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

func TestWaitForEngineRoutes(t *testing.T) {
	const (
		docker = `#!/bin/sh
set -e
while [ "$1" != -c ]; do
    printf '%s ' "$1" >> "$LOG"
    shift
done
printf '%s\n' "$1" >> "$LOG"
if [ "$TIMEOUT" = true ]; then exit 124; fi
exec /bin/sh "$@"
`
		curl = `#!/bin/sh
printf 'curl %s\n' "$*" >> "$LOG"
if [ "$7" = "$NOT_READY" ] && [ ! -f "$LOG.retried" ]; then exit 22; fi
`
		sleep = `#!/bin/sh
printf 'sleep %s\n' "$*" >> "$LOG"
: > "$LOG.retried"
`
		command = "compose --project-directory /project -f /project/compose.yaml -p test " +
			"exec -T --interactive=false graphql timeout 180 sh -c\n"
		auth    = "http://hasura-auth-service:4000/healthz"
		storage = "http://hasura-storage-service:5000/healthz"
		probe   = "curl --fail --silent --output /dev/null --max-time 5 "
		both    = probe + auth + "\n" + probe + storage + "\n"
		retry   = command + both + "sleep 2\n" + both
	)

	tests := []struct {
		name     string
		notReady string
		timeout  bool
		want     string
	}{
		{"ready", "", false, command + both},
		{"Auth returns 404", auth, false, retry},
		{"Storage returns 404", storage, false, retry},
		{"timeout", "", true, command},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			log := filepath.Join(root, "commands")
			t.Setenv("PATH", root)
			t.Setenv("LOG", log)
			t.Setenv("NOT_READY", tt.notReady)
			t.Setenv("TIMEOUT", strconv.FormatBool(tt.timeout))

			for name, script := range map[string]string{"docker": docker, "curl": curl, "sleep": sleep} {
				if err := os.WriteFile(
					filepath.Join(root, name),
					[]byte(script),
					0o700,
				); err != nil {
					t.Fatal(err)
				}
			}

			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()

			dc := dockercompose.New("/project", "/project/compose.yaml", "test")

			err := dc.WaitForEngineRoutes(ctx)
			if tt.timeout {
				exit, ok := errors.AsType[*exec.ExitError](err)
				if !ok || exit.ExitCode() != 124 ||
					!strings.Contains(err.Error(), "private Auth and Storage routes") {
					t.Fatalf("expected a wrapped timeout for the private routes, got %v", err)
				}
			} else if err != nil {
				t.Fatal(err)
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

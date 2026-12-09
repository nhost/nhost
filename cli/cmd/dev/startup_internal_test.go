package dev

import (
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/nhost/nhost/cli/clienv"
	"github.com/nhost/nhost/cli/dockercompose"
)

func TestStartProject(t *testing.T) { //nolint:paralleltest // Uses a process-wide PATH override.
	const (
		startBase = "up -d --wait --remove-orphans auth graphql postgres"
		startRun  = "up -d --wait --wait-timeout 180 --remove-orphans run-example"
		stopRun   = "stop run-example"
		hasura    = "exec -T --interactive=false console hasura-cli "
		endpoint  = " --endpoint http://graphql:8080"
		flags     = " --skip-update-check"
		all       = " --all-databases" + flags
		migrate   = hasura + "migrate apply" + endpoint + all
	)

	baseCommands := []string{
		startBase,
		migrate,
		hasura + "metadata apply" + endpoint + flags,
		hasura + "seed apply" + endpoint + all,
		"restart auth",
		startBase,
		hasura + "metadata export" + endpoint + flags,
		hasura + "metadata reload" + endpoint + flags,
	}
	tests := []struct {
		name           string
		services       []string
		failMigrations bool
		want           []string
	}{
		{
			name:           "starts Run after metadata",
			services:       []string{"postgres", "auth", "graphql", "run-example"},
			failMigrations: false,
			want:           slices.Concat([]string{stopRun}, baseCommands, []string{startRun}),
		},
		{
			name:           "skips Run after migration error",
			services:       []string{"postgres", "auth", "graphql", "run-example"},
			failMigrations: true,
			want:           []string{stopRun, startBase, migrate},
		},
		{
			name:           "starts only the base stack without Run services",
			services:       []string{"postgres", "auth", "graphql"},
			failMigrations: false,
			want:           baseCommands,
		},
	}

	for _, tt := range tests { //nolint:paralleltest // Uses a process-wide PATH override.
		t.Run(tt.name, func(t *testing.T) {
			testStartProject(t, tt.services, tt.failMigrations, tt.want)
		})
	}
}

func testStartProject(t *testing.T, services []string, failMigrations bool, want []string) {
	t.Helper()

	ce, dc, log := prepareStartupFixture(t, failMigrations)

	file := &dockercompose.ComposeFile{
		Services: make(map[string]*dockercompose.Service, len(services)),
		Volumes:  nil,
	}
	for _, service := range services {
		file.Services[service] = nil
	}

	err := startProject(t.Context(), ce, dc, file, true)
	if (err != nil) != failMigrations {
		t.Fatalf("startProject returned %v (failMigrations=%t)", err, failMigrations)
	}

	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}

	if diff := cmp.Diff(want, strings.Split(strings.TrimSpace(string(data)), "\n")); diff != "" {
		t.Error(diff)
	}
}

func prepareStartupFixture(
	t *testing.T,
	failMigrations bool,
) (*clienv.CliEnv, *dockercompose.DockerCompose, string) {
	t.Helper()

	root := t.TempDir()

	nhostFolder := filepath.Join(root, "nhost")
	for _, dir := range []string{"migrations/default", "metadata", "seeds/default"} {
		if err := os.MkdirAll(filepath.Join(nhostFolder, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}

	if err := os.WriteFile(
		filepath.Join(nhostFolder, "metadata", "version.yaml"),
		nil,
		0o600,
	); err != nil {
		t.Fatal(err)
	}

	log := filepath.Join(root, "commands")
	t.Setenv("PATH", root+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("DOCKER_LOG", log)

	fail := "0"
	if failMigrations {
		fail = "1"
	}

	t.Setenv("FAIL_MIGRATIONS", fail)

	const docker = `#!/bin/sh
shift 7
printf '%s\n' "$*" >> "$DOCKER_LOG"
case "$*" in
  *'migrate apply'*) [ "${FAIL_MIGRATIONS:-0}" = 0 ] ;;
esac
`
	if err := os.WriteFile(filepath.Join(root, "docker"), []byte(docker), 0o700); err != nil {
		t.Fatal(err)
	}

	ce := clienv.New(io.Discard, io.Discard,
		clienv.NewPathStructure(root, root, root, nhostFolder), "", "", "", "", "", "test", "local")
	dc := dockercompose.New(root, filepath.Join(root, "compose.yaml"), "test")

	return ce, dc, log
}

func TestParseRunServiceHealthChecks(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		input   string
		want    map[string][]string
		wantErr bool
	}{
		{name: "empty input", input: "", want: map[string][]string{}, wantErr: false},
		{
			name:  "commands",
			input: `{"ai":["ai","healthcheck"],"another":["exec","--with=a,b"]}`,
			want: map[string][]string{
				"ai":      {"ai", "healthcheck"},
				"another": {"exec", "--with=a,b"},
			},
			wantErr: false,
		},
		{name: "null", input: `null`, want: nil, wantErr: true},
		{name: "not an object", input: `[]`, want: nil, wantErr: true},
		{name: "command not an array", input: `{"ai":"ai healthcheck"}`, want: nil, wantErr: true},
		{name: "empty command", input: `{"ai":[]}`, want: nil, wantErr: true},
		{name: "blank executable", input: `{"ai":[" "]}`, want: nil, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := parseRunServiceHealthChecks(tt.input)
			if (err != nil) != tt.wantErr {
				t.Fatalf("parseRunServiceHealthChecks returned %v (wantErr=%t)", err, tt.wantErr)
			}

			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Error(diff)
			}
		})
	}
}

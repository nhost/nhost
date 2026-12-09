package dev

import (
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/nhost/nhost/cli/clienv"
	"github.com/nhost/nhost/cli/dockercompose"
)

func TestStartProject(t *testing.T) { //nolint:paralleltest // Uses a process-wide PATH override.
	const (
		startPrefix = "up -d --wait --remove-orphans "
		startBase   = startPrefix + "auth graphql postgres"
		startCore   = startBase + " storage"
		withConsole = startPrefix + "auth console graphql postgres storage"
		startRun    = "up -d --wait --wait-timeout 180 --remove-orphans run-example"
		stopRun     = "stop run-example"
		restartRun  = "restart run-example"
		waitStorage = "exec -T --interactive=false graphql curl --fail --silent --show-error --output /dev/null " +
			"--retry 90 --retry-connrefused --retry-delay 2 --retry-max-time 180 --max-time 5 http://storage:5000/healthz"
		hasura   = "exec -T --interactive=false console hasura-cli "
		endpoint = " --endpoint http://graphql:8080"
		flags    = " --skip-update-check"
		all      = " --all-databases" + flags
		migrate  = hasura + "migrate apply" + endpoint + all
		reload   = hasura + "metadata reload" + endpoint + flags
	)

	projectCommands := []string{
		migrate,
		hasura + "metadata apply" + endpoint + flags,
		hasura + "seed apply" + endpoint + all,
	}
	runStack := []string{"postgres", "auth", "console", "graphql", "storage", "run-example"}
	initializeRunStack := slices.Concat(
		[]string{stopRun, startCore, waitStorage, startRun, withConsole},
		projectCommands,
		[]string{"restart storage auth", withConsole},
	)
	tests := []struct {
		name       string
		services   []string
		failOnLast bool
		want       []string
	}{
		{
			name:       "starts Run before project initialization and restarts it afterward without exporting metadata",
			services:   runStack,
			failOnLast: false,
			want:       slices.Concat(initializeRunStack, []string{restartRun, startRun, reload}),
		},
		{
			name:       "starts and restarts Run without Auth",
			services:   []string{"postgres", "console", "graphql", "storage", "run-example"},
			failOnLast: false,
			want: slices.Concat(
				[]string{
					stopRun, startPrefix + "graphql postgres storage", waitStorage, startRun,
					startPrefix + "console graphql postgres storage",
				},
				projectCommands,
				[]string{
					"restart storage",
					startPrefix + "console graphql postgres storage",
					restartRun,
					startRun,
					reload,
				},
			),
		},
		{
			name:       "skips Run and migrations after core readiness error",
			services:   runStack,
			failOnLast: true,
			want:       []string{stopRun, startCore},
		},
		{
			name:       "skips Run and migrations after Storage readiness error",
			services:   runStack,
			failOnLast: true,
			want:       []string{stopRun, startCore, waitStorage},
		},
		{
			name:       "skips migrations after Run readiness error",
			services:   runStack,
			failOnLast: true,
			want:       []string{stopRun, startCore, waitStorage, startRun},
		},
		{
			name:       "skips metadata and seeds after migration error",
			services:   runStack,
			failOnLast: true,
			want:       []string{stopRun, startCore, waitStorage, startRun, withConsole, migrate},
		},
		{
			name:       "skips metadata reload after Run restart error",
			services:   runStack,
			failOnLast: true,
			want:       slices.Concat(initializeRunStack, []string{restartRun}),
		},
		{
			name:       "skips metadata reload after restarted Run readiness error",
			services:   runStack,
			failOnLast: true,
			want:       slices.Concat(initializeRunStack, []string{restartRun, startRun}),
		},
		{
			name:       "restarts Nhost AI after project metadata without exporting managed metadata",
			services:   []string{"ai", "postgres", "auth", "graphql"},
			failOnLast: false,
			want: slices.Concat(
				[]string{startPrefix + "ai auth graphql postgres"},
				projectCommands,
				[]string{"restart auth ai", startPrefix + "ai auth graphql postgres", reload},
			),
		},
		{
			name:       "starts only the base stack without Run services",
			services:   []string{"postgres", "auth", "graphql"},
			failOnLast: false,
			want: slices.Concat(
				[]string{startBase},
				projectCommands,
				[]string{
					"restart auth",
					startBase,
					hasura + "metadata export" + endpoint + flags,
					reload,
				},
			),
		},
	}

	for _, tt := range tests { //nolint:paralleltest // Uses a process-wide PATH override.
		t.Run(tt.name, func(t *testing.T) {
			testStartProject(t, tt.services, tt.failOnLast, tt.want)
		})
	}
}

func testStartProject(t *testing.T, services []string, failOnLast bool, want []string) {
	t.Helper()

	failAt := 0
	if failOnLast {
		failAt = len(want)
	}

	ce, dc, log := prepareStartupFixture(t, failAt)

	file := &dockercompose.ComposeFile{
		Services: make(map[string]*dockercompose.Service, len(services)),
		Volumes:  nil,
	}
	for _, service := range services {
		file.Services[service] = nil
	}

	if slices.Contains(services, "ai") {
		file.Services["ai"] = &dockercompose.Service{Image: "nhost/ai:0.1.0"}
	}

	err := startProject(t.Context(), ce, dc, file, true)
	if (err != nil) != failOnLast {
		t.Fatalf("startProject returned %v (failOnLast=%t)", err, failOnLast)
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
	failAt int,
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

	t.Setenv("FAIL_AT", strconv.Itoa(failAt))

	const docker = `#!/bin/sh
set -e
shift 7
printf '%s\n' "$*" >> "$DOCKER_LOG"
[ "$(wc -l < "$DOCKER_LOG")" -ne "$FAIL_AT" ]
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

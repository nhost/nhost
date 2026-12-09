package dev

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/nhost/nhost/cli/clienv"
	"github.com/nhost/nhost/cli/dockercompose"
)

func TestStartProjectStartsRunAfterMetadata(t *testing.T) { //nolint:paralleltest // Uses a process-wide PATH override.
	testStartProject(t, false)
}

func TestStartProjectSkipsRunAfterMigrationError(t *testing.T) { //nolint:paralleltest // Uses a process-wide PATH override.
	testStartProject(t, true)
}

func testStartProject(t *testing.T, failMigrations bool) {
	t.Helper()

	ce, dc, log := prepareStartupFixture(t, failMigrations)

	file := &dockercompose.ComposeFile{
		Services: map[string]*dockercompose.Service{
			"postgres": nil, "auth": nil, "graphql": nil, "run-example": nil,
		},
		Volumes: nil,
	}

	err := startProject(t.Context(), ce, dc, file, true)
	if (err != nil) != failMigrations {
		t.Fatalf("startProject returned %v (failMigrations=%t)", err, failMigrations)
	}

	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}

	const (
		start    = "up -d --wait --wait-timeout 180 --remove-orphans "
		hasura   = "exec -T --interactive=false console hasura-cli "
		endpoint = " --endpoint http://graphql:8080"
		flags    = " --skip-update-check"
		all      = " --all-databases" + flags
	)

	want := []string{
		"stop run-example",
		start + "auth graphql postgres",
		hasura + "migrate apply" + endpoint + all,
	}
	if !failMigrations {
		want = append(want,
			hasura+"metadata apply"+endpoint+flags,
			hasura+"seed apply"+endpoint+all,
			"restart auth",
			start+"auth graphql postgres",
			hasura+"metadata export"+endpoint+flags,
			hasura+"metadata reload"+endpoint+flags,
			start+"run-example",
		)
	}

	if diff := cmp.Diff(want, strings.Split(strings.TrimSpace(string(data)), "\n")); diff != "" {
		t.Error(diff)
	}
}

func prepareStartupFixture(t *testing.T, failMigrations bool) (*clienv.CliEnv, *dockercompose.DockerCompose, string) {
	t.Helper()

	root := t.TempDir()

	nhostFolder := filepath.Join(root, "nhost")
	for _, dir := range []string{"migrations/default", "metadata", "seeds/default"} {
		if err := os.MkdirAll(filepath.Join(nhostFolder, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}

	if err := os.WriteFile(filepath.Join(nhostFolder, "metadata", "version.yaml"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	log := filepath.Join(root, "commands")
	t.Setenv("PATH", root+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("DOCKER_LOG", log)

	if failMigrations {
		t.Setenv("FAIL_MIGRATIONS", "1")
	}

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

	want := map[string][]string{"ai": {"ai", "healthcheck"}, "another": {"exec", "--with=a,b"}}

	got, err := parseRunServiceHealthChecks(`{"ai":["ai","healthcheck"],"another":["exec","--with=a,b"]}`)
	if err != nil {
		t.Fatal(err)
	}

	if diff := cmp.Diff(want, got); diff != "" {
		t.Error(diff)
	}

	for _, input := range []string{`null`, `[]`, `{"ai":"ai healthcheck"}`, `{"ai":[]}`, `{"ai":[" "]}`} {
		if _, err := parseRunServiceHealthChecks(input); err == nil {
			t.Errorf("unexpectedly accepted %s", input)
		}
	}
}

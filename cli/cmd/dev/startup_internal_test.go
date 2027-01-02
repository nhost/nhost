package dev

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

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
			name:       "skips metadata reload after metadata export error",
			services:   []string{"postgres", "auth", "graphql"},
			failOnLast: true,
			want: slices.Concat(
				[]string{startBase},
				projectCommands,
				[]string{
					"restart auth",
					startBase,
					hasura + "metadata export" + endpoint + flags,
				},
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

	err := startProject(t.Context(), ce, dc, file, true, metadataExportTimeout)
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

//nolint:paralleltest // Uses a process-wide PATH override.
func TestStartProjectExportMetadataTimeout(t *testing.T) {
	ce, dc, log := prepareStartupFixture(t, 0)

	const docker = `#!/bin/sh
set -e
shift 7
printf '%s\n' "$*" >> "$DOCKER_LOG"
case "$*" in
  *"metadata export"*)
    exec sleep 10
    ;;
esac
`
	if err := os.WriteFile(
		filepath.Join(filepath.Dir(log), "docker"),
		[]byte(docker),
		0o700,
	); err != nil {
		t.Fatal(err)
	}

	file := &dockercompose.ComposeFile{
		Services: map[string]*dockercompose.Service{
			"postgres": nil,
			"auth":     nil,
			"graphql":  nil,
		},
		Volumes: nil,
	}

	err := startProject(t.Context(), ce, dc, file, true, 100*time.Millisecond)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("startProject returned %v, want context.DeadlineExceeded", err)
	}

	if _, ok := errors.AsType[*exec.ExitError](err); !ok {
		t.Fatalf("startProject returned %v, want wrapped *exec.ExitError", err)
	}

	if !strings.Contains(err.Error(), "timed out exporting metadata") {
		t.Fatalf("startProject error %q does not mention timeout", err.Error())
	}

	data, readErr := os.ReadFile(log)
	if readErr != nil {
		t.Fatal(readErr)
	}

	commands := strings.Split(strings.TrimSpace(string(data)), "\n")
	if last := commands[len(commands)-1]; !strings.Contains(last, "metadata export") {
		t.Fatalf("last command = %q, want metadata export (reload must not run)", last)
	}
}

func TestExportMetadata(t *testing.T) { //nolint:paralleltest // Uses a process-wide PATH override.
	tests := []struct {
		name         string
		script       string
		timeout      time.Duration
		wantExitCode *int
		wantTimeout  bool
	}{
		{
			name:         "success",
			script:       "#!/bin/sh\nexit 0\n",
			timeout:      time.Second,
			wantExitCode: nil,
			wantTimeout:  false,
		},
		{
			name:         "non-zero exit",
			script:       "#!/bin/sh\nexit 1\n",
			timeout:      time.Second,
			wantExitCode: new(1),
			wantTimeout:  false,
		},
		{
			name:         "timeout exceeded",
			script:       "#!/bin/sh\nexec sleep 10\n",
			timeout:      100 * time.Millisecond,
			wantExitCode: nil,
			wantTimeout:  true,
		},
	}

	for _, tt := range tests { //nolint:paralleltest // Uses a process-wide PATH override.
		t.Run(tt.name, func(t *testing.T) {
			dc := prepareExportDocker(t, tt.script)

			err := exportMetadata(t.Context(), dc, tt.timeout)
			assertExportMetadataError(t, err, tt.wantExitCode, tt.wantTimeout)
		})
	}
}

func assertExportMetadataError(
	t *testing.T,
	err error,
	wantExitCode *int,
	wantTimeout bool,
) {
	t.Helper()

	if wantTimeout {
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("exportMetadata returned %v, want context.DeadlineExceeded", err)
		}

		if _, ok := errors.AsType[*exec.ExitError](err); !ok {
			t.Fatalf("exportMetadata returned %v, want wrapped *exec.ExitError", err)
		}

		if !strings.Contains(err.Error(), "timed out exporting metadata") {
			t.Fatalf("exportMetadata error %q does not mention timeout", err.Error())
		}

		return
	}

	if wantExitCode == nil {
		if err != nil {
			t.Fatalf("exportMetadata returned %v, want nil", err)
		}

		return
	}

	exitErr, ok := errors.AsType[*exec.ExitError](err)
	if !ok || exitErr.ExitCode() != *wantExitCode {
		t.Fatalf("exportMetadata returned %v, want exit error %d", err, *wantExitCode)
	}

	if errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), "timed out") {
		t.Fatalf("exportMetadata unexpectedly reported timeout: %v", err)
	}
}

func TestExportMetadataParentCanceled(
	t *testing.T,
) {
	readyFile := filepath.Join(t.TempDir(), "ready")
	t.Setenv("READY_FILE", readyFile)

	dc := prepareExportDocker(t, "#!/bin/sh\ntouch \"$READY_FILE\"\nexec sleep 10\n")

	parentCtx, cancel := context.WithCancel(t.Context())
	errCh := make(chan error, 1)

	go func() {
		errCh <- exportMetadata(parentCtx, dc, 5*time.Second)
	}()

	drained := false

	defer func() {
		cancel()

		if !drained {
			if drainErr := <-errCh; drainErr != nil {
				t.Logf("cleanup exportMetadata error: %v", drainErr)
			}
		}
	}()

	waitForFile(t, readyFile, 5*time.Second)
	cancel()

	err := <-errCh
	drained = true

	if err == nil {
		t.Fatal("exportMetadata returned nil, want cancellation error")
	}

	if errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), "timed out") {
		t.Fatalf("exportMetadata misreported cancel as timeout: %v", err)
	}
}

//nolint:paralleltest // Uses a process-wide PATH override.
func TestExportMetadataParentDeadlineFirst(
	t *testing.T,
) {
	dc := prepareExportDocker(t, "#!/bin/sh\nexec sleep 10\n")

	parentCtx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()

	err := exportMetadata(parentCtx, dc, 5*time.Second)
	if err == nil {
		t.Fatal("exportMetadata returned nil, want parent deadline error")
	}

	if !errors.Is(parentCtx.Err(), context.DeadlineExceeded) {
		t.Fatalf("parentCtx.Err() = %v, want context.DeadlineExceeded", parentCtx.Err())
	}

	if strings.Contains(err.Error(), "timed out") ||
		!strings.HasPrefix(err.Error(), "failed to export metadata: ") {
		t.Fatalf("exportMetadata misattributed parent deadline to export timeout: %v", err)
	}
}

//nolint:paralleltest // Uses a process-wide PATH override.
func TestUpErrDownOnError(
	t *testing.T,
) {
	ce, dc, log := prepareStartupFixture(t, 0)
	timeoutErr := fmt.Errorf("timed out exporting metadata: %w", context.DeadlineExceeded)

	err := upErr(ce, dc, true, timeoutErr)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("upErr returned %v, want context.DeadlineExceeded", err)
	}

	data, readErr := os.ReadFile(log)
	if readErr != nil {
		t.Fatal(readErr)
	}

	if diff := cmp.Diff(
		[]string{"down"},
		strings.Split(strings.TrimSpace(string(data)), "\n"),
	); diff != "" {
		t.Error(diff)
	}
}

func prepareExportDocker(t *testing.T, script string) *dockercompose.DockerCompose {
	t.Helper()

	dir := t.TempDir()
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}

	return dockercompose.New(dir, filepath.Join(dir, "compose.yaml"), "test")
}

func waitForFile(t *testing.T, path string, timeout time.Duration) {
	t.Helper()

	deadline := time.Now().Add(timeout)

	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()

	for {
		if _, err := os.Stat(path); err == nil {
			return
		}

		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", path)
		}

		<-ticker.C
	}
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

package dev

import (
	"errors"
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

func TestStartProject(t *testing.T) {
	const (
		startPrefix = "up -d --wait --remove-orphans "
		engineBase  = startPrefix + "console engine graphql postgres traefik"
		engineCore  = startPrefix + "engine graphql postgres traefik"
		waitEngine  = "exec -T --interactive=false graphql timeout 180 sh -c"
		startBase   = startPrefix + "auth graphql postgres"
		startCore   = startBase + " storage"
		withConsole = startPrefix + "auth console graphql postgres storage"
		startRun    = "up -d --wait --wait-timeout 180 --remove-orphans run-example"
		stopRun     = "stop run-example"
		restartRun  = "restart run-example"
		lookup      = "ps --all --quiet --filter label=com.docker.compose.project=test " +
			"--filter label=com.docker.compose.service=traefik --filter label=io.nhost.cli.engine-routes=true"
		remove      = "rm --stop --force traefik"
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
	engineCommands := slices.Concat(
		[]string{engineBase},
		projectCommands,
		[]string{"restart engine", engineBase},
	)
	engineRunStack := []string{"postgres", "engine", "graphql", "console", "traefik", "run-example"}
	engineBeforeRun := []string{stopRun, engineCore, waitEngine}
	engineBeforeRunRestart := slices.Concat(
		engineBeforeRun,
		[]string{startRun},
		engineCommands,
		[]string{waitEngine},
	)
	runStack := []string{"postgres", "auth", "console", "graphql", "storage", "run-example"}
	initializeRunStack := slices.Concat(
		[]string{startCore, waitStorage, startRun, withConsole},
		projectCommands,
		[]string{"restart storage auth", withConsole},
	)
	runCommands := slices.Concat(initializeRunStack, []string{restartRun, startRun, reload})
	tests := []struct {
		name       string
		services   []string
		found      bool
		failOnLast bool
		want       []string
	}{
		{
			name:       "engine without Run",
			services:   []string{"postgres", "engine", "graphql", "console", "traefik"},
			failOnLast: false,
			want: slices.Concat(
				engineCommands,
				[]string{hasura + "metadata export" + endpoint + flags, reload},
			),
		},
		{
			name:       "engine with Run",
			services:   engineRunStack,
			failOnLast: false,
			want: slices.Concat(
				engineBeforeRunRestart,
				[]string{restartRun, startRun, reload},
			),
		},
		{
			name:       "skips Run and migrations when private routes fail before startup",
			services:   engineRunStack,
			failOnLast: true,
			want:       engineBeforeRun,
		},
		{
			name:       "skips Run restart when private routes fail after engine restart",
			services:   engineRunStack,
			failOnLast: true,
			want:       engineBeforeRunRestart,
		},
		{
			name:       "starts Run before project initialization and restarts it afterward without exporting metadata",
			services:   runStack,
			failOnLast: false,
			want:       slices.Concat([]string{stopRun, lookup}, runCommands),
		},
		{
			name:       "releases private aliases before starting standalone services",
			services:   runStack,
			found:      true,
			failOnLast: false,
			want:       slices.Concat([]string{stopRun, lookup, remove}, runCommands),
		},
		{
			name:       "stops after engine Traefik lookup fails",
			services:   runStack,
			failOnLast: true,
			want:       []string{stopRun, lookup},
		},
		{
			name:       "stops after engine Traefik removal fails",
			services:   runStack,
			found:      true,
			failOnLast: true,
			want:       []string{stopRun, lookup, remove},
		},
		{
			name:       "starts and restarts Run without Auth",
			services:   []string{"postgres", "console", "graphql", "storage", "run-example"},
			failOnLast: false,
			want: slices.Concat(
				[]string{
					stopRun,
					lookup,
					startPrefix + "graphql postgres storage",
					waitStorage,
					startRun,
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
			want:       []string{stopRun, lookup, startCore},
		},
		{
			name:       "skips Run and migrations after Storage readiness error",
			services:   runStack,
			failOnLast: true,
			want:       []string{stopRun, lookup, startCore, waitStorage},
		},
		{
			name:       "skips migrations after Run readiness error",
			services:   runStack,
			failOnLast: true,
			want:       []string{stopRun, lookup, startCore, waitStorage, startRun},
		},
		{
			name:       "skips metadata and seeds after migration error",
			services:   runStack,
			failOnLast: true,
			want: []string{
				stopRun,
				lookup,
				startCore,
				waitStorage,
				startRun,
				withConsole,
				migrate,
			},
		},
		{
			name:       "skips metadata reload after Run restart error",
			services:   runStack,
			failOnLast: true,
			want: slices.Concat(
				[]string{stopRun, lookup},
				initializeRunStack,
				[]string{restartRun},
			),
		},
		{
			name:       "skips metadata reload after restarted Run readiness error",
			services:   runStack,
			failOnLast: true,
			want: slices.Concat(
				[]string{stopRun, lookup},
				initializeRunStack,
				[]string{restartRun, startRun},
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

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("ENGINE_TRAEFIK_PRESENT", strconv.FormatBool(tt.found))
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
if [ "$1" = compose ]; then shift 7; fi
# Keep one line per command. TestWaitForEngineRoutes runs the multiline script.
if [ "$7" = sh ] && [ "$8" = -c ]; then set -- "$1" "$2" "$3" "$4" "$5" "$6" "$7" "$8"; fi
printf '%s\n' "$*" >> "$DOCKER_LOG"
if [ "$1" = ps ] && [ "$ENGINE_TRAEFIK_PRESENT" = true ]; then echo abc123; fi
[ "$1" != image ] || [ "$ENGINE_IMAGE_PRESENT" = true ] || exit 1
[ "$1" != pull ] || exit 1
[ "$(wc -l < "$DOCKER_LOG")" -ne "$FAIL_AT" ]
`
	if err := os.WriteFile(filepath.Join(root, "docker"), []byte(docker), 0o700); err != nil {
		t.Fatal(err)
	}

	ce := clienv.New(
		io.Discard,
		io.Discard,
		clienv.NewPathStructure(
			root,
			root,
			filepath.Join(root, ".nhost"),
			nhostFolder,
		),
		"",
		":invalid",
		"",
		"",
		"",
		"test",
		"local",
	)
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

func prepareEngineStartup(
	t *testing.T,
	jwtType, extra string,
	existing bool,
) (*clienv.CliEnv, string) {
	t.Helper()

	config := `[hasura]
version = 'v2.25.0'
adminSecret = 'local-test'
webhookSecret = 'local-test'
[postgres.resources.storage]
capacity = 1
[observability.grafana]
adminPassword = "local-test"
[experimental.engine]
version = 'nightly'
[[hasura.jwtSecrets]]
type = '` + jwtType + `'
key = 'local-test-local-test-local-test-local-test'
`

	ce, _, log := prepareStartupFixture(t, 0)
	t.Setenv("DOCKER_HOST", "unix:///var/run/docker.sock")
	t.Setenv("ENGINE_IMAGE_PRESENT", "false")

	files := map[string]string{
		ce.Path.NhostToml(): config + extra,
		ce.Path.Secrets():   `TEST="local"`,
		log:                 "",
	}
	if existing {
		if err := os.Mkdir(ce.Path.DotNhostFolder(), 0o700); err != nil {
			t.Fatal(err)
		}

		files[ce.Path.DockerCompose()] = "existing"
	}

	for path, contents := range files {
		if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	return ce, log
}

func TestEngineStartupErrors(t *testing.T) { //nolint:paralleltest // Overrides PATH.
	const claimsMap = "claims_map = [{claim = 'x-hasura-user-id', path = '$.sub'}]\n"

	tests := []struct {
		name     string
		httpPort uint
		authPort uint
		jwtType  string
		extra    string
		want     error
		commands string
	}{
		{"direct Auth port", 1337, 4000, "HS256", "", dockercompose.ErrEngineUnsupported, ""},
		{"Auth HTTP port", 4000, 0, "HS256", "", dockercompose.ErrEngineUnsupported, ""},
		{"Storage HTTP port", 5000, 0, "HS256", "", dockercompose.ErrEngineUnsupported, ""},
		{"RSA without signing key", 1337, 0, "RS256", "", dockercompose.ErrEngineUnsupported, ""},
		{
			"empty JWT header",
			1337,
			0,
			"HS256",
			"header = ''\n",
			dockercompose.ErrEngineUnsupported,
			"",
		},
		{
			"claims_map with claims_format",
			1337,
			0,
			"HS256",
			claimsMap + "claims_format = 'json'\n",
			dockercompose.ErrEngineUnsupported,
			"",
		},
		{
			"missing image with claims_map alone",
			1337,
			0,
			"HS256",
			claimsMap,
			dockercompose.ErrEngineImageUnavailable,
			"image inspect nhost/engine:nightly\npull nhost/engine:nightly\n",
		},
		{
			"global conflict",
			1337,
			0,
			"HS256",
			"[[global.environment]]\nname = 'ENGINE_BIND'\nvalue = 'conflict'\n",
			dockercompose.ErrEngineUnsupported,
			"",
		},
		{
			"invalid redirect origin",
			1337,
			0,
			"HS256",
			"[auth.redirections]\nallowedUrls = ['relative']\n",
			dockercompose.ErrEngineUnsupported,
			"",
		},
		{
			"wildcard redirect origin",
			1337,
			0,
			"HS256",
			"[auth.redirections]\nallowedUrls = ['*']\n",
			dockercompose.ErrEngineUnsupported,
			"",
		},
		{
			"wildcard origin after comma",
			1337,
			0,
			"HS256",
			"[auth.redirections]\nallowedUrls = ['https://example.com,**']\n",
			dockercompose.ErrEngineUnsupported,
			"",
		},
		{
			"invalid shutdown timeout",
			1337,
			0,
			"HS256",
			"[[global.environment]]\nname = 'ENGINE_SHUTDOWN_TIMEOUT'\nvalue = 'soon'\n",
			dockercompose.ErrEngineUnsupported,
			"",
		},
		{
			"missing image with valid redirect patterns",
			1337,
			0,
			"HS256",
			"[auth.redirections]\nallowedUrls = ['https://*.vercel.app', 'myapp://callback']\n",
			dockercompose.ErrEngineImageUnavailable,
			"image inspect nhost/engine:nightly\npull nhost/engine:nightly\n",
		},
	}
	for _, tt := range tests { //nolint:paralleltest // Uses a process-wide PATH override.
		check := func(t *testing.T, existing bool) {
			t.Helper()

			ce, log := prepareEngineStartup(t, tt.jwtType, tt.extra, existing)

			var ports dockercompose.ExposePorts

			ports.Auth = tt.authPort

			err := Up(
				t.Context(),
				ce,
				"dev",
				tt.httpPort,
				false,
				5432,
				true,
				ports,
				"dashboard",
				"functions",
				"configserver",
				"",
				"",
				nil,
				nil,
				nil,
				true,
			)
			if !errors.Is(err, tt.want) {
				t.Fatalf("Up returned %v, want %v", err, tt.want)
			}

			wantFiles := map[string]string{log: tt.commands}

			entries, err := os.ReadDir(ce.Path.DotNhostFolder())
			if existing {
				wantFiles[ce.Path.DockerCompose()] = "existing"

				if err != nil || len(entries) != 1 {
					t.Errorf("expected only the Compose file in .nhost, got %v, %v", entries, err)
				}
			} else if !errors.Is(err, os.ErrNotExist) {
				t.Errorf("expected no .nhost folder, got %v, %v", entries, err)
			}

			for path, want := range wantFiles {
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}

				if string(data) != want {
					t.Errorf("%s got %q, want %q", path, data, want)
				}
			}
		}
		t.Run(tt.name+"/fresh", func(t *testing.T) { check(t, false) })
		t.Run(tt.name+"/existing", func(t *testing.T) { check(t, true) })
	}
}

func TestEngineStartupRetrySeeds(t *testing.T) {
	ce, log := prepareEngineStartup(t, "HS256", "", false)
	run := func(wantErr error, wantSeeds int) {
		t.Helper()

		flags, err := clienv.Flags()
		if err != nil {
			t.Fatal(err)
		}

		cmd := CommandUp()
		cmd.Flags = append(cmd.Flags, flags...)
		cmd.Writer, cmd.ErrWriter = io.Discard, io.Discard

		err = cmd.Run(t.Context(), []string{
			"up", "--root-folder", ce.Path.Root(),
			"--nhost-folder", ce.Path.NhostFolder(),
			"--dot-nhost-folder", ce.Path.DotNhostFolder(),
			"--graphql-url", ce.GraphqlURL(), "--apply-seeds=false",
		})
		if !errors.Is(err, wantErr) {
			t.Fatalf("up returned %v, want %v", err, wantErr)
		}

		data, err := os.ReadFile(log)
		if err != nil {
			t.Fatal(err)
		}

		if got := strings.Count(string(data), "seed apply"); got != wantSeeds {
			t.Fatalf("got %d seed applications, want %d:\n%s", got, wantSeeds, data)
		}
	}

	run(dockercompose.ErrEngineImageUnavailable, 0)
	t.Setenv("ENGINE_IMAGE_PRESENT", "true")
	run(nil, 1)
	run(nil, 1)
}

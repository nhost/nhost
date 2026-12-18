package dockercompose

import (
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/nhost/be/services/mimir/model"
	"gopkg.in/yaml.v3"
)

func engineConfig() *model.ConfigConfig {
	cfg := getConfig()
	cfg.Hasura.Version = new("v2.25.0")
	cfg.Experimental = &model.ConfigExperimental{
		Engine: &model.ConfigEngine{Version: new("nightly")},
	}

	return cfg
}

func expectedEngine(folder string, tls bool) *Service {
	scheme := "http"
	if tls {
		scheme = "https"
	}

	env := expectedAuth().Environment
	maps.Copy(env, expectedStorage().Environment)
	maps.Copy(env, expectedConstellation(tls).Environment)
	env["AUTH_SERVER_URL"] = scheme + "://dev.auth.local.nhost.run:1337/v1"
	env["PUBLIC_URL"] = scheme + "://dev.storage.local.nhost.run:1337"
	env["ENGINE_BIND"] = ":8000"
	env["POSTGRES_CONNECTION"] = "postgres://nhost_hasura@postgres:5432/local"

	labels := map[string]string{
		"traefik.enable": "true",
		"traefik.http.middlewares.engine-ingress.headers.customrequestheaders.X-Nhost-Engine-Ingress": "1",
	}
	for name, rule := range map[string]string{
		"auth":    "(HostRegexp(`^.+\\.auth\\.local\\.nhost\\.run$`) || Host(`local.auth.nhost.run`))",
		"storage": "(HostRegexp(`^.+\\.storage\\.local\\.nhost\\.run$`) || Host(`local.storage.nhost.run`)) && PathPrefix(`/v1`)",
		"graphql": canonicalConstellationRule,
	} {
		router := "traefik.http.routers.engine-" + name
		labels[router+".entrypoints"] = "web"
		labels[router+".service"] = "engine-" + name
		labels[router+".rule"] = rule
		labels[router+".tls"] = strconv.FormatBool(tls)
		labels[router+".middlewares"] = name + "-prefix,engine-ingress"
		labels["traefik.http.services.engine-"+name+".loadbalancer.server.port"] = "8000"
		labels["traefik.http.middlewares."+name+"-prefix.addprefix.prefix"] = "/" + name
	}

	return &Service{
		Image:           "nhost/engine:nightly",
		Command:         []string{"serve"},
		EntryPoint:      nil,
		Environment:     env,
		DependsOn:       expectedStorage().DependsOn,
		ExtraHosts:      []string{"host.docker.internal:host-gateway"},
		Labels:          labels,
		Networks:        nil,
		Ports:           nil,
		Restart:         "always",
		StopGracePeriod: "40s",
		PullPolicy:      "never",
		User:            nil,
		WorkingDir:      nil,
		HealthCheck: &HealthCheck{
			Test: []string{
				"CMD",
				"wget",
				"-q",
				"-O",
				"/dev/null",
				"http://127.0.0.1:8000/healthz",
			},
			Timeout:     "60s",
			Interval:    "5s",
			StartPeriod: "60s",
		},
		Volumes: []Volume{
			{
				Type:     "bind",
				Source:   folder + "/emails",
				Target:   "/app/email-templates",
				ReadOnly: new(false),
			},
		},
	}
}

func TestEngineServices(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		tls  bool
	}{{"HTTP", false}, {"TLS", true}}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cfg := engineConfig()
			dir := t.TempDir()

			services := servicesForConfig(t, cfg, dir, tt.tls)
			if diff := cmp.Diff(engineConfig(), cfg); diff != "" {
				t.Errorf("input changed: %s", diff)
			}

			if diff := cmp.Diff(expectedEngine(dir, tt.tls), services["engine"]); diff != "" {
				t.Error(diff)
			}

			for _, name := range []string{"auth", "storage", "constellation"} {
				if _, ok := services[name]; ok {
					t.Errorf("unexpected %s", name)
				}
			}

			if _, ok := services["graphql"].Labels["traefik.http.routers.graphql.rule"]; ok {
				t.Error("Hasura owns GraphQL route")
			}

			if services["graphql"].Labels["traefik.http.routers.hasura.rule"] != canonicalHasuraRule {
				t.Error("missing Hasura route")
			}

			if services["dashboard"].Environment["NEXT_PUBLIC_NHOST_HASURA_API_URL"] != URL(
				"dev",
				"graphql",
				1337,
				tt.tls,
			) {
				t.Error("dashboard bypasses engine")
			}

			ai := services["ai"]
			if ai.Environment["NHOST_STORAGE_URL"] != "http://engine:8000/storage/v1" ||
				ai.DependsOn["engine"].Condition != "service_healthy" {
				t.Error("AI is not wired to engine")
			}

			if _, ok := ai.DependsOn["auth"]; ok {
				t.Error("AI still depends on auth")
			}
		})
	}
}

func TestEngineSwitch(
	t *testing.T,
) {
	t.Setenv("DOCKER_HOST", defaultDockerEndpoint)

	const hostUser = "1000:1000"

	dir := t.TempDir()
	render := func(experimental *model.ConfigExperimental) *ComposeFile {
		t.Helper()

		cfg := engineConfig()
		cfg.Experimental = experimental

		file, err := ComposeFileFromConfig(
			t.Context(),
			cfg,
			"custom",
			"test",
			8472,
			true,
			5432,
			dir,
			dir,
			dir,
			ExposePorts{},
			"main",
			"dashboard",
			"functions",
			"configserver",
			"app",
			true,
			hostUser,
			"",
		)
		if err != nil {
			t.Fatal(err)
		}

		return file
	}
	legacy := render(nil)
	standalone := &model.ConfigExperimental{
		Constellation: &model.ConfigConstellation{Version: new("0.1.0"), Settings: nil},
	}
	constellationFile := render(standalone)

	file := render(engineConfig().Experimental)
	if diff := cmp.Diff(hostUserSpec(hostUser), file.Services["engine"].User); diff != "" {
		t.Errorf("engine user: %s", diff)
	}

	if diff := cmp.Diff(
		hostUserSpec(hostUser),
		constellationFile.Services["constellation"].User,
	); diff != "" {
		t.Errorf("standalone constellation user: %s", diff)
	}

	if got := file.Services["engine"].Environment["AUTH_SERVER_URL"]; got != "https://custom.auth.local.nhost.run:8472/v1" {
		t.Errorf("unexpected URL %s", got)
	}

	for _, base := range []*ComposeFile{legacy, constellationFile} {
		for _, name := range []string{"auth", "storage"} {
			if base.Services[name].User != nil {
				t.Errorf("unexpected user override for standalone %s", name)
			}
		}

		if diff := cmp.Diff(base.Volumes, file.Volumes); diff != "" {
			t.Error(diff)
		}

		if diff := cmp.Diff(base.Services["functions"], file.Services["functions"]); diff != "" {
			t.Error(diff)
		}
	}

	data, err := yaml.Marshal(file)
	if err != nil {
		t.Fatal(err)
	}

	for _, field := range []string{"stop_grace_period: 40s", "pull_policy: never"} {
		if strings.Count(string(data), field) != 1 {
			t.Errorf("expected exactly one %s", field)
		}
	}

	if diff := cmp.Diff(legacy, render(nil)); diff != "" {
		t.Error(diff)
	}

	if diff := cmp.Diff(constellationFile, render(standalone)); diff != "" {
		t.Error(diff)
	}
}

func TestEngineGlobals(t *testing.T) {
	t.Parallel()

	tests := []struct{ key, value string }{
		{"ENGINE_BIND", ":8000"},
		{"PUBLIC_URL", "http://dev.storage.local.nhost.run:1337"},
		{"POSTGRES_MIGRATIONS_CONNECTION", "postgres://nhost_auth_admin@postgres:5432/local"},
		{"CONSTELLATION_METADATA_DATABASE_URL", "postgres://postgres:postgres@postgres:5432/local"},
	}
	for _, tt := range tests {
		t.Run(tt.key, func(t *testing.T) {
			t.Parallel()

			cfg := engineConfig()
			v := &model.ConfigGlobalEnvironmentVariable{Name: tt.key, Value: "do-not-print"}
			cfg.Global.Environment = append(cfg.Global.Environment, v)

			_, err := engine(cfg, "dev", 1337, false, "test", "")
			if !errors.Is(err, ErrEngineUnsupported) ||
				err.Error() != ErrEngineUnsupported.Error()+": conflicting values for "+tt.key {
				t.Fatalf("unexpected conflict error: %v", err)
			}

			v.Value = tt.value

			svc, err := engine(cfg, "dev", 1337, false, "test", "")
			if err != nil {
				t.Fatal(err)
			}

			if diff := cmp.Diff(
				expectedEngine("test", false).Environment,
				svc.Environment,
			); diff != "" {
				t.Error(diff)
			}
		})
	}
}

func TestEngineStopGracePeriod(t *testing.T) {
	t.Parallel()

	const (
		timeoutKey = "ENGINE_SHUTDOWN_TIMEOUT"
		reserveKey = "ENGINE_SHUTDOWN_CLEANUP_RESERVE"
	)

	badTimeout := ErrEngineUnsupported.Error() + ": " + timeoutKey
	badReserve := ErrEngineUnsupported.Error() + ": " + reserveKey +
		" must be at least zero and below " + timeoutKey

	tests := []struct {
		name    string
		globals map[string]string
		want    string
		wantErr string
	}{
		{"default", nil, "40s", ""},
		{"empty is unset", map[string]string{timeoutKey: "", reserveKey: ""}, "40s", ""},
		{"integer timeout", map[string]string{timeoutKey: "90s"}, "100s", ""},
		{"fractional timeout", map[string]string{timeoutKey: "1m30.25s"}, "101s", ""},
		{"reserve only", map[string]string{reserveKey: "29s"}, "40s", ""},
		{"zero reserve", map[string]string{reserveKey: "0s"}, "40s", ""},
		{"unparseable timeout", map[string]string{timeoutKey: "soon"}, "", badTimeout +
			" must be a duration such as 30s"},
		{"zero timeout", map[string]string{timeoutKey: "0"}, "", badTimeout + " must be positive"},
		{
			"negative timeout",
			map[string]string{timeoutKey: "-1s"},
			"",
			badTimeout + " must be positive",
		},
		{
			"unparseable reserve",
			map[string]string{reserveKey: "later"},
			"",
			ErrEngineUnsupported.Error() +
				": " + reserveKey + " must be a duration such as 30s",
		},
		{"negative reserve", map[string]string{reserveKey: "-1s"}, "", badReserve},
		{"reserve at default timeout", map[string]string{reserveKey: "30s"}, "", badReserve},
		{
			"reserve above timeout",
			map[string]string{timeoutKey: "10s", reserveKey: "11s"},
			"",
			badReserve,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cfg := engineConfig()
			for _, key := range slices.Sorted(maps.Keys(tt.globals)) {
				cfg.Global.Environment = append(
					cfg.Global.Environment,
					&model.ConfigGlobalEnvironmentVariable{Name: key, Value: tt.globals[key]},
				)
			}

			svc, err := engine(cfg, "dev", 1337, false, "test", "")
			if tt.wantErr != "" {
				if !errors.Is(err, ErrEngineUnsupported) || err.Error() != tt.wantErr {
					t.Fatalf("unexpected error: %v", err)
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if svc.StopGracePeriod != tt.want {
				t.Errorf("stop grace period %q, want %q", svc.StopGracePeriod, tt.want)
			}
		})
	}
}

func TestEngineEnvironment(t *testing.T) {
	t.Parallel()

	cfg := engineConfig()
	cfg.Global.Environment = nil

	a, err := auth(cfg, "dev", 1337, false, "test", 0)
	if err != nil {
		t.Fatal(err)
	}

	s, err := storage(cfg, "dev", false, 1337, 0)
	if err != nil {
		t.Fatal(err)
	}

	c, err := constellation(cfg, "dev", false, 1337, "test", "", "")
	if err != nil {
		t.Fatal(err)
	}

	components := []Environment{a.Environment, s.Environment, c.Environment}
	before := []Environment{
		maps.Clone(a.Environment),
		maps.Clone(s.Environment),
		maps.Clone(c.Environment),
	}
	seen := map[string]bool{}

	var collisions []string
	for _, component := range components {
		for k := range component {
			if seen[k] {
				collisions = append(collisions, k)
			}

			seen[k] = true
		}
	}

	slices.Sort(collisions)

	if diff := cmp.Diff(
		[]string{"HASURA_GRAPHQL_ADMIN_SECRET", "HASURA_GRAPHQL_DATABASE_URL"},
		collisions,
	); diff != "" {
		t.Error(diff)
	}

	env, err := engineEnvironment(a.Environment, s.Environment, c.Environment, nil)
	if err != nil {
		t.Fatal(err)
	}

	if diff := cmp.Diff(before, components); diff != "" {
		t.Error(diff)
	}

	cfg.Auth.Version = new("0.21.3")

	svc, err := engine(cfg, "dev", 1337, false, "test", "")
	if err != nil {
		t.Fatal(err)
	}

	if diff := cmp.Diff(env, svc.Environment); diff != "" {
		t.Error(diff)
	}
}

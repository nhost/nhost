package dockercompose

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"maps"
	"math/big"
	"os"
	"path/filepath"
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

	env := expectedConstellation(tls).Environment
	delete(env, "CONSTELLATION_ADMIN_SECRET")
	delete(env, "CONSTELLATION_DEBUG")

	auth := expectedAuth().Environment
	for name, value := range auth {
		if strings.HasPrefix(name, "AUTH_") && name != "AUTH_HOST" && name != "AUTH_PORT" {
			env[name] = value
		}
	}

	env["AUTH_SERVER_URL"] = scheme + "://dev.auth.local.nhost.run:1337/v1"
	env["AUTH_DATABASE_URL"] = "postgres://nhost_hasura@postgres:5432/local"
	env["AUTH_MIGRATIONS_DATABASE_URL"] = "postgres://nhost_auth_admin@postgres:5432/local"
	env["AUTH_JWT_SECRET"] = auth["HASURA_GRAPHQL_JWT_SECRET"]
	env["ENGINE_BIND"] = ":8000"
	env["ENGINE_ADMIN_SECRET"] = "adminSecret"
	env["ENGINE_HASURA_URL"] = "http://graphql:8080"

	storage := expectedStorage().Environment
	for _, name := range []string{
		"CLAMAV_SERVER", "HASURA_METADATA", "POSTGRES_MIGRATIONS", "S3_ACCESS_KEY",
		"S3_BUCKET", "S3_ENDPOINT", "S3_REGION", "S3_ROOT_FOLDER", "S3_SECRET_KEY",
	} {
		env["STORAGE_"+name] = storage[name]
	}

	env["STORAGE_PUBLIC_URL"] = scheme + "://dev.storage.local.nhost.run:1337"
	env["STORAGE_MIGRATIONS_DATABASE_URL"] = storage["POSTGRES_MIGRATIONS_SOURCE"]

	labels := map[string]string{
		"traefik.enable": "true",
		"traefik.http.middlewares.engine-ingress.headers.customrequestheaders.X-Nhost-Engine-Ingress": "1",
		"traefik.http.routers.private-auth.entrypoints":                                               "private-auth",
		"traefik.http.routers.private-auth.service":                                                   "private-auth",
		"traefik.http.routers.private-auth.rule":                                                      "Host(`hasura-auth-service`)",
		"traefik.http.routers.private-auth.tls":                                                       "false",
		"traefik.http.routers.private-auth.middlewares":                                               "auth-prefix,engine-ingress",
		"traefik.http.services.private-auth.loadbalancer.server.port":                                 "8000",
		"traefik.http.routers.private-storage.entrypoints":                                            "private-storage",
		"traefik.http.routers.private-storage.service":                                                "private-storage",
		"traefik.http.routers.private-storage.rule":                                                   "Host(`hasura-storage-service`)",
		"traefik.http.routers.private-storage.tls":                                                    "false",
		"traefik.http.routers.private-storage.middlewares":                                            "storage-prefix,engine-ingress",
		"traefik.http.services.private-storage.loadbalancer.server.port":                              "8000",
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

func renderEngineProject(
	t *testing.T,
	experimental *model.ConfigExperimental,
	port uint,
	tls bool,
	dir, hostUser string,
) (*ComposeFile, error) {
	t.Helper()

	cfg := engineConfig()
	cfg.Experimental = experimental

	return ComposeFileFromConfig(
		t.Context(), cfg, "custom", "test", port, tls, 5432, dir, dir, dir,
		ExposePorts{}, "main", "dashboard", "functions", "configserver", "app", true, hostUser, "",
	)
}

func TestEngineReservedHTTPPorts(t *testing.T) {
	tests := []struct {
		port uint
		host string
	}{
		{4000, "hasura-auth-service"},
		{5000, "hasura-storage-service"},
	}
	for _, tt := range tests {
		t.Run(tt.host, func(t *testing.T) {
			t.Setenv("DOCKER_HOST", defaultDockerEndpoint)
			dir := t.TempDir()
			want := fmt.Sprintf(
				"%s: HTTP port %d is reserved for %s; choose another port with --http-port or NHOST_HTTP_PORT",
				ErrEngineUnsupported,
				tt.port,
				tt.host,
			)

			_, err := renderEngineProject(t, engineConfig().Experimental, tt.port, true, dir, "")
			if !errors.Is(err, ErrEngineUnsupported) || err.Error() != want {
				t.Fatalf("got %v, want %s", err, want)
			}

			for _, experimental := range []*model.ConfigExperimental{nil, configWithConstellation().Experimental} {
				file, err := renderEngineProject(t, experimental, tt.port, true, dir, "")
				if err != nil {
					t.Fatal(err)
				}

				traefik := file.Services["traefik"]
				if diff := cmp.Diff(ports(tt.port, tt.port), traefik.Ports); diff != "" {
					t.Errorf("standalone Traefik ports: %s", diff)
				}

				aliases := traefik.Networks["default"].Aliases
				if slices.Contains(aliases, "hasura-auth-service") ||
					slices.Contains(aliases, "hasura-storage-service") {
					t.Errorf("unexpected private alias on standalone Traefik: %v", aliases)
				}
			}
		})
	}
}

func TestEngineSwitch(t *testing.T) {
	for _, port := range []uint{443, 1337} {
		for _, tls := range []bool{false, true} {
			t.Run(fmt.Sprintf("port=%d/tls=%t", port, tls), func(t *testing.T) {
				t.Setenv("DOCKER_HOST", defaultDockerEndpoint)
				testEngineSwitch(t, port, tls)
			})
		}
	}
}

func testEngineSwitch(t *testing.T, port uint, tls bool) {
	t.Helper()

	const hostUser = "1000:1000"

	dir := t.TempDir()
	render := func(experimental *model.ConfigExperimental) *ComposeFile {
		t.Helper()

		file, err := renderEngineProject(t, experimental, port, tls, dir, hostUser)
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

	wantURL := URL("custom", "auth", port, tls) + "/v1"
	if got := file.Services["engine"].Environment["AUTH_SERVER_URL"]; got != wantURL {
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

	checkEngineRoutes(t, legacy, constellationFile, file, tls)
}

func checkEngineRoutes(
	t *testing.T,
	legacy, constellationFile, file *ComposeFile,
	tls bool,
) {
	t.Helper()

	if diff := cmp.Diff(
		expectedEngine("", tls).Labels,
		file.Services["engine"].Labels,
	); diff != "" {
		t.Errorf("engine routes: %s", diff)
	}

	want := legacy.Services["traefik"]
	if diff := cmp.Diff(want, constellationFile.Services["traefik"]); diff != "" {
		t.Errorf("standalone Constellation Traefik: %s", diff)
	}

	want.Labels = map[string]string{"io.nhost.cli.engine-routes": "true"}
	network := want.Networks["default"]
	network.Aliases = append(network.Aliases, "hasura-auth-service", "hasura-storage-service")

	want.Command = append(want.Command,
		"--entrypoints.private-auth.address=:4000",
		"--entrypoints.private-auth.transport.respondingtimeouts.readtimeout=0",
		"--entrypoints.private-auth.forwardedheaders.insecure=true",
		"--entrypoints.private-storage.address=:5000",
		"--entrypoints.private-storage.transport.respondingtimeouts.readtimeout=0",
		"--entrypoints.private-storage.forwardedheaders.insecure=true",
	)

	if diff := cmp.Diff(want, file.Services["traefik"]); diff != "" {
		t.Errorf("engine Traefik: %s", diff)
	}
}

func TestEngineGlobals(t *testing.T) {
	t.Parallel()

	tests := []struct {
		key, value string
		generated  bool
	}{
		{"ENGINE_BIND", ":8000", true},
		{"ENGINE_ADMIN_SECRET", "adminSecret", true},
		{"ENGINE_HASURA_URL", "http://graphql:8080", true},
		{"AUTH_CLIENT_URL", "http://localhost:3000", true},
		{"AUTH_MIGRATIONS_DATABASE_URL", "postgres://nhost_auth_admin@postgres:5432/local", true},
		{"STORAGE_PUBLIC_URL", "http://dev.storage.local.nhost.run:1337", true},
		{"STORAGE_S3_REGION", "", true},
		{
			"CONSTELLATION_METADATA_DATABASE_URL",
			"postgres://postgres:postgres@postgres:5432/local",
			true,
		},
		{"NHOST_WEBHOOK_SECRET", "webhookSecret", true},
		{"PUBLIC_URL", "https://example.com", false},
		{"CONSTELLATION_HASURA_UPSTREAM_URL", "http://other:8080/", false},
		{"CONSTELLATION_HASURA_UPSTREAM_URL", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.key, func(t *testing.T) {
			t.Parallel()

			cfg := engineConfig()
			v := &model.ConfigGlobalEnvironmentVariable{Name: tt.key, Value: tt.value}
			cfg.Global.Environment = append(cfg.Global.Environment, v)
			want := expectedEngine("test", false).Environment

			if tt.generated {
				v.Value = "do-not-print"
				_, err := engine(cfg, "dev", 1337, false, "test", "")

				wantErr := ErrEngineUnsupported.Error() + ": conflicting values for " + tt.key +
					"; remove the global variable from nhost.toml"
				if !errors.Is(err, ErrEngineUnsupported) || err.Error() != wantErr {
					t.Fatalf("unexpected conflict error: %v", err)
				}

				v.Value = tt.value
			} else {
				want[tt.key] = tt.value
			}

			svc, err := engine(cfg, "dev", 1337, false, "test", "")
			if err != nil {
				t.Fatal(err)
			}

			if diff := cmp.Diff(want, svc.Environment); diff != "" {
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
	cfg.Storage.ImageTransformer = &model.ConfigStorageImageTransformer{
		MaxImageOutputDimension: new(uint32(2048)),
		MaxBlurSigma:            new(uint32(10)),
	}
	cfg.Hasura.JwtSecrets = []*model.ConfigJWTSecret{{
		Type: new("RS256"), Key: new("verification"), SigningKey: new("signing"),
	}}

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

	env, err := engineEnvironment(cfg, a.Environment, s.Environment, c.Environment)
	if err != nil {
		t.Fatal(err)
	}

	if diff := cmp.Diff(before, components); diff != "" {
		t.Error(diff)
	}

	// Keep this list independent of appconfig so new standalone names can't slip in.
	want := []string{
		"CONSTELLATION_CORS_ALLOWED_ORIGINS",
		"CONSTELLATION_DEV_MODE",
		"CONSTELLATION_JWT_SECRET",
		"CONSTELLATION_METADATA_DATABASE_URL",
		"CONSTELLATION_SUBSCRIPTION_POLL_INTERVAL",
		"ENGINE_ADMIN_SECRET",
		"ENGINE_BIND",
		"ENGINE_HASURA_URL",
		"GRAPHITE_WEBHOOK_SECRET",
		"HASURA_GRAPHQL_DATABASE_URL",
		"NHOST_ADMIN_SECRET",
		"NHOST_AUTH_URL",
		"NHOST_FUNCTIONS_URL",
		"NHOST_GRAPHQL_DATABASE_URL",
		"NHOST_GRAPHQL_URL",
		"NHOST_JWT_SECRET",
		"NHOST_REGION",
		"NHOST_STORAGE_URL",
		"NHOST_SUBDOMAIN",
		"NHOST_WEBHOOK_SECRET",
		"STORAGE_CLAMAV_SERVER",
		"STORAGE_HASURA_METADATA",
		"STORAGE_IMAGE_TRANSFORMER_MAX_BLUR_SIGMA",
		"STORAGE_IMAGE_TRANSFORMER_MAX_DIMENSION",
		"STORAGE_MIGRATIONS_DATABASE_URL",
		"STORAGE_POSTGRES_MIGRATIONS",
		"STORAGE_PUBLIC_URL",
		"STORAGE_S3_ACCESS_KEY",
		"STORAGE_S3_BUCKET",
		"STORAGE_S3_ENDPOINT",
		"STORAGE_S3_REGION",
		"STORAGE_S3_ROOT_FOLDER",
		"STORAGE_S3_SECRET_KEY",
	}

	var names []string
	for name := range env {
		if !strings.HasPrefix(name, "AUTH_") {
			names = append(names, name)
		}
	}

	slices.Sort(names)

	if diff := cmp.Diff(want, names); diff != "" {
		t.Error(diff)
	}

	for name, value := range (Environment{
		"AUTH_JWT_SECRET":                          `{"key":"verification","signing_key":"signing","type":"RS256"}`,
		"CONSTELLATION_JWT_SECRET":                 `{"key":"verification","type":"RS256"}`,
		"NHOST_JWT_SECRET":                         `{"key":"verification","type":"RS256"}`,
		"STORAGE_IMAGE_TRANSFORMER_MAX_DIMENSION":  "2048",
		"STORAGE_IMAGE_TRANSFORMER_MAX_BLUR_SIGMA": "10",
	}) {
		if env[name] != value {
			t.Errorf("unexpected value for %s", name)
		}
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

type engineRSAKeys struct {
	pkix, pkcs1Public, pkcs1Private, pkcs8, certificate, nonRSA string
}

func generateEngineRSAKeys(t *testing.T) engineRSAKeys {
	t.Helper()

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}

	private, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}

	template := &x509.Certificate{SerialNumber: big.NewInt(1)}

	cert, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}

	encode := func(kind string, der []byte) string {
		return string(pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: der}))
	}
	pkix := func(public any) string {
		t.Helper()

		der, err := x509.MarshalPKIXPublicKey(public)
		if err != nil {
			t.Fatal(err)
		}

		return encode("PUBLIC KEY", der)
	}

	return engineRSAKeys{
		pkix:         pkix(&key.PublicKey),
		pkcs1Public:  encode("RSA PUBLIC KEY", x509.MarshalPKCS1PublicKey(&key.PublicKey)),
		pkcs1Private: encode("RSA PRIVATE KEY", x509.MarshalPKCS1PrivateKey(key)),
		pkcs8:        encode("PRIVATE KEY", private),
		certificate:  encode("CERTIFICATE", cert),
		nonRSA:       pkix(make(ed25519.PublicKey, ed25519.PublicKeySize)),
	}
}

func TestValidateEngine(t *testing.T) {
	t.Parallel()

	check := func(t *testing.T, cfg *model.ConfigConfig, ports ExposePorts, want string) {
		t.Helper()

		err := validateEngine(cfg, ports)
		if err != nil &&
			(strings.Contains(err.Error(), "do-not-print") || strings.Contains(err.Error(), "-----BEGIN")) {
			t.Fatal("error included key material")
		}

		if want == "" {
			if err != nil {
				t.Fatal(err)
			}

			return
		}

		if !errors.Is(err, ErrEngineUnsupported) || !strings.Contains(err.Error(), want) {
			t.Errorf("expected unsupported config mentioning %s, got %v", want, err)
		}
	}

	tests := []struct {
		name          string
		legacy        bool
		auth, storage uint
		jwt           string
		hook          bool
		want          string
	}{
		{"legacy", true, 4000, 5000, "", true, ""},
		{"legacy RSA without signing key", true, 0, 0, "RS256", false, ""},
		{"supported", false, 0, 0, "HS256", false, ""},
		{"supported HS384", false, 0, 0, "HS384", false, ""},
		{"supported HS512", false, 0, 0, "HS512", false, ""},
		{"auth port", false, 4000, 0, "HS256", false, "--auth-port"},
		{"storage port", false, 0, 5000, "HS256", false, "--storage-port"},
		{"missing JWT", false, 0, 0, "", false, "hasura.jwtSecrets"},
		{"incompatible JWT", false, 0, 0, "ES256", false, "hasura.jwtSecrets"},
		{"unknown HS algorithm", false, 0, 0, "HS999", false, "hasura.jwtSecrets"},
		{"auth hook", false, 0, 0, "HS256", true, "hasura.authHook"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cfg := engineConfig()
			if tt.legacy {
				cfg.Experimental = nil
			}

			if tt.jwt == "" {
				cfg.Hasura.JwtSecrets = nil
			} else {
				cfg.Hasura.JwtSecrets[0].Type = &tt.jwt
			}

			if tt.hook {
				cfg.Hasura.AuthHook = new(model.ConfigHasuraAuthHook)
			}

			check(t, cfg, ExposePorts{Auth: tt.auth, Storage: tt.storage}, tt.want)
		})
	}

	const (
		badKey        = "hasura.jwtSecrets[0].key"
		badSigningKey = "hasura.jwtSecrets[0].signingKey"
	)

	keys := generateEngineRSAKeys(t)
	escaped := strings.ReplaceAll(keys.pkix, "\n", `\n`)

	rsaTests := []struct {
		name, algorithm, key string
		signingKey           *string
		want                 string
	}{
		{"RSA without signing key", "RS256", keys.pkix, nil, badSigningKey},
		{"RSA with empty signing key", "RS384", keys.pkix, new(""), badSigningKey},
		{"RSA malformed signing key", "RS512", keys.pkix, new("do-not-print"), badSigningKey},
		{"RSA malformed key", "RS256", "do-not-print", &keys.pkcs8, badKey},
		{"RSA escaped newlines", "RS256", escaped, &keys.pkcs8, badKey},
		{"RSA certificate", "RS256", keys.certificate, &keys.pkcs8, badKey},
		{"non-RSA PKIX key", "RS384", keys.nonRSA, &keys.pkcs8, badKey},
		{"unknown RS algorithm", "RS999", keys.pkix, &keys.pkcs8, "hasura.jwtSecrets"},
		{"RSA PKIX and PKCS8", "RS256", keys.pkix, &keys.pkcs8, ""},
		{"RSA PKCS1", "RS384", keys.pkcs1Public, &keys.pkcs1Private, ""},
		{"RSA PKIX and PKCS1", "RS512", keys.pkix, &keys.pkcs1Private, ""},
	}
	for _, tt := range rsaTests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cfg := engineConfig()
			cfg.Hasura.JwtSecrets[0] = &model.ConfigJWTSecret{
				Type: &tt.algorithm, Key: &tt.key, SigningKey: tt.signingKey,
			}
			check(t, cfg, ExposePorts{}, tt.want)
		})
	}

	const badHeader = "hasura.jwtSecrets[0].header"

	headerTests := []struct {
		name, header, want string
	}{
		{"authorization header", `{"type":"Authorization"}`, ""},
		{"named cookie", `{"type":"Cookie","name":"session"}`, ""},
		{"named custom header", `{"type":"CustomHeader","name":"X-Token"}`, ""},
		{"empty header", "", badHeader},
		{"cookie without name", `{"type":"Cookie"}`, badHeader},
		{"custom header with empty name", `{"type":"CustomHeader","name":""}`, badHeader},
		{"unsupported header type", `{"type":"do-not-print"}`, badHeader},
		{"wrong case for type", `{"Type":"Authorization"}`, badHeader},
		{"duplicate type", `{"type":"Cookie","type":"Cookie","name":"x"}`, badHeader},
	}
	for _, tt := range headerTests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cfg := engineConfig()
			cfg.Hasura.JwtSecrets[0].Header = &tt.header
			check(t, cfg, ExposePorts{}, tt.want)
		})
	}

	claims := []*model.ConfigClaimMap{{Claim: "x-hasura-user-id", Path: new("$.sub")}}
	namespace, path, format := new("https://hasura.io/jwt/claims"), new("$.claims"), new("json")

	claimTests := []struct {
		name                    string
		claims                  []*model.ConfigClaimMap
		namespace, path, format *string
		want                    string
	}{
		{"map only", claims, nil, nil, nil, ""},
		{"namespace only", nil, namespace, nil, nil, ""},
		{"path only", nil, nil, path, nil, ""},
		{"format only", nil, nil, nil, format, ""},
		{"empty settings", claims, new(""), new(""), new(""), ""},
		{"map and namespace", claims, namespace, nil, nil, "claims_map and claims_namespace"},
		{"map and path", claims, nil, path, nil, "claims_map and claims_namespace_path"},
		{"map and format", claims, nil, nil, format, "claims_map and claims_format"},
	}
	for _, tt := range claimTests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cfg := engineConfig()
			secret := cfg.Hasura.JwtSecrets[0]
			secret.ClaimsMap = tt.claims
			secret.ClaimsNamespace = tt.namespace
			secret.ClaimsNamespacePath = tt.path
			secret.ClaimsFormat = tt.format
			check(t, cfg, ExposePorts{}, tt.want)
		})
	}
}

func TestEnsureEngineImage(t *testing.T) {
	const (
		inspect = "image inspect nhost/engine:latest\n"
		pull    = "pull nhost/engine:latest\n"
	)

	tests := []struct {
		name, fail, want string
		unavailable      bool
	}{
		{
			"local",
			"",
			inspect,
			false,
		},
		{"pull", "image", inspect + pull, false},
		{"unavailable", "both", inspect + pull, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			log := filepath.Join(root, "commands")
			t.Setenv("PATH", root)
			t.Setenv("DOCKER_LOG", log)
			t.Setenv("FAIL", tt.fail)

			const docker = `#!/bin/sh
printf '%s\n' "$*" >> "$DOCKER_LOG"
[ "$FAIL" != both ] && [ "$FAIL" != "$1" ]
`
			if err := os.WriteFile(
				filepath.Join(root, "docker"),
				[]byte(docker),
				0o700,
			); err != nil {
				t.Fatal(err)
			}

			err := ensureEngineImage(t.Context(), "nhost/engine:latest")
			if (err != nil) != tt.unavailable ||
				errors.Is(err, ErrEngineImageUnavailable) != tt.unavailable {
				t.Fatalf("unexpected image result: %v", err)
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

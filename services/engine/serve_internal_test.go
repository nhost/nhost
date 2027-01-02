package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nhost/nhost/internal/lib/serve"
	"github.com/nhost/nhost/services/auth/go/controller"
	"github.com/urfave/cli/v3"
)

var errStopBeforeBind = errors.New("stop before opening sockets")

func TestServeLoadsConfigBeforeStartingServices(t *testing.T) {
	for _, tt := range []struct{ name, env string }{
		{"Auth", "AUTH_ENCRYPTION_KEY"},
		{"Storage", "STORAGE_MIGRATIONS_DATABASE_URL"},
		{"Constellation", "CONSTELLATION_JWT_SECRET"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			setEngineConfigEnv(t)
			t.Setenv("ENGINE_DEBUG", "false")
			t.Setenv("ENGINE_BIND", "invalid-bind-address")
			t.Setenv(tt.env, "")

			if err := os.Unsetenv(tt.env); err != nil {
				t.Fatal(err)
			}

			before := os.Environ()

			// No socket can bind this address. These flags also must not be passed
			// down to the service config loaders.
			err := engineCommand(
				commandServe(serve.Run, newLogger),
			).Run(t.Context(), []string{
				"nhost-engine", "serve", "--bind", "invalid-bind-address", "--debug",
			})
			if !slices.Equal(before, os.Environ()) {
				t.Error("failed configuration load changed the environment")
			}

			if err == nil || !strings.Contains(err.Error(), tt.name) ||
				!strings.Contains(err.Error(), tt.env) || strings.Contains(err.Error(), "--") {
				t.Fatalf(
					"error = %v; want a %s configuration error naming %s",
					err,
					tt.name,
					tt.env,
				)
			}
		})
	}
}

func TestEngineCanceledBeforeLoading(t *testing.T) {
	for _, tt := range []struct{ name, url string }{
		{"valid settings", "http://hasura:8080"},
		{"invalid settings", "invalid"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			setEngineConfigEnv(t)
			t.Setenv("ENGINE_HASURA_URL", tt.url)

			start := func(context.Context, *http.Server, serve.Options, ...serve.Definition) error {
				t.Fatal("started services after cancellation")
				return nil
			}

			ctx, cancel := context.WithCancel(t.Context())
			cancel()

			before := os.Environ()
			err := engineCommand(
				commandServe(start, newLogger),
			).Run(ctx, []string{"nhost-engine", "serve"})

			if !slices.Equal(before, os.Environ()) {
				t.Error("canceled configuration load changed the environment")
			}

			if !errors.Is(err, context.Canceled) {
				t.Fatalf("error = %v; want context.Canceled", err)
			}
		})
	}
}

func TestEngineCanceledDuringLoading(t *testing.T) {
	for _, tt := range []struct{ name, upstream string }{
		{"valid settings", "http://upstream:8080"},
		{"invalid settings", "invalid"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			setEngineConfigEnv(t)
			t.Setenv("CONSTELLATION_HASURA_UPSTREAM_URL", tt.upstream)
			t.Setenv("ENGINE_TEST_CANCEL", "yes")

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			shared := sharedCommand()
			shared.Flags = append(shared.Flags, &cli.StringFlag{
				Name: "cancel", Sources: cli.EnvVars("ENGINE_TEST_CANCEL"),
				Validator: func(string) error {
					cancel()
					return nil
				},
			})
			start := func(context.Context, *http.Server, serve.Options, ...serve.Definition) error {
				t.Fatal("started services after cancellation")
				return nil
			}

			cmd := commandServe(start, newLogger)

			if err := ctx.Err(); err != nil {
				t.Fatalf("context canceled before loading: %v", err)
			}

			before := os.Environ()
			err := runSharedEngine(ctx, cmd, shared, start, slog.Default())

			if !slices.Equal(before, os.Environ()) {
				t.Error("canceled configuration load changed the environment")
			}

			if !errors.Is(err, context.Canceled) {
				t.Fatalf("error = %v; want context.Canceled", err)
			}
		})
	}
}

func TestEngineServiceSettings(t *testing.T) {
	setEngineConfigEnv(t)
	t.Setenv("AUTH_DATABASE_URL", "postgres://pool")
	t.Setenv("AUTH_MIGRATIONS_DATABASE_URL", "postgres://auth")
	t.Setenv("STORAGE_MIGRATIONS_DATABASE_URL", "postgres://storage")
	t.Setenv("CONSTELLATION_METADATA_DATABASE_URL", "postgres://metadata")
	t.Setenv("AUTH_SMTP_PASS", "password")

	cfg, _, err := loadServiceConfigs(sharedCommand(), Version)
	if err != nil {
		t.Fatal(err)
	}

	if cfg.auth.Postgres.URL != "postgres://pool" {
		t.Error("Auth pool did not receive AUTH_DATABASE_URL")
	}

	if cfg.auth.Postgres.MigrationsURL != "postgres://auth" {
		t.Error("Auth migrations did not receive AUTH_MIGRATIONS_DATABASE_URL")
	}

	if cfg.storage.PostgresMigrationsSource != "postgres://storage" {
		t.Error("Storage migrations did not receive STORAGE_MIGRATIONS_DATABASE_URL")
	}

	if cfg.graphql.MetadataDatabaseURL != "postgres://metadata" {
		t.Error("Constellation did not receive CONSTELLATION_METADATA_DATABASE_URL")
	}

	if cfg.auth.SMTP.Password != "password" {
		t.Error("Auth did not receive AUTH_SMTP_PASS")
	}
}

func TestSharedSettings(t *testing.T) {
	for _, tt := range []struct{ name, url, origin string }{
		{"origin", "http://hasura:8080", "http://hasura:8080"},
		{"trailing slash", "https://hasura.example.test/", "https://hasura.example.test"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			setEngineConfigEnv(t)
			t.Setenv("ENGINE_HASURA_URL", tt.url)
			t.Setenv("ENGINE_ADMIN_SECRET", "shared")
			t.Setenv("CONSTELLATION_ADMIN_SECRET", "standalone")
			t.Setenv("HASURA_GRAPHQL_ADMIN_SECRET", "standalone")
			t.Setenv("HASURA_GRAPHQL_GRAPHQL_URL", "standalone")
			t.Setenv("HASURA_ENDPOINT", "standalone")

			cfg, _, err := loadServiceConfigs(sharedCommand(), Version)
			if err != nil {
				t.Fatal(err)
			}

			if cfg.auth.Hasura.AdminSecret != "shared" ||
				cfg.storage.HasuraAdminSecret != "shared" ||
				cfg.graphql.AdminSecret != "shared" {
				t.Error("services did not receive the engine admin secret")
			}

			if cfg.auth.Hasura.GraphQLURL != tt.origin+"/v1/graphql" ||
				cfg.storage.HasuraEndpoint != tt.origin+"/v1" ||
				cfg.graphql.HasuraUpstreamURL != tt.origin+"/" {
				t.Error("services did not receive the expected Hasura endpoints")
			}
		})
	}
}

func TestEngineRejectsInvalidSharedSettings(t *testing.T) {
	for _, tt := range []struct {
		name, setting string
		value         *string
	}{
		{"missing secret", "ENGINE_ADMIN_SECRET", nil},
		{"empty secret", "ENGINE_ADMIN_SECRET", new("")},
		{"missing URL", "ENGINE_HASURA_URL", nil},
		{"empty URL", "ENGINE_HASURA_URL", new("")},
		{"relative URL", "ENGINE_HASURA_URL", new("private")},
		{"unsupported scheme", "ENGINE_HASURA_URL", new("ftp://private")},
		{"missing host", "ENGINE_HASURA_URL", new("https://:8080")},
		{"malformed URL", "ENGINE_HASURA_URL", new("http://private:bad")},
		{"path", "ENGINE_HASURA_URL", new("https://private/v1")},
		{"query", "ENGINE_HASURA_URL", new("https://private/?x=1")},
		{"empty query", "ENGINE_HASURA_URL", new("https://private?")},
		{"fragment", "ENGINE_HASURA_URL", new("https://private/#x")},
		{"empty fragment", "ENGINE_HASURA_URL", new("https://private#")},
		{"user info", "ENGINE_HASURA_URL", new("https://private@hasura")},
		{"invalid proxy", "CONSTELLATION_HASURA_UPSTREAM_URL", new("http://private/%zz")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			setEngineConfigEnv(t)
			t.Setenv("HASURA_GRAPHQL_ADMIN_SECRET", "private")
			t.Setenv("CONSTELLATION_ADMIN_SECRET", "private")
			t.Setenv("HASURA_GRAPHQL_GRAPHQL_URL", "https://private/v1/graphql")
			t.Setenv("HASURA_ENDPOINT", "https://private/v1")

			if tt.value == nil {
				if err := os.Unsetenv(tt.setting); err != nil {
					t.Fatal(err)
				}
			} else {
				t.Setenv(tt.setting, *tt.value)
			}

			start := func(context.Context, *http.Server, serve.Options, ...serve.Definition) error {
				t.Fatal("started services with invalid configuration")
				return nil
			}

			before := os.Environ()

			err := engineCommand(
				commandServe(start, newLogger),
			).Run(t.Context(), []string{"nhost-engine", "serve"})
			if !slices.Equal(before, os.Environ()) {
				t.Error("failed configuration load changed the environment")
			}

			if err == nil || !strings.Contains(err.Error(), tt.setting) ||
				strings.Contains(err.Error(), "--") || strings.Contains(err.Error(), "private") {
				t.Fatalf("expected a redacted error naming %s", tt.setting)
			}
		})
	}
}

func TestEngineDefinitions(t *testing.T) {
	for _, tt := range []struct {
		name                                   string
		env                                    map[string]string
		args                                   []string
		address                                string
		readTimeout, writeTimeout, idleTimeout time.Duration
	}{
		{
			name: "service paths by default", address: ":8000",
			readTimeout: 30 * time.Second, writeTimeout: 5 * time.Minute, idleTimeout: 120 * time.Second,
		},
		{
			name: "empty ENGINE_BIND uses the default address",
			env:  map[string]string{"ENGINE_BIND": ""}, address: ":8000",
			readTimeout: 30 * time.Second, writeTimeout: 5 * time.Minute, idleTimeout: 120 * time.Second,
		},
		{
			name: "empty HTTP timeouts use the defaults",
			env: map[string]string{
				"ENGINE_HTTP_READ_TIMEOUT":  "",
				"ENGINE_HTTP_WRITE_TIMEOUT": "",
				"ENGINE_HTTP_IDLE_TIMEOUT":  "",
			},
			address:     ":8000",
			readTimeout: 30 * time.Second, writeTimeout: 5 * time.Minute, idleTimeout: 120 * time.Second,
		},
		{
			name: "environment overrides and flag precedence",
			env: map[string]string{
				"ENGINE_BIND":               "127.0.0.1:10001",
				"ENGINE_HTTP_READ_TIMEOUT":  "180ms",
				"ENGINE_HTTP_WRITE_TIMEOUT": "2s",
				"ENGINE_HTTP_IDLE_TIMEOUT":  "37s",
			},
			args:        []string{"--bind", "127.0.0.1:0"},
			address:     "127.0.0.1:0",
			readTimeout: 180 * time.Millisecond, writeTimeout: 2 * time.Second, idleTimeout: 37 * time.Second,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			setEngineConfigEnv(t)

			for key, value := range tt.env {
				t.Setenv(key, value)
			}

			server, _, definitions := engineDefinitions(t, tt.args...)

			headerTimeout := min(tt.readTimeout, 5*time.Second)
			if server.Addr != tt.address || server.ReadHeaderTimeout != headerTimeout ||
				server.ReadTimeout != tt.readTimeout ||
				server.WriteTimeout != tt.writeTimeout ||
				server.IdleTimeout != tt.idleTimeout {
				t.Fatalf(
					"unexpected shared server config: address %s, read %s, write %s, header %s, idle %s",
					server.Addr,
					server.ReadTimeout,
					server.WriteTimeout,
					server.ReadHeaderTimeout,
					server.IdleTimeout,
				)
			}

			names := []string{"auth", "storage", "constellation"}
			paths := []string{"/auth", "/storage", "/graphql"}
			wantTimeouts := []*serve.RequestTimeouts{{}, {}, nil}

			if len(definitions) != len(names)+1 {
				t.Fatalf("got %d routes; want %d", len(definitions), len(names)+1)
			}

			checkHealth(t, definitions[len(names)])

			for i, def := range definitions[:len(names)] {
				patterns := []string{paths[i], paths[i] + "/"}
				if def.Name != names[i] || !slices.Equal(def.Patterns, patterns) {
					t.Errorf(
						"service %q patterns %q, want %q %q",
						def.Name,
						def.Patterns,
						names[i],
						patterns,
					)
				}

				want := wantTimeouts[i]
				if !reflect.DeepEqual(def.Timeouts, want) {
					t.Errorf(
						"route %s timeout overrides = %+v, want %+v",
						def.Name,
						def.Timeouts,
						want,
					)
				}
			}
		})
	}
}

func engineDefinitions(
	t *testing.T,
	extraArgs ...string,
) (*http.Server, serve.Options, []serve.Definition) {
	t.Helper()

	var (
		server      *http.Server
		options     serve.Options
		definitions []serve.Definition
	)

	start := func(_ context.Context, shared *http.Server, opts serve.Options, configured ...serve.Definition) error {
		server = shared
		options = opts
		definitions = configured

		return errStopBeforeBind
	}

	args := append([]string{"nhost-engine", "serve"}, extraArgs...)
	if err := engineCommand(
		commandServe(start, newLogger),
	).Run(t.Context(), args); !errors.Is(
		err,
		errStopBeforeBind,
	) {
		t.Fatalf("loading listener definitions: %v", err)
	}

	return server, options, definitions
}

//nolint:paralleltest // The parent sets the environment for the shared engine listener.
func TestEnginePlayground(t *testing.T) {
	setEngineConfigEnv(t)

	path := filepath.Join(t.TempDir(), "metadata.toml")
	if err := os.WriteFile(path, []byte("databases = []\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Setenv("CONSTELLATION_METADATA_PATH", path)
	t.Setenv("CONSTELLATION_METADATA_DATABASE_URL", "")
	t.Setenv("CONSTELLATION_HASURA_UPSTREAM_URL", "")
	t.Setenv(
		"CONSTELLATION_JWT_SECRET",
		`{"type":"HS256","key":"`+strings.Repeat("fixture", 5)+`"}`,
	)
	t.Setenv("CONSTELLATION_ENABLE_PLAYGROUND", "true")
	_, opts, routes := engineDefinitions(t)
	// Run the composed Constellation route without starting Auth or Storage.
	routes = slices.DeleteFunc(
		routes,
		func(d serve.Definition) bool { return d.Name == "auth" || d.Name == "storage" },
	)
	base, _ := startListener(t, opts, routes)

	tests := []struct {
		name, path string
		marker     []string
		want       string
	}{
		{"ingress", "/graphql/", []string{"1"}, "/v1/graphql"},
		{"direct", "/graphql/", nil, "/graphql/v1/graphql"},
		{"bare ingress", "/graphql", []string{"1"}, "/v1/graphql"},
		{"bare direct", "/graphql", nil, "/graphql/v1/graphql"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			page := get(t, base+tt.path, http.StatusOK, tt.marker...)
			if strings.Count(page, `location.host + "`+tt.want+`"`) != 2 {
				t.Errorf("expected query and subscription URLs to use %q", tt.want)
			}
		})
	}
}

func checkHealth(t *testing.T, health serve.Definition) {
	t.Helper()

	if health.Name != "health" || !slices.Equal(health.Patterns, []string{"GET /healthz"}) {
		t.Fatalf("unexpected health route: %s %q", health.Name, health.Patterns)
	}

	service, err := health.Build(t.Context(), slog.Default())
	if err != nil {
		t.Fatal(err)
	}

	w := httptest.NewRecorder()
	service.Handler.ServeHTTP(
		w,
		httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/healthz", nil),
	)

	if w.Code != http.StatusOK || w.Body.String() != "ok" {
		t.Errorf("health response: %d %q", w.Code, w.Body.String())
	}
}

func TestEngineRejectsNonPublicFlags(t *testing.T) {
	t.Parallel()

	for _, flag := range []string{"auth-bind", "admin-secret", "hasura-url", "http-read-timeout", "http-write-timeout", "http-idle-timeout"} {
		t.Run(flag, func(t *testing.T) {
			t.Parallel()

			command := engineCommand(commandServe(serve.Run, newLogger))

			err := command.Run(
				t.Context(),
				[]string{"nhost-engine", "serve", "--" + flag, "private"},
			)
			if err == nil ||
				!strings.Contains(err.Error(), "flag provided but not defined: -"+flag) ||
				strings.Contains(err.Error(), "private") {
				t.Fatalf("expected --%s to be rejected without printing its value", flag)
			}
		})
	}
}

func TestEngineRejectsInvalidTimeout(t *testing.T) {
	for _, tt := range []struct {
		name, setting, value, reason string
	}{
		{"read parse error", "ENGINE_HTTP_READ_TIMEOUT", "private-input", "invalid environment value"},
		{"write parse error", "ENGINE_HTTP_WRITE_TIMEOUT", "private-input", "invalid environment value"},
		{"idle parse error", "ENGINE_HTTP_IDLE_TIMEOUT", "private-input", "invalid environment value"},
		{"zero idle", "ENGINE_HTTP_IDLE_TIMEOUT", "0s", "must be greater than 0"},
		{"zero read", "ENGINE_HTTP_READ_TIMEOUT", "0s", "must be greater than 0"},
		{"negative write", "ENGINE_HTTP_WRITE_TIMEOUT", "-1s", "must be greater than 0"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			setEngineConfigEnv(t)
			t.Setenv("ENGINE_HTTP_READ_TIMEOUT", "1s")
			t.Setenv("ENGINE_HTTP_WRITE_TIMEOUT", "2s")
			t.Setenv(tt.setting, tt.value)

			err := engineCommand(
				commandServe(serve.Run, newLogger),
			).Run(t.Context(), []string{"nhost-engine", "serve", "--bind", "invalid-bind-address"})
			if err == nil || !strings.Contains(err.Error(), tt.setting) ||
				!strings.Contains(err.Error(), tt.reason) || strings.Contains(err.Error(), "--") {
				t.Fatalf("want an error naming %s with reason %q", tt.setting, tt.reason)
			}

			if strings.Contains(err.Error(), tt.value) {
				t.Fatal("configuration error exposed the supplied value")
			}
		})
	}
}

func TestEngineAuthIssuer(t *testing.T) {
	const serverURL = "https://auth.example.test/v1"

	for _, tt := range []struct{ name, issuerField, want string }{
		{"default", "", serverURL},
		{"explicit", `,"issuer":"https://issuer.example.test"`, "https://issuer.example.test"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			setEngineConfigEnv(t)
			t.Setenv("AUTH_SERVER_URL", serverURL)
			t.Setenv(
				"AUTH_JWT_SECRET",
				`{"type":"HS256","key":"`+strings.Repeat("fixture", 5)+`"`+tt.issuerField+`}`,
			)

			cfg, _, err := loadServiceConfigs(sharedCommand(), Version)
			if err != nil {
				t.Fatal(err)
			}

			// Resolve the issuer using the same constructor used by Auth's builder.
			getter, err := controller.NewJWTGetter(
				[]byte(
					cfg.auth.Hasura.JWTSecret,
				),
				0,
				nil,
				controller.ElevationConfig{},
				nil,
				cfg.auth.ServerURL,
				"",
			)
			if err != nil {
				t.Fatal(err)
			}

			if got := getter.Issuer(); got != tt.want {
				t.Errorf("Auth issuer = %q; want %q", got, tt.want)
			}
		})
	}
}

func setEngineConfigEnv(t *testing.T) {
	t.Helper()

	// Isolate optional settings too: startup removes any inherited settings it uses.
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if !strings.HasPrefix(key, "ENGINE_") && !strings.HasPrefix(key, "AUTH_") &&
			!strings.HasPrefix(key, "STORAGE_") && !strings.HasPrefix(key, "CONSTELLATION_") {
			continue
		}

		t.Setenv(key, "")

		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}

	t.Setenv("AUTH_ENCRYPTION_KEY", "test-placeholder")
	t.Setenv("AUTH_DATABASE_URL", "postgres://auth-pool")
	t.Setenv("AUTH_MIGRATIONS_DATABASE_URL", "postgres://auth-migrations")
	t.Setenv("AUTH_JWT_SECRET", "test-placeholder")
	t.Setenv("STORAGE_MIGRATIONS_DATABASE_URL", "test-placeholder")
	t.Setenv("ENGINE_ADMIN_SECRET", "test-placeholder")
	t.Setenv("ENGINE_HASURA_URL", "http://hasura:8080")
	t.Setenv("CONSTELLATION_JWT_SECRET", "test-placeholder")
}

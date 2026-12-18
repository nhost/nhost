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
)

var errStopBeforeBind = errors.New("stop before opening sockets")

func TestServeLoadsConfigBeforeStartingServices(t *testing.T) {
	t.Setenv("ENGINE_DEBUG", "false")
	setEngineConfigEnv(t)
	t.Setenv("ENGINE_BIND", "invalid-bind-address")

	for _, tt := range []struct {
		name string
		env  string
		flag string
	}{
		{"Auth", "AUTH_ENCRYPTION_KEY", "encryption-key"},
		{"Storage", "POSTGRES_MIGRATIONS_SOURCE", "postgres-migrations-source"},
		{"Constellation", "CONSTELLATION_JWT_SECRET", "jwt-secret"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(tt.env, "")

			if err := os.Unsetenv(tt.env); err != nil {
				t.Fatal(err)
			}

			// No socket can bind this address. These flags also must not be passed
			// down to the service config loaders.
			err := engineCommand(
				commandServe(serve.Run, newLogger),
			).Run(t.Context(), []string{
				"nhost-engine", "serve", "--bind", "invalid-bind-address", "--debug",
			})
			if err == nil || !strings.Contains(err.Error(), tt.name) ||
				!strings.Contains(err.Error(), tt.flag) {
				t.Fatalf(
					"error = %v; want a %s configuration error naming %s",
					err,
					tt.name,
					tt.flag,
				)
			}
		})
	}
}

func TestEngineDefinitions(t *testing.T) {
	setEngineConfigEnv(t)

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
			name: "environment overrides and flag precedence",
			env: map[string]string{
				"ENGINE_BIND":                      "127.0.0.1:10001",
				"CONSTELLATION_HTTP_READ_TIMEOUT":  "180ms",
				"CONSTELLATION_HTTP_WRITE_TIMEOUT": "2s",
				"CONSTELLATION_HTTP_IDLE_TIMEOUT":  "37s",
			},
			args:        []string{"--bind", "127.0.0.1:0"},
			address:     "127.0.0.1:0",
			readTimeout: 180 * time.Millisecond, writeTimeout: 2 * time.Second, idleTimeout: 37 * time.Second,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for key, value := range tt.env {
				t.Setenv(key, value)
			}

			server, definitions := engineDefinitions(t, tt.args...)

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

func engineDefinitions(t *testing.T, extraArgs ...string) (*http.Server, []serve.Definition) {
	t.Helper()

	var (
		server      *http.Server
		definitions []serve.Definition
	)

	start := func(_ context.Context, shared *http.Server, _ serve.Options, configured ...serve.Definition) error {
		server = shared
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

	return server, definitions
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
	_, routes := engineDefinitions(t)
	// Run the composed Constellation route without starting Auth or Storage.
	routes = slices.DeleteFunc(
		routes,
		func(d serve.Definition) bool { return d.Name == "auth" || d.Name == "storage" },
	)
	base, _ := startListener(t, routes)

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

func TestEngineRejectsSeparateBindFlag(t *testing.T) {
	t.Parallel()

	command := engineCommand(commandServe(serve.Run, newLogger))

	err := command.Run(t.Context(), []string{"nhost-engine", "serve", "--auth-bind", "127.0.0.1:0"})
	if err == nil || !strings.Contains(err.Error(), "flag provided but not defined: -auth-bind") {
		t.Fatalf("expected the separate Auth bind flag to be rejected, got %v", err)
	}
}

func TestEngineRejectsInvalidConstellationTimeout(t *testing.T) {
	setEngineConfigEnv(t)

	for _, tt := range []struct {
		name, setting, value, reason string
	}{
		{"read parse error", "CONSTELLATION_HTTP_READ_TIMEOUT", "private-input", "invalid environment value"},
		{"write parse error", "CONSTELLATION_HTTP_WRITE_TIMEOUT", "private-input", "invalid environment value"},
		{"idle parse error", "CONSTELLATION_HTTP_IDLE_TIMEOUT", "private-input", "invalid environment value"},
		{"zero idle", "CONSTELLATION_HTTP_IDLE_TIMEOUT", "0s", "must be greater than 0"},
		{"zero read", "CONSTELLATION_HTTP_READ_TIMEOUT", "0s", "must be greater than 0"},
		{"negative write", "CONSTELLATION_HTTP_WRITE_TIMEOUT", "-1s", "must be greater than 0"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("CONSTELLATION_HTTP_READ_TIMEOUT", "1s")
			t.Setenv("CONSTELLATION_HTTP_WRITE_TIMEOUT", "2s")
			t.Setenv(tt.setting, tt.value)

			err := engineCommand(
				commandServe(serve.Run, newLogger),
			).Run(t.Context(), []string{"nhost-engine", "serve", "--bind", "invalid-bind-address"})
			if err == nil || !strings.Contains(err.Error(), tt.setting) ||
				!strings.Contains(err.Error(), tt.reason) {
				t.Fatalf("want an error naming %s with reason %q", tt.setting, tt.reason)
			}

			if strings.Contains(err.Error(), tt.value) {
				t.Fatal("configuration error exposed the supplied value")
			}
		})
	}
}

func TestEngineAuthIssuer(t *testing.T) {
	setEngineConfigEnv(t)

	const serverURL = "https://auth.example.test/v1"
	t.Setenv("AUTH_SERVER_URL", serverURL)

	for _, tt := range []struct{ name, issuerField, want string }{
		{"default", "", serverURL},
		{"explicit", `,"issuer":"https://issuer.example.test"`, "https://issuer.example.test"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(
				"HASURA_GRAPHQL_JWT_SECRET",
				`{"type":"HS256","key":"`+strings.Repeat("fixture", 5)+`"`+tt.issuerField+`}`,
			)

			cfg, err := loadServiceConfigs(t.Context(), "")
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

	for _, key := range []string{
		"ENGINE_BIND", "ENGINE_METRICS_ENABLED",
		"ENGINE_SHUTDOWN_TIMEOUT", "ENGINE_SHUTDOWN_CLEANUP_RESERVE",
	} {
		t.Setenv(key, "")

		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}

	t.Setenv("AUTH_ENCRYPTION_KEY", "test-placeholder")
	t.Setenv("POSTGRES_MIGRATIONS_SOURCE", "test-placeholder")
	t.Setenv("CONSTELLATION_ADMIN_SECRET", "test-placeholder")
	t.Setenv("CONSTELLATION_JWT_SECRET", "test-placeholder")
	t.Setenv("CONSTELLATION_HTTP_READ_TIMEOUT", "")
	t.Setenv("CONSTELLATION_HTTP_WRITE_TIMEOUT", "")
	t.Setenv("CONSTELLATION_HTTP_IDLE_TIMEOUT", "")
}

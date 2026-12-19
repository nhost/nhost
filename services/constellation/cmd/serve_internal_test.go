package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime/trace"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	serveutil "github.com/nhost/nhost/internal/lib/serve"
	"github.com/nhost/nhost/services/constellation/controller"
	"github.com/urfave/cli/v3"
)

func readGraphQLRequestBodyLimitFlag(t *testing.T, flags []cli.Flag, args []string) int64 {
	t.Helper()

	var gotLimit int64

	cmd := &cli.Command{
		Name: "serve", Flags: flags,
		Action: func(_ context.Context, cmd *cli.Command) error {
			gotLimit = cmd.Int64(flagGraphQLRequestBodyLimitBytes)
			return nil
		},
	}
	if err := cmd.Run(t.Context(), append([]string{"serve"}, args...)); err != nil {
		t.Fatalf("running cli: %v", err)
	}

	return gotLimit
}

func TestGraphQLRequestBodyLimitFlag(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		args []string
		want int64
	}{
		{"default", nil, controller.DefaultMaxGraphQLRequestBodyBytes},
		{"explicit positive limit", []string{"--" + flagGraphQLRequestBodyLimitBytes, "1024"}, 1024},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			flags := serverFlagsWithoutEnvVarsForTest(t, flagGraphQLRequestBodyLimitBytes)
			if got := readGraphQLRequestBodyLimitFlag(t, flags, tc.args); got != tc.want {
				t.Errorf("body limit = %d; want %d", got, tc.want)
			}
		})
	}
}

func TestGraphQLRequestBodyLimitFlagFromEnv(t *testing.T) {
	t.Setenv("CONSTELLATION_GRAPHQL_REQUEST_BODY_LIMIT_BYTES", "2048")

	flags := serverFlagsByNameForTest(t, flagGraphQLRequestBodyLimitBytes)
	if got := readGraphQLRequestBodyLimitFlag(t, flags, nil); got != 2048 {
		t.Errorf("body limit = %d; want 2048", got)
	}
}

func runHTTPOptions(t *testing.T, args []string) (*http.Server, error) {
	t.Helper()

	return runHTTPOptionsWithFlags(
		t,
		serverFlagsWithoutEnvVarsForTest(
			t,
			flagHTTPReadTimeout,
			flagHTTPWriteTimeout,
			flagHTTPIdleTimeout,
		),
		args,
	)
}

func runHTTPOptionsWithFlags(
	t *testing.T,
	flags []cli.Flag,
	args []string,
) (*http.Server, error) {
	t.Helper()

	var (
		gotTimeouts *http.Server
		gotErr      error
	)

	cmd := &cli.Command{
		Name:  "serve",
		Flags: flags,
		Action: func(_ context.Context, cmd *cli.Command) error {
			gotTimeouts, gotErr = configuredHTTPServer(cmd)

			return nil
		},
	}

	if err := cmd.Run(context.Background(), append([]string{"serve"}, args...)); err != nil {
		t.Fatalf("running cli: %v", err)
	}

	return gotTimeouts, gotErr
}

func TestHTTPOptionsConfig(t *testing.T) {
	t.Parallel()

	const (
		customReadTimeout  = 45 * time.Second
		shortReadTimeout   = 2 * time.Second
		customWriteTimeout = 2 * time.Minute
		customIdleTimeout  = 3 * time.Minute
	)

	tests := []struct {
		name           string
		args           []string
		wantRead       time.Duration
		wantReadHeader time.Duration
		wantWrite      time.Duration
		wantIdle       time.Duration
		wantErrText    string
	}{
		{
			name:           "default timeouts",
			args:           nil,
			wantRead:       defaultHTTPReadTimeout,
			wantReadHeader: maxHTTPReadHeaderTimeout,
			wantWrite:      defaultHTTPWriteTimeout,
			wantIdle:       defaultHTTPIdleTimeout,
		},
		{
			name: "explicit positive timeouts",
			args: []string{
				"--" + flagHTTPReadTimeout, customReadTimeout.String(),
				"--" + flagHTTPWriteTimeout, customWriteTimeout.String(),
				"--" + flagHTTPIdleTimeout, customIdleTimeout.String(),
			},
			wantRead:       customReadTimeout,
			wantReadHeader: maxHTTPReadHeaderTimeout,
			wantWrite:      customWriteTimeout,
			wantIdle:       customIdleTimeout,
		},
		{
			name: "short read timeout also caps header reads",
			args: []string{
				"--" + flagHTTPReadTimeout, shortReadTimeout.String(),
			},
			wantRead:       shortReadTimeout,
			wantReadHeader: shortReadTimeout,
			wantWrite:      defaultHTTPWriteTimeout,
			wantIdle:       defaultHTTPIdleTimeout,
		},
		{
			name:        "zero read timeout rejected",
			args:        []string{"--" + flagHTTPReadTimeout, "0s"},
			wantErrText: flagHTTPReadTimeout,
		},
		{
			name:        "zero write timeout rejected",
			args:        []string{"--" + flagHTTPWriteTimeout, "0s"},
			wantErrText: flagHTTPWriteTimeout,
		},
		{
			name:        "zero idle timeout rejected",
			args:        []string{"--" + flagHTTPIdleTimeout, "0s"},
			wantErrText: flagHTTPIdleTimeout,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			timeouts, err := runHTTPOptions(t, tt.args)
			if tt.wantErrText != "" {
				if err == nil {
					t.Fatalf("expected error containing %q", tt.wantErrText)
				}

				if !strings.Contains(err.Error(), tt.wantErrText) {
					t.Fatalf("error %q does not contain %q", err, tt.wantErrText)
				}

				return
			}

			if err != nil {
				t.Fatalf("httpOptions unexpected error: %v", err)
			}

			if timeouts.ReadTimeout != tt.wantRead {
				t.Errorf("Timeouts.Read = %s; want %s", timeouts.ReadTimeout, tt.wantRead)
			}

			if timeouts.ReadHeaderTimeout != tt.wantReadHeader {
				t.Errorf(
					"ReadHeaderTimeout = %s; want %s",
					timeouts.ReadHeaderTimeout,
					tt.wantReadHeader,
				)
			}

			if timeouts.WriteTimeout != tt.wantWrite {
				t.Errorf("Timeouts.Write = %s; want %s", timeouts.WriteTimeout, tt.wantWrite)
			}

			if timeouts.IdleTimeout != tt.wantIdle {
				t.Errorf("IdleTimeout = %s; want %s", timeouts.IdleTimeout, tt.wantIdle)
			}
		})
	}
}

func TestHTTPOptionsConfigFromEnv(t *testing.T) {
	const (
		envReadTimeout  = 45 * time.Second
		envWriteTimeout = 2 * time.Minute
		envIdleTimeout  = 3 * time.Minute
	)

	t.Setenv("CONSTELLATION_HTTP_READ_TIMEOUT", envReadTimeout.String())
	t.Setenv("CONSTELLATION_HTTP_WRITE_TIMEOUT", envWriteTimeout.String())
	t.Setenv("CONSTELLATION_HTTP_IDLE_TIMEOUT", envIdleTimeout.String())

	timeouts, err := runHTTPOptionsWithFlags(
		t,
		serverFlagsByNameForTest(
			t,
			flagHTTPReadTimeout,
			flagHTTPWriteTimeout,
			flagHTTPIdleTimeout,
		),
		nil,
	)
	if err != nil {
		t.Fatalf("httpOptions unexpected error: %v", err)
	}

	if timeouts.ReadTimeout != envReadTimeout {
		t.Errorf("Timeouts.Read = %s; want %s", timeouts.ReadTimeout, envReadTimeout)
	}

	if timeouts.ReadHeaderTimeout != maxHTTPReadHeaderTimeout {
		t.Errorf(
			"ReadHeaderTimeout = %s; want %s",
			timeouts.ReadHeaderTimeout,
			maxHTTPReadHeaderTimeout,
		)
	}

	if timeouts.WriteTimeout != envWriteTimeout {
		t.Errorf("Timeouts.Write = %s; want %s", timeouts.WriteTimeout, envWriteTimeout)
	}

	if timeouts.IdleTimeout != envIdleTimeout {
		t.Errorf("IdleTimeout = %s; want %s", timeouts.IdleTimeout, envIdleTimeout)
	}
}

// serverFlagsWithoutEnvVarsForTest reuses the production flag definitions while
// clearing process-environment sources so default-value tests are independent
// from a developer or CI environment.
func serverFlagsWithoutEnvVarsForTest(t *testing.T, names ...string) []cli.Flag {
	t.Helper()

	flags := serverFlagsByNameForTest(t, names...)
	for _, flag := range flags {
		clearFlagSourcesForTest(t, flag)
	}

	return flags
}

func serverFlagsByNameForTest(t *testing.T, names ...string) []cli.Flag {
	t.Helper()

	flags := make([]cli.Flag, 0, len(names))
	for _, name := range names {
		flags = append(flags, serverFlagByNameForTest(t, name))
	}

	return flags
}

func serverFlagByNameForTest(t *testing.T, name string) cli.Flag {
	t.Helper()

	for _, flag := range serverFlags() {
		if slices.Contains(flag.Names(), name) {
			return flag
		}
	}

	t.Fatalf("server flag %q not found", name)

	return nil
}

func clearFlagSourcesForTest(t *testing.T, flag cli.Flag) {
	t.Helper()

	switch typedFlag := flag.(type) {
	case *cli.BoolFlag:
		typedFlag.Sources = cli.ValueSourceChain{}
	case *cli.StringSliceFlag:
		typedFlag.Sources = cli.ValueSourceChain{}
	case *cli.Int64Flag:
		typedFlag.Sources = cli.ValueSourceChain{}
	case *cli.DurationFlag:
		typedFlag.Sources = cli.ValueSourceChain{}
	case *cli.StringFlag:
		typedFlag.Sources = cli.ValueSourceChain{}
	default:
		t.Fatalf("clearing env sources for %v: unsupported flag type %T", flag.Names(), flag)
	}
}

func runHasuraUpstreamURL(
	t *testing.T,
	flags []cli.Flag,
	args []string,
) (string, error) {
	t.Helper()

	var gotURL string

	cmd := &cli.Command{
		Name:  "serve",
		Flags: flags,
		Action: func(_ context.Context, cmd *cli.Command) error {
			gotURL = cmd.String(flagHasuraUpstreamURL)

			return nil
		},
	}

	if err := cmd.Run(context.Background(), append([]string{"serve"}, args...)); err != nil {
		return gotURL, fmt.Errorf("running cli: %w", err)
	}

	return gotURL, nil
}

func TestHasuraUpstreamURLDefaultAndDisable(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		args []string
		want string
	}{
		{
			name: "default targets Nhost sidecar",
			args: nil,
			want: defaultHasuraUpstreamURL,
		},
		{
			name: "explicit empty disables proxy",
			args: []string{"--" + flagHasuraUpstreamURL, ""},
			want: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			gotURL, err := runHasuraUpstreamURL(
				t,
				serverFlagsWithoutEnvVarsForTest(t, flagHasuraUpstreamURL),
				tt.args,
			)
			if err != nil {
				t.Fatalf("running cli: %v", err)
			}

			if gotURL != tt.want {
				t.Errorf("hasura upstream URL = %q; want %q", gotURL, tt.want)
			}
		})
	}
}

func TestHasuraUpstreamURLEmptyEnvDisablesProxy(t *testing.T) {
	t.Setenv("CONSTELLATION_HASURA_UPSTREAM_URL", "")

	gotURL, err := runHasuraUpstreamURL(
		t,
		serverFlagsByNameForTest(t, flagHasuraUpstreamURL),
		nil,
	)
	if err != nil {
		t.Fatalf("running cli: %v", err)
	}

	if gotURL != "" {
		t.Errorf("hasura upstream URL from empty env = %q; want empty", gotURL)
	}
}

func TestServeOccupiedPublicPort(t *testing.T) {
	t.Parallel()

	listener := standaloneListener(t)

	cmd, args := standaloneServeFixture(t, listener.Addr().String())
	if err := cmd.Run(t.Context(), args); !errors.Is(err, syscall.EADDRINUSE) {
		t.Fatalf("serve error = %v; want address in use", err)
	}
}

func standaloneListener(t *testing.T) net.Listener {
	t.Helper()

	var config net.ListenConfig

	listener, err := config.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := listener.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
			t.Error(err)
		}
	})

	return listener
}

func standaloneServeFixture(t *testing.T, address string) (*cli.Command, []string) {
	t.Helper()

	path := filepath.Join(t.TempDir(), "metadata.toml")
	if err := os.WriteFile(path, []byte("databases = []\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	cmd := CommandServe()
	for _, flag := range cmd.Flags {
		clearFlagSourcesForTest(t, flag)
	}

	return cmd, []string{
		"serve",
		"--" + flagBindAddress, address,
		"--" + flagMetadataPath, path,
		"--" + flagAdminSecret, "test-admin-secret",
		"--" + flagJWTSecret, `{"type":"HS256","key":"test-jwt-secret-32-bytes-long-1234"}`,
		"--" + flagHasuraUpstreamURL, "",
	}
}

func TestServeRepeatedCORSAllowedOrigins(t *testing.T) {
	t.Parallel()

	const (
		firstOrigin  = "https://first.example.com"
		secondOrigin = "https://second.example.com"
		waitLimit    = 5 * time.Second
	)

	listener := standaloneListener(t)
	addr := listener.Addr().String()

	cmd, args := standaloneServeFixture(t, addr)
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}

	args = append(
		args,
		"--"+flagCORSAllowedOrigins,
		firstOrigin,
		"--"+flagCORSAllowedOrigins,
		secondOrigin,
	)
	ctx, cancel := context.WithCancel(t.Context())

	var serveErr error

	done := make(chan struct{})
	go func() {
		defer close(done)

		serveErr = cmd.Run(ctx, args)
	}()

	t.Cleanup(func() {
		cancel()

		select {
		case <-done:
			if serveErr != nil {
				t.Errorf("serve failed: %v", serveErr)
			}
		case <-time.After(waitLimit):
			t.Error("serve did not exit after cancellation")
		}
	})

	client := &http.Client{Timeout: time.Second}
	t.Cleanup(client.CloseIdleConnections)

	baseURL := "http://" + addr

	readyCtx, cancelReadiness := context.WithTimeout(ctx, waitLimit)
	t.Cleanup(cancelReadiness)
	waitForHealth(readyCtx, t, client, baseURL+"/healthz", done)

	for _, tc := range []struct{ origin, want string }{
		{firstOrigin, firstOrigin},
		{secondOrigin, secondOrigin},
		{"https://unlisted.example.com", ""},
	} {
		t.Run(tc.origin, func(t *testing.T) {
			t.Parallel()
			assertCORSPreflight(t, client, baseURL, tc.origin, tc.want)
		})
	}
}

func waitForHealth(
	ctx context.Context,
	t *testing.T,
	client *http.Client,
	url string,
	done <-chan struct{},
) {
	t.Helper()

	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()

	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			t.Fatal(err)
		}

		if resp, err := client.Do(req); err == nil {
			if err := resp.Body.Close(); err != nil {
				t.Fatal(err)
			}

			if resp.StatusCode == http.StatusOK {
				return
			}
		}

		select {
		case <-done:
			t.Fatal("serve exited before readiness")
		case <-ctx.Done():
			t.Fatalf("waiting for readiness: %v", ctx.Err())
		case <-ticker.C:
		}
	}
}

func assertCORSPreflight(t *testing.T, client *http.Client, baseURL, origin, want string) {
	t.Helper()

	req, err := http.NewRequestWithContext(
		t.Context(),
		http.MethodOptions,
		baseURL+"/v1/graphql",
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Set("Origin", origin)
	req.Header.Set("Access-Control-Request-Method", http.MethodPost)

	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}

	if err := resp.Body.Close(); err != nil {
		t.Error(err)
	}

	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != want {
		t.Errorf("Access-Control-Allow-Origin = %q; want %q", got, want)
	}
}

//nolint:paralleltest // Runtime tracing is process-wide.
func TestProfilingLifecycle(t *testing.T) {
	if trace.IsEnabled() {
		t.Skip("runtime tracing already enabled")
	}

	tests := []struct {
		name     string
		rollback bool
	}{
		{"shutdown", false},
		{"public bind failure", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			publicAddr := "127.0.0.1:0"
			if tt.rollback {
				publicAddr = standaloneListener(t).Addr().String()
			}

			profile := standaloneListener(t)

			addr := profile.Addr().String()
			if err := profile.Close(); err != nil {
				t.Fatal(err)
			}

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			definition := serveutil.Definition{
				Name:     "profiled",
				Patterns: []string{"/"},
				Build: func(context.Context, *slog.Logger) (*serveutil.Service, error) {
					return &serveutil.Service{
						Handler:    http.NotFoundHandler(),
						Background: func(context.Context) error { cancel(); return nil },
						Close:      func(context.Context) error { return nil },
					}, nil
				},
			}

			// Run this after the profiled Build returns, but before the public bind.
			probe := serveutil.Definition{
				Name: "probe",
				Build: func(ctx context.Context, _ *slog.Logger) (*serveutil.Service, error) {
					startTimedTrace(ctx, t, addr)

					return &serveutil.Service{}, nil
				},
			}

			var expired atomic.Bool

			err := serveutil.Run(ctx, &http.Server{Addr: publicAddr}, serveutil.Options{
				Logger:          slog.New(slog.DiscardHandler),
				ShutdownTimeout: 500 * time.Millisecond,
				Expire:          func() { expired.Store(true) },
			}, withProfiling(definition, addr), probe)
			if tt.rollback {
				if !errors.Is(err, syscall.EADDRINUSE) ||
					errors.Is(err, serveutil.ErrShutdownTimeout) {
					t.Errorf("rollback error = %v; want public bind failure only", err)
				}
			} else if err != nil {
				t.Errorf("shutdown: %v", err)
			}

			if expired.Load() {
				t.Error("profiling exhausted the shutdown budget")
			}

			var config net.ListenConfig

			rebound, err := config.Listen(t.Context(), "tcp", addr)
			if err != nil {
				t.Fatalf("rebinding profiling listener: %v", err)
			}

			if err := rebound.Close(); err != nil {
				t.Error(err)
			}
		})
	}
}

func startTimedTrace(stopping context.Context, t *testing.T, addr string) {
	t.Helper()

	ctx, cancel := context.WithTimeout(stopping, 5*time.Second)
	defer cancel()

	// Reusing the probe connection can leave a spare dial in StateNew.
	// Shutdown would wait for it past the test's 500ms budget.
	client := &http.Client{
		Transport: &http.Transport{DisableKeepAlives: true},
		Timeout:   5 * time.Second,
	}

	url := "http://" + addr + "/debug/pprof/"
	waitForHealth(ctx, t, client, url, nil)

	// The client must not cancel the trace when the runner stops.
	req, err := http.NewRequestWithContext(
		context.WithoutCancel(stopping),
		http.MethodGet,
		url+"trace?seconds=3",
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}

	done := make(chan struct{})
	go func() {
		defer close(done)

		resp, err := client.Do(req)
		if err != nil {
			t.Error(err)
			return
		}

		if _, err := io.Copy(io.Discard, resp.Body); err != nil {
			t.Error(err)
		}

		if err := resp.Body.Close(); err != nil {
			t.Error(err)
		}

		if resp.StatusCode != http.StatusOK {
			t.Errorf("trace: %s", resp.Status)
		}
	}()

	t.Cleanup(func() { <-done })

	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()

	for !trace.IsEnabled() {
		select {
		case <-done:
			t.Fatal("trace ended before shutdown")
		case <-ctx.Done():
			t.Fatal("waiting for trace to start")
		case <-ticker.C:
		}
	}
}

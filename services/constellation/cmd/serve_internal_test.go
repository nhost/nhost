package cmd

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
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

func runHTTPOptions(t *testing.T, args []string) (serveutil.Options, serveutil.Definition, error) {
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
) (serveutil.Options, serveutil.Definition, error) {
	t.Helper()

	var (
		gotOptions    serveutil.Options
		gotDefinition serveutil.Definition
		gotErr        error
	)

	cmd := &cli.Command{
		Name:  "serve",
		Flags: flags,
		Action: func(_ context.Context, cmd *cli.Command) error {
			var timeouts serveutil.RequestTimeouts

			gotOptions, timeouts, gotErr = httpOptions(cmd, slog.New(slog.DiscardHandler))
			if gotErr == nil {
				gotDefinition = serviceDefinition(cmd, timeouts)
			}

			return nil
		},
	}

	if err := cmd.Run(context.Background(), append([]string{"serve"}, args...)); err != nil {
		t.Fatalf("running cli: %v", err)
	}

	return gotOptions, gotDefinition, gotErr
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

			opts, definition, err := runHTTPOptions(t, tt.args)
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

			if definition.Timeouts.Read != tt.wantRead {
				t.Errorf("Timeouts.Read = %s; want %s", definition.Timeouts.Read, tt.wantRead)
			}

			if opts.ReadHeaderTimeout != tt.wantReadHeader {
				t.Errorf(
					"ReadHeaderTimeout = %s; want %s",
					opts.ReadHeaderTimeout,
					tt.wantReadHeader,
				)
			}

			if definition.Timeouts.Write != tt.wantWrite {
				t.Errorf("Timeouts.Write = %s; want %s", definition.Timeouts.Write, tt.wantWrite)
			}

			if opts.IdleTimeout != tt.wantIdle {
				t.Errorf("IdleTimeout = %s; want %s", opts.IdleTimeout, tt.wantIdle)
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

	opts, definition, err := runHTTPOptionsWithFlags(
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

	if definition.Timeouts.Read != envReadTimeout {
		t.Errorf("Timeouts.Read = %s; want %s", definition.Timeouts.Read, envReadTimeout)
	}

	if opts.ReadHeaderTimeout != maxHTTPReadHeaderTimeout {
		t.Errorf(
			"ReadHeaderTimeout = %s; want %s",
			opts.ReadHeaderTimeout,
			maxHTTPReadHeaderTimeout,
		)
	}

	if definition.Timeouts.Write != envWriteTimeout {
		t.Errorf("Timeouts.Write = %s; want %s", definition.Timeouts.Write, envWriteTimeout)
	}

	if opts.IdleTimeout != envIdleTimeout {
		t.Errorf("IdleTimeout = %s; want %s", opts.IdleTimeout, envIdleTimeout)
	}
}

func TestWithProfiling_PreservesMountAndTimeouts(t *testing.T) {
	t.Parallel()

	limits := serveutil.RequestTimeouts{Read: time.Second, Write: time.Minute}
	definition := serveutil.Mount("/constellation", serviceDefinition(&cli.Command{}, limits))

	profiled := withProfiling(definition, "127.0.0.1:0")
	if profiled.MountPath != definition.MountPath || profiled.Timeouts != limits {
		t.Errorf("profiled mount and timeouts = %q, %+v; want %q, %+v",
			profiled.MountPath, profiled.Timeouts, definition.MountPath, limits)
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

// a negative --hasura-proxy-request-body-limit-bytes used to silently disable
// the cap (same observable behaviour as `0`) because the runtime guard only
// checked `> 0`. The flag now has a Validator that surfaces the
// misconfiguration at startup rather than letting a typo accidentally disable
// a security cap.
func TestHasuraProxyBodyLimitRejectsNegative(t *testing.T) {
	t.Parallel()

	cmd := &cli.Command{
		Name: "serve",
		Flags: serverFlagsWithoutEnvVarsForTest(
			t, flagHasuraProxyRequestBodyLimitBytes,
		),
		Action: func(context.Context, *cli.Command) error { return nil },
	}

	err := cmd.Run(context.Background(), []string{
		"serve",
		"--" + flagHasuraProxyRequestBodyLimitBytes, "-1",
	})
	if err == nil {
		t.Fatal("expected error for negative limit; got nil")
	}

	if !strings.Contains(err.Error(), flagHasuraProxyRequestBodyLimitBytes) {
		t.Errorf("error %q does not name the flag", err)
	}

	if !strings.Contains(err.Error(), ">= 0") {
		t.Errorf("error %q does not document the constraint", err)
	}
}

// And the zero case still passes — it's the documented way to disable the
// cap and must remain accepted.
func TestHasuraProxyBodyLimitAcceptsZero(t *testing.T) {
	t.Parallel()

	cmd := &cli.Command{
		Name: "serve",
		Flags: serverFlagsWithoutEnvVarsForTest(
			t, flagHasuraProxyRequestBodyLimitBytes,
		),
		Action: func(context.Context, *cli.Command) error { return nil },
	}

	err := cmd.Run(context.Background(), []string{
		"serve",
		"--" + flagHasuraProxyRequestBodyLimitBytes, "0",
	})
	if err != nil {
		t.Fatalf("zero must be accepted (disables the cap), got %v", err)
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

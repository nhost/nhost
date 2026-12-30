package server

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nhost/nhost/internal/lib/oapi/middleware"
	"github.com/nhost/nhost/internal/lib/serve"
	"github.com/nhost/nhost/services/constellation/internal/jwt"
)

func testConfig(t *testing.T) Config {
	t.Helper()

	path := filepath.Join(t.TempDir(), "metadata.toml")
	if err := os.WriteFile(path, []byte("databases = []\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	return Config{
		MetadataPath:                 path,
		JWTSecret:                    `{"type":"HS256","key":"test-jwt-secret-32-bytes-long-1234"}`,
		GraphQLRequestBodyLimitBytes: 1024,
	}
}

func captureJWTContext(started chan<- context.Context) jwtBuilder {
	return func(ctx context.Context, secret string, logger *slog.Logger) (*jwt.Authenticator, error) {
		started <- ctx
		return initJWTAuth(ctx, secret, logger)
	}
}

func TestBuild_CloseWithoutBackground(t *testing.T) {
	t.Parallel()

	service, jwtCtx := buildWithObservedJWT(t.Context(), t)
	assertCloseStopsJWT(t.Context(), t, service, jwtCtx.Done())
}

func TestBuild_JWTStaysAliveDuringHTTPDrain(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	service, jwtCtx := buildWithObservedJWT(ctx, t)

	cleanupCtx := context.WithoutCancel(ctx)
	defer func() {
		if jwtCtx.Err() == nil {
			assertCloseStopsJWT(cleanupCtx, t, service, jwtCtx.Done())
		}
	}()

	requestAdmitted := make(chan struct{})
	release := make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })

	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(requestAdmitted)
		<-release
		service.Handler.ServeHTTP(w, r)
	}))
	defer front.Close()
	defer unblock()

	draining := make(chan struct{})
	front.Config.RegisterOnShutdown(func() { close(draining) })

	requestDone := make(chan error, 1)
	go func() {
		client := &http.Client{Timeout: 3 * time.Second}

		resp, err := client.Get(front.URL + "/healthz")
		if err == nil {
			err = resp.Body.Close()
		}

		requestDone <- err
	}()

	waitForEvent(t, requestAdmitted)

	cancel()

	drained := make(chan error, 1)

	shutdownCtx, stop := context.WithTimeout(t.Context(), 2*time.Second)
	defer stop()

	go func() { drained <- front.Config.Shutdown(shutdownCtx) }()

	waitForEvent(t, draining)

	select {
	case <-jwtCtx.Done():
		t.Fatal("JWT stopped while HTTP was draining")
	case <-time.After(20 * time.Millisecond):
	}

	unblock()

	if err := waitForEvent(t, drained); err != nil {
		t.Fatalf("draining HTTP: %v", err)
	}

	if err := waitForEvent(t, requestDone); err != nil {
		t.Fatalf("in-flight request: %v", err)
	}

	assertCloseStopsJWT(cleanupCtx, t, service, jwtCtx.Done())
}

func buildWithObservedJWT(ctx context.Context, t *testing.T) (*serve.Service, context.Context) {
	t.Helper()

	started := make(chan context.Context, 1)

	service, err := build(
		ctx,
		testConfig(t),
		slog.New(slog.DiscardHandler),
		captureJWTContext(started),
	)
	if err != nil {
		t.Fatalf("building service: %v", err)
	}

	return service, waitForEvent(t, started)
}

func assertCloseStopsJWT(
	ctx context.Context,
	t *testing.T,
	service *serve.Service,
	jwtDone <-chan struct{},
) {
	t.Helper()

	if err := service.Close(ctx); err != nil {
		t.Fatalf("closing service: %v", err)
	}

	select {
	case <-jwtDone:
	default:
		t.Fatal("JWT context not cancelled by Close")
	}
}

func waitForEvent[T any](t *testing.T, ch <-chan T) T {
	t.Helper()

	select {
	case event := <-ch:
		return event
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for event")

		var zero T

		return zero
	}
}

// TestBuild_LateFailureReleasesResources fails Build after the metadata
// source, JWT setup and the controller exist: the JWT stub cancels the build
// context, which Build checks last. Every owned resource must be released.
func TestBuild_LateFailureReleasesResources(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	started := make(chan context.Context, 1)

	var logs bytes.Buffer

	service, err := build(
		ctx,
		testConfig(t),
		slog.New(slog.NewTextHandler(&logs, nil)),
		func(jwtCtx context.Context, secret string, logger *slog.Logger) (*jwt.Authenticator, error) {
			started <- jwtCtx

			auth, err := initJWTAuth(jwtCtx, secret, logger)

			cancel()

			return auth, err
		},
	)
	if service != nil || !errors.Is(err, context.Canceled) ||
		!strings.Contains(err.Error(), "finishing Constellation build") {
		t.Fatalf("Build = (%v, %v); want cancellation after the router was built", service, err)
	}

	if !strings.Contains(logs.String(), "shutting down controller") {
		t.Error("controller was not closed after the late failure")
	}

	jwtCtx := <-started
	if !errors.Is(jwtCtx.Err(), context.Canceled) {
		t.Fatalf("JWT context after late failure: %v", jwtCtx.Err())
	}
}

func TestBuild_StartupCancellationCancelsJWT(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	cfg := testConfig(t)

	started := make(chan context.Context, 1)

	service, err := build(ctx, cfg, slog.New(slog.DiscardHandler),
		func(ctx context.Context, _ string, _ *slog.Logger) (*jwt.Authenticator, error) {
			started <- ctx

			cancel()

			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(2 * time.Second):
				t.Fatal("JWT startup did not observe build cancellation")
				return nil, context.DeadlineExceeded
			}
		})
	if service != nil || !errors.Is(err, context.Canceled) || (<-started).Err() == nil {
		t.Fatalf("Build = (%v, %v); want cancellation", service, err)
	}
}

func TestBuild_RejectsMissingJWTSecret(t *testing.T) {
	t.Parallel()

	cfg := testConfig(t)
	cfg.JWTSecret = ""

	started := make(chan context.Context, 1)

	service, err := build(
		t.Context(),
		cfg,
		slog.New(slog.DiscardHandler),
		captureJWTContext(started),
	)
	if service != nil || !errors.Is(err, jwt.ErrNoSecrets) ||
		!strings.Contains(err.Error(), flagJWTSecret) {
		t.Fatalf(
			"Build = (%v, %v); want %v naming %s",
			service,
			err,
			jwt.ErrNoSecrets,
			flagJWTSecret,
		)
	}

	jwtCtx := <-started
	if !errors.Is(jwtCtx.Err(), context.Canceled) {
		t.Fatalf("JWT context after startup failure: %v", jwtCtx.Err())
	}
}

// TestBuild_RejectsInvalidConfiguration runs the real Definition. Each setting
// fails at the start of Build: the metadata database URL here can't even be
// parsed, so reaching the metadata source (or JWT setup, which comes after it)
// would have returned a different error.
func TestBuild_RejectsInvalidConfiguration(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		set  func(*Config)
		want error
		hint string
	}{
		{
			"negative poll interval",
			func(cfg *Config) { cfg.SubscriptionPollInterval = -time.Second },
			errPollInterval,
			"-1s",
		},
		{
			"negative proxy cap",
			func(cfg *Config) { cfg.HasuraProxyRequestBodyLimitBytes = -1 },
			errProxyBodyLimit,
			flagHasuraProxyRequestBodyLimitBytes,
		},
		{
			"zero GraphQL cap",
			func(cfg *Config) { cfg.GraphQLRequestBodyLimitBytes = 0 },
			errFlagMustBeGreaterThanZero,
			flagGraphQLRequestBodyLimitBytes,
		},
		{
			"negative GraphQL cap",
			func(cfg *Config) { cfg.GraphQLRequestBodyLimitBytes = -1 },
			errFlagMustBeGreaterThanZero,
			flagGraphQLRequestBodyLimitBytes,
		},
		{
			"wildcard CORS with credentials",
			func(cfg *Config) { cfg.CORSAllowedOrigins = []string{"*"} },
			middleware.ErrWildcardWithCredentials,
			flagCORSAllowedOrigins,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			cfg := testConfig(t)
			cfg.MetadataDatabaseURL = "postgres://%"
			tc.set(&cfg)

			service, err := Definition(cfg).Build(t.Context(), slog.New(slog.DiscardHandler))
			if service != nil || !errors.Is(err, tc.want) ||
				!strings.Contains(err.Error(), tc.hint) {
				t.Fatalf("Build = (%v, %v); want %v and hint %q", service, err, tc.want, tc.hint)
			}
		})
	}
}

// TestBuild_SubscriptionPollInterval builds the real Definition with the zero
// (default) and a positive interval.
func TestBuild_SubscriptionPollInterval(t *testing.T) {
	t.Parallel()

	for _, interval := range []time.Duration{0, 250 * time.Millisecond} {
		cfg := testConfig(t)
		cfg.SubscriptionPollInterval = interval

		service, err := Definition(cfg).Build(t.Context(), slog.New(slog.DiscardHandler))
		if err != nil {
			t.Fatalf("Build with interval %s: %v", interval, err)
		}

		if err := service.Close(t.Context()); err != nil {
			t.Errorf("Close with interval %s: %v", interval, err)
		}
	}
}

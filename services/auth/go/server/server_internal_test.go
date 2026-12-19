package server

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/puddle/v2"
	"github.com/nhost/nhost/internal/lib/serve"
	"github.com/nhost/nhost/services/auth/go/oidc"
	"github.com/nhost/nhost/services/auth/go/providers"
)

const waitLimit = 10 * time.Second

var (
	errLaterBuild    = errors.New("fixture later Build failure")
	errMemcacheClose = errors.New("fixture Memcached close failure")
	errHeldStatus    = errors.New("held request returned non-200 status")
)

func TestBuildRejectsInvalidPrefix(t *testing.T) {
	t.Parallel()

	for _, prefix := range []string{
		"/*prefix", `/bad\prefix`, "/bad%", "/a:", "/a:b:c", "v1",
		"/v1:{p}", "/v1:{p", "{p}", "/", "/a/..", "/{}", "/v1{x:(y)}",
	} {
		t.Run(prefix, func(t *testing.T) {
			t.Parallel()

			deps := defaultBuildDependencies()
			deps.openPool = func(context.Context, PostgresConfig) (*pgxpool.Pool, error) {
				t.Fatal("opened a pool for an invalid prefix")

				return nil, nil //nolint:nilnil // Fatal above ends this test.
			}
			cfg := Config{}
			cfg.APIPrefix = prefix

			service, err := build(t.Context(), &cfg, slog.New(slog.DiscardHandler), deps)
			if service != nil || err == nil || !strings.Contains(err.Error(), "--api-prefix") {
				t.Fatalf("Build() = %v, %v; want a prefix error", service, err)
			}
		})
	}
}

// TestBuildRejectsShortRateLimitIntervals checks that an enabled bucket with
// an interval under 1ms fails before the pool opens, naming the bucket.
func TestBuildRejectsShortRateLimitIntervals(t *testing.T) {
	t.Parallel()

	valid := RateLimitBucket{Burst: 1, Interval: time.Millisecond}

	for _, tc := range []struct {
		setting, env string
		set          func(*RateLimitConfig, RateLimitBucket)
	}{
		{"global", "AUTH_RATE_LIMIT_GLOBAL_INTERVAL", func(c *RateLimitConfig, b RateLimitBucket) { c.Global = b }},
		{"email", "AUTH_RATE_LIMIT_EMAIL_INTERVAL", func(c *RateLimitConfig, b RateLimitBucket) { c.Email = b }},
		{"sms", "AUTH_RATE_LIMIT_SMS_INTERVAL", func(c *RateLimitConfig, b RateLimitBucket) { c.SMS = b }},
		{"brute-force", "AUTH_RATE_LIMIT_BRUTE_FORCE_INTERVAL", func(c *RateLimitConfig, b RateLimitBucket) { c.BruteForce = b }},
		{"signups", "AUTH_RATE_LIMIT_SIGNUPS_INTERVAL", func(c *RateLimitConfig, b RateLimitBucket) { c.Signups = b }},
		{"oauth2-server", "AUTH_RATE_LIMIT_OAUTH2_SERVER_INTERVAL", func(c *RateLimitConfig, b RateLimitBucket) { c.OAuth2Server = b }},
	} {
		for _, interval := range []time.Duration{-time.Second, 0, time.Millisecond - time.Nanosecond} {
			t.Run(fmt.Sprintf("%s %s", tc.setting, interval), func(t *testing.T) {
				t.Parallel()

				deps := defaultBuildDependencies()
				deps.openPool = func(context.Context, PostgresConfig) (*pgxpool.Pool, error) {
					t.Fatal("opened a pool with an invalid rate limit")

					return nil, nil //nolint:nilnil // Fatal above ends this test.
				}

				cfg := Config{}
				cfg.RateLimit = RateLimitConfig{
					Enabled: true, Global: valid, Email: valid, SMS: valid,
					BruteForce: valid, Signups: valid, OAuth2Server: valid,
				}
				tc.set(&cfg.RateLimit, RateLimitBucket{Burst: 1, Interval: interval})

				service, err := build(t.Context(), &cfg, slog.New(slog.DiscardHandler), deps)

				want := fmt.Sprintf(
					"%s (--rate-limit-%s-interval, %s): interval must be at least 1ms",
					interval,
					tc.setting,
					tc.env,
				)
				if service != nil || !errors.Is(err, errRateLimitInterval) ||
					!strings.Contains(err.Error(), want) {
					t.Fatalf("Build() = %v, %v; want an error naming %s", service, err, want)
				}
			})
		}
	}
}

func TestValidateConfigAcceptsRateLimitIntervals(t *testing.T) {
	t.Parallel()

	tests := []struct {
		enabled  bool
		interval time.Duration
	}{
		{true, time.Millisecond},
		{false, -time.Second},
		{false, 0},
		{false, time.Millisecond - time.Nanosecond},
		{false, time.Second},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprintf("%s enabled=%t", tt.interval, tt.enabled), func(t *testing.T) {
			t.Parallel()

			bucket := RateLimitBucket{Burst: 1, Interval: tt.interval}
			cfg := Config{}

			cfg.RateLimit = RateLimitConfig{
				Enabled: tt.enabled, Global: bucket, Email: bucket, SMS: bucket,
				BruteForce: bucket, Signups: bucket, OAuth2Server: bucket,
			}
			if _, err := validateConfig(&cfg); err != nil {
				t.Fatalf("validateConfig() = %v; want no error", err)
			}
		})
	}
}

// TestBuildValidatesWebAuthnAttestationTimeout checks the typed WebAuthn
// timeout before the pool opens. Zero keeps the library default; a positive
// value must be at least 1ms. Disabled WebAuthn ignores the value.
func TestBuildValidatesWebAuthnAttestationTimeout(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		timeout time.Duration
		enabled bool
		valid   bool
	}{
		{-time.Second, true, false},
		{500 * time.Microsecond, true, false},
		{0, true, true},
		{time.Millisecond, true, true},
		{7 * time.Second, true, true},
		{-time.Second, false, true},
	} {
		t.Run(fmt.Sprintf("%s enabled=%t", tc.timeout, tc.enabled), func(t *testing.T) {
			t.Parallel()

			cfg := Config{}
			cfg.WebAuthn = WebAuthnConfig{Enabled: tc.enabled, AttestationTimeout: tc.timeout}

			if tc.valid {
				if _, err := validateConfig(&cfg); err != nil {
					t.Fatalf("validateConfig() = %v; want no error", err)
				}

				return
			}

			deps := defaultBuildDependencies()
			deps.openPool = func(context.Context, PostgresConfig) (*pgxpool.Pool, error) {
				t.Fatal("opened a pool with an invalid WebAuthn timeout")

				return nil, nil //nolint:nilnil // Fatal above ends this test.
			}

			service, err := build(t.Context(), &cfg, slog.New(slog.DiscardHandler), deps)
			if service != nil || !errors.Is(err, errWebAuthnAttestationTimeout) ||
				!strings.Contains(err.Error(), tc.timeout.String()) {
				t.Fatalf("Build() = %v, %v; want the attestation timeout error", service, err)
			}
		})
	}
}

func TestBuildFailureClosesPool(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name   string
		status int
		modify func(*Config)
		cancel bool
		want   string
	}{
		{"migration", http.StatusOK, func(c *Config) { c.Postgres.MigrationsURL = "postgres://%" }, false, "failed to apply migrations"},
		{"Hasura", http.StatusInternalServerError, nil, false, "failed to apply hasura metadata"},
		{"encryption key", http.StatusOK, func(c *Config) { c.EncryptionKey = "wrong" }, false, "problem creating encrypter"},
		{"custom claims", http.StatusOK, func(c *Config) { c.JWT.CustomClaims = "{" }, false, "failed to unmarshal custom claims"},
		{"cancelled Build", http.StatusOK, nil, true, "before serving Auth"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cfg := testConfig(t, "/v1", tt.status)
			if tt.modify != nil {
				tt.modify(&cfg)
			}

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			deps, pools := observePool()
			if tt.cancel {
				deps.idTokens = func(context.Context, []string, []string) (*oidc.IDTokenValidatorProviders, error) {
					// The DB pool and migrations succeeded; cancellation must still prevent handoff.
					cancel()

					return &oidc.IDTokenValidatorProviders{}, nil
				}
			}

			service, err := build(ctx, &cfg, slog.New(slog.DiscardHandler), deps)
			if service != nil || err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Build() = %v, %v; want %q error", service, err, tt.want)
			}

			if tt.cancel && !errors.Is(err, context.Canceled) {
				t.Fatalf("Build() error = %v; want context.Canceled", err)
			}

			assertPoolClosed(t, waitFor(t, pools, "Build to open a connected pool"))
		})
	}
}

func TestRunRollbackClosesPool(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name     string
		occupied bool
	}{
		{"bind failure", true},
		{"later Build failure", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			deps, pools := observePool()
			cfg := testConfig(t, "", http.StatusOK)
			def := observedDefinition(&cfg, deps)
			opts := runnerOptions(slog.New(slog.DiscardHandler), time.Second)

			httpServer := &http.Server{Addr: "127.0.0.1:0"}

			definitions := []serve.Definition{def}
			if tt.occupied {
				var lc net.ListenConfig

				listener, err := lc.Listen(t.Context(), "tcp", httpServer.Addr)
				checkError(t, err)
				t.Cleanup(func() { checkError(t, listener.Close()) })

				httpServer.Addr = listener.Addr().String()
			} else {
				definitions = append(definitions, serve.Definition{
					Name:     "later",
					Patterns: []string{"/later"},
					Build:    func(context.Context, *slog.Logger) (*serve.Service, error) { return nil, errLaterBuild },
				})
			}

			err := serve.Run(t.Context(), httpServer, opts, definitions...)
			if tt.occupied {
				if !errors.Is(err, syscall.EADDRINUSE) {
					t.Fatalf("Run() error = %v; want bind failure", err)
				}
			} else if !errors.Is(err, errLaterBuild) {
				t.Fatalf("Run() error = %v; want the later Build failure", err)
			}

			assertPoolClosed(t, waitFor(t, pools, "Build to open a connected pool"))
		})
	}
}

func TestRunCleanShutdown(t *testing.T) {
	t.Parallel()

	held := startHeldRequest(t, waitLimit/2)
	held.run.cancel()

	select {
	case <-held.closed:
		t.Fatal("Auth closed while a request was held")
	default:
	}

	held.release()
	checkError(t, waitFor(t, held.request, "held request to complete"))
	checkError(t, held.run.result(t))
	waitFor(t, held.closed, "Auth Close to finish")
	assertPoolClosed(t, held.pool)
}

func TestRunShutdownDeadlineWithHeldConnection(t *testing.T) {
	t.Parallel()

	held := startHeldRequest(t, 100*time.Millisecond)
	held.run.cancel()

	err := held.run.result(t)
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "auth") {
		t.Fatalf("Run() error = %v; want a deadline error naming auth", err)
	}

	// The HTTP connection was interrupted, but the handler can still use Auth's pool.
	if err := waitFor(t, held.request, "client disconnect"); err == nil {
		t.Fatal("HTTP request completed while its handler was held")
	}

	checkError(t, held.pool.Ping(t.Context()))
	held.release()
	waitFor(t, held.closed, "Auth Close after the handler released its connection")
	assertPoolClosed(t, held.pool)
}

func TestCloseReleasesAll(t *testing.T) {
	t.Parallel()

	var calls []string

	closer := resources{
		stopBridge:    func() bool { calls = append(calls, "bridge"); return true },
		cancelRefresh: func() { calls = append(calls, "refresh") },
		closeMemcache: func() error { calls = append(calls, "memcache"); return errMemcacheClose },
		closePool:     func() { calls = append(calls, "pool") },
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	// A Memcached failure is reported, and the pool still closes after it.
	err := closer.close(ctx)
	if !errors.Is(err, errMemcacheClose) {
		t.Errorf("Close() = %v; want the Memcached error", err)
	}

	if !slices.Equal(calls, []string{"bridge", "refresh", "memcache", "pool"}) {
		t.Errorf("Close() calls = %v; want every release in order", calls)
	}
}

func TestKeyRefreshHandoff(t *testing.T) {
	t.Parallel()

	for _, duringBuild := range []bool{false, true} {
		name := "cancel after handoff"
		if duringBuild {
			name = "cancel during startup"
		}

		t.Run(name, func(t *testing.T) {
			t.Parallel()

			cfg := testConfig(t, "/v1", http.StatusOK)
			cfg.OAuth.Apple.Enabled = true
			cfg.OAuth.Apple.ClientID = "fixture.apple"
			cfg.OAuth.Apple.PrivateKey = applePrivateKey(t)

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			idTokens := make(chan context.Context, 1)
			appleOAuth := make(chan context.Context, 1)

			deps, pools := observePool()
			deps.idTokens = func(ctx context.Context, _, _ []string) (*oidc.IDTokenValidatorProviders, error) {
				idTokens <- ctx

				return &oidc.IDTokenValidatorProviders{}, nil
			}
			deps.appleOAuth = func(ctx context.Context, _, _, _ string, _ []string) (*providers.Provider, error) {
				appleOAuth <- ctx

				if duringBuild {
					cancel()
					waitFor(t, ctx.Done(), "startup to cancel the Apple key fetch")

					return nil, fmt.Errorf("Apple key fetch: %w", ctx.Err())
				}

				return &providers.Provider{}, nil
			}
			service, err := build(ctx, &cfg, slog.New(slog.DiscardHandler), deps)

			refreshCtx := waitFor(t, idTokens, "OIDC constructor")
			if waitFor(t, appleOAuth, "Apple OAuth constructor") != refreshCtx {
				t.Fatal("OIDC and Apple OAuth must share the key-refresh context")
			}

			if duringBuild {
				if service != nil || !errors.Is(err, context.Canceled) {
					t.Fatalf("Build() = %v, %v; want context.Canceled", service, err)
				}
			} else {
				checkError(t, err)
				// Cancellation inside the bubble starts any remaining AfterFunc
				// callbacks there. Wait for them before observing key refresh.
				synctest.Test(t, func(t *testing.T) {
					cancel()
					synctest.Wait()

					if err := refreshCtx.Err(); err != nil {
						t.Errorf("run context cancellation cancelled key refresh: %v", err)
					}
				})
				checkError(t, service.Close(ctx))
			}

			waitFor(t, refreshCtx.Done(), "key refresh cancellation")
			assertPoolClosed(t, waitFor(t, pools, "Build to open a connected pool"))
		})
	}
}

func applePrivateKey(t *testing.T) string {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	checkError(t, err)
	der, err := x509.MarshalECPrivateKey(key)
	checkError(t, err)

	return string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: der, Headers: nil}))
}

func observePool() (buildDependencies, <-chan *pgxpool.Pool) {
	deps := defaultBuildDependencies()
	opened := make(chan *pgxpool.Pool, 1)
	deps.openPool = func(ctx context.Context, cfg PostgresConfig) (*pgxpool.Pool, error) {
		pool, err := newPool(ctx, cfg)
		if err != nil {
			return nil, err
		}

		if err := pool.Ping(ctx); err != nil {
			pool.Close()

			return nil, fmt.Errorf("pinging test pool: %w", err)
		}

		opened <- pool

		return pool, nil
	}

	return deps, opened
}

func assertPoolClosed(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), waitLimit)
	defer cancel()

	conn, err := pool.Acquire(ctx)
	if conn != nil {
		conn.Release()
	}

	if !errors.Is(err, puddle.ErrClosedPool) {
		t.Errorf("acquiring from Auth's pool after cleanup: %v; want closed pool", err)
	}
}

func observedDefinition(cfg *Config, deps buildDependencies) serve.Definition {
	def := Definition(*cfg)
	def.Patterns = []string{"/"}
	def.Build = func(ctx context.Context, logger *slog.Logger) (*serve.Service, error) {
		return build(ctx, cfg, logger, deps)
	}

	return def
}

func runnerOptions(logger *slog.Logger, budget time.Duration) serve.Options {
	return serve.Options{Logger: logger, ShutdownTimeout: budget}
}

type runningService struct {
	base   string
	cancel func()
	done   <-chan struct{}
	err    *error
}

func (r runningService) result(t *testing.T) error {
	t.Helper()
	waitFor(t, r.done, "runner exit")

	return *r.err
}

func runService(t *testing.T, def serve.Definition, budget time.Duration) runningService {
	t.Helper()

	ctx, cancel := context.WithCancel(t.Context())
	logs := boundAddress{
		Handler: slog.DiscardHandler,
		addr:    make(chan string, 1),
	}
	done := make(chan struct{})

	var runErr error
	go func() {
		defer close(done)

		runErr = serve.Run(ctx, &http.Server{Addr: "127.0.0.1:0"},
			runnerOptions(slog.New(logs), budget), def)
	}()

	t.Cleanup(func() {
		cancel()
		waitFor(t, done, "runner cleanup")
	})

	select {
	case addr := <-logs.addr:
		return runningService{
			base:   "http://" + addr,
			cancel: cancel,
			done:   done,
			err:    &runErr,
		}
	case <-done:
		t.Fatalf("Auth exited before listening: %v", runErr)
	case <-time.After(waitLimit):
		t.Fatal("Auth did not start listening")
	}

	return runningService{}
}

type heldRequest struct {
	run     runningService
	pool    *pgxpool.Pool
	release func()
	closed  <-chan struct{}
	request <-chan error
}

func startHeldRequest(t *testing.T, budget time.Duration) heldRequest {
	t.Helper()

	cfg := testConfig(t, "/v1", http.StatusOK)
	deps, pools := observePool()
	def := observedDefinition(&cfg, deps)
	buildAuth := def.Build
	entered := make(chan error, 1)
	gate := make(chan struct{})
	handlerDone := make(chan struct{})
	closed := make(chan struct{})
	release := sync.OnceFunc(func() { close(gate) })

	var pool *pgxpool.Pool

	def.Build = func(ctx context.Context, logger *slog.Logger) (*serve.Service, error) {
		service, err := buildAuth(ctx, logger)
		if err != nil {
			return nil, err
		}

		pool = <-pools
		handler, closeAuth := service.Handler, service.Close
		service.Close = func(ctx context.Context) error {
			defer close(closed)

			select {
			case <-handlerDone:
			default:
				t.Error("Auth started closing before the held handler completed")
			}

			return closeAuth(ctx)
		}
		service.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer close(handlerDone)

			conn, err := pool.Acquire(r.Context())
			if err != nil {
				entered <- fmt.Errorf("acquiring held connection: %w", err)

				http.Error(w, "acquire failed", http.StatusInternalServerError)

				return
			}
			defer conn.Release()

			entered <- nil

			<-gate
			handler.ServeHTTP(w, r)
		})

		return service, nil
	}
	run := runService(t, def, budget)
	t.Cleanup(func() {
		release()
		run.cancel()
		waitFor(t, closed, "Auth Close during cleanup")
	})

	result := make(chan error, 1)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, run.base+"/v1/healthz", nil)
	checkError(t, err)

	go func() { result <- sendHeldRequest(req) }()

	checkError(t, waitFor(t, entered, "held request to enter handler"))

	return heldRequest{
		run:     run,
		pool:    pool,
		release: release,
		closed:  closed,
		request: result,
	}
}

func sendHeldRequest(req *http.Request) error {
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("sending held request: %w", err)
	}

	if err := resp.Body.Close(); err != nil {
		return fmt.Errorf("closing held response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%w: %d", errHeldStatus, resp.StatusCode)
	}

	return nil
}

func testDatabase(t *testing.T) string {
	t.Helper()

	dsn := os.Getenv("AUTH_MIGRATION_TEST_DSN")
	if dsn == "" {
		if os.Getenv("AUTH_MIGRATION_TEST_DATABASE_REQUIRED") == "1" {
			t.Fatal("AUTH_MIGRATION_TEST_DSN is required")
		}

		t.Skip("AUTH_MIGRATION_TEST_DSN is not set")
	}

	admin, err := pgx.Connect(t.Context(), dsn)
	checkError(t, err)
	t.Cleanup(func() {
		if err := admin.Close(context.WithoutCancel(t.Context())); err != nil {
			t.Errorf("closing PostgreSQL admin connection: %v", err)
		}
	})

	dbName := "auth_runner_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	quoted := pgx.Identifier{dbName}.Sanitize()
	_, err = admin.Exec(t.Context(), "CREATE DATABASE "+quoted)
	checkError(t, err)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), waitLimit)
		defer cancel()

		if _, err := admin.Exec(ctx, "DROP DATABASE "+quoted+" WITH (FORCE)"); err != nil {
			t.Errorf("dropping PostgreSQL test database: %v", err)
		}
	})

	database, err := url.Parse(dsn)
	checkError(t, err)

	database.Path = "/" + dbName
	database.RawPath = ""

	testDSN := database.String()
	conn, err := pgx.Connect(t.Context(), testDSN)

	checkError(t, err)
	defer func() { checkError(t, conn.Close(context.WithoutCancel(t.Context()))) }()

	// pgmigrate creates its tracking table before the first migration runs.
	_, err = conn.Exec(t.Context(), "CREATE SCHEMA auth")
	checkError(t, err)

	return testDSN
}

func testConfig(t *testing.T, prefix string, hasuraStatus int) Config {
	t.Helper()

	dsn := testDatabase(t)
	hasura := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/metadata" {
			t.Errorf("Hasura request = %s %s; want POST /v1/metadata", r.Method, r.URL.Path)
		}

		w.WriteHeader(hasuraStatus)

		if _, err := io.WriteString(w, "{}"); err != nil {
			t.Errorf("writing Hasura response: %v", err)
		}
	}))
	t.Cleanup(hasura.Close)

	cfg := Config{}
	cfg.Version = "runner-fixture"
	cfg.APIPrefix = prefix
	cfg.EncryptionKey = strings.Repeat("ab", 32)
	cfg.Postgres.URL = dsn
	cfg.Hasura.GraphQLURL = hasura.URL + "/v1/graphql"
	cfg.Hasura.JWTSecret = fmt.Sprintf(`{"type":"HS256","key":%q}`, strings.Repeat("fixture-", 4))
	cfg.ServerURL = "http://auth.example.test"
	cfg.ClientURL = "http://client.example.test"
	cfg.Users.DefaultAllowedRoles = []string{"me"}
	cfg.Users.DefaultRole = "user"
	cfg.Users.DefaultLocale = "en"
	cfg.Users.AllowedLocales = []string{"en"}
	cfg.SMTP.AuthMethod = "PLAIN"
	cfg.SMTP.TemplatesPath = "../../email-templates"
	cfg.TOTP.Issuer = "auth"

	return cfg
}

func checkError(t *testing.T, err error) {
	t.Helper()

	if err != nil {
		t.Fatal(err)
	}
}

// boundAddress observes the listener address without probing a known port.
type boundAddress struct {
	slog.Handler

	addr chan string
}

func (boundAddress) Enabled(context.Context, slog.Level) bool { return true }

func (h boundAddress) Handle(ctx context.Context, record slog.Record) error {
	if record.Message == "starting server" {
		record.Attrs(func(attr slog.Attr) bool {
			if attr.Key == "address" {
				h.addr <- attr.Value.String()

				return false
			}

			return true
		})
	}

	return h.Handler.Handle(ctx, record) //nolint:wrapcheck // Delegates to the discard handler.
}

func waitFor[T any](t *testing.T, ch <-chan T, event string) T {
	t.Helper()

	select {
	case result := <-ch:
		return result
	case <-time.After(waitLimit):
		t.Fatalf("timed out waiting for %s", event)

		var zero T

		return zero
	}
}

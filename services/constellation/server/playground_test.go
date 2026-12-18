package server_test

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nhost/nhost/internal/lib/serve"
	"github.com/nhost/nhost/services/constellation/server"
)

const playgroundAdminSecret = "playground-test-admin-secret"

var playgroundEndpointPattern = regexp.MustCompile(
	`const url = location\.protocol \+ '//' \+ location\.host \+ (.+);`,
)

func TestPlaygroundRenderedEndpoint(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name, basePath string
		omitBasePath   func(*http.Request) bool
		want           string
	}{
		{"standalone", "", nil, "/v1/graphql"},
		{"mounted", "/graphql", nil, "/graphql/v1/graphql"},
		{"public", "/graphql", func(*http.Request) bool { return true }, "/v1/graphql"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cfg := server.Config{
				BasePath:                     tt.basePath,
				PlaygroundOmitBasePath:       tt.omitBasePath,
				MetadataPath:                 sqliteMetadata(t),
				AdminSecret:                  playgroundAdminSecret,
				JWTSecret:                    `{"type":"HS256","key":"test-jwt-secret-32-bytes-long-1234"}`,
				GraphQLRequestBodyLimitBytes: 1024,
				EnablePlayground:             true,
			}
			checkPlaygroundEndpoint(t, cfg, tt.want)
		})
	}
}

func checkPlaygroundEndpoint(t *testing.T, cfg server.Config, want string) {
	t.Helper()

	run := func(ctx context.Context, logger *slog.Logger) error {
		return runStandaloneTestServer(
			ctx,
			logger,
			&http.Server{},
			server.Definition(cfg),
		)
	}
	addr, _ := runTestListener(t, run)
	origin := "http://" + addr
	client := &http.Client{
		Timeout:       3 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	t.Cleanup(client.CloseIdleConnections)

	status, page := playgroundRequest(t, client, http.MethodGet, origin+cfg.BasePath+"/", "")
	if status != http.StatusOK {
		t.Fatalf("GET playground = %d; want 200 without redirect", status)
	}

	match := playgroundEndpointPattern.FindSubmatch(page)
	if match == nil {
		t.Fatal("playground did not render a same-origin endpoint")
	}

	var endpoint string
	if err := json.Unmarshal(match[1], &endpoint); err != nil {
		t.Fatalf("decoding playground endpoint: %v", err)
	}

	if endpoint != want {
		t.Fatalf("rendered endpoint = %q; want %q", endpoint, want)
	}

	// A proxy restores the mount before forwarding the browser's request.
	if cfg.PlaygroundOmitBasePath != nil {
		endpoint = cfg.BasePath + endpoint
	}

	status, body := playgroundRequest(
		t, client, http.MethodPost, origin+endpoint, `{"query":"{ __typename }"}`,
	)
	if status != http.StatusOK ||
		strings.TrimSpace(string(body)) != `{"data":{"__typename":"query_root"}}` {
		t.Fatalf(
			"POST to rendered endpoint %q = %d %s; want 200 and GraphQL data",
			endpoint,
			status,
			body,
		)
	}
}

func runStandaloneTestServer(
	ctx context.Context,
	logger *slog.Logger,
	httpServer *http.Server,
	def serve.Definition,
) error {
	httpServer.Addr = "127.0.0.1:0"
	def.Patterns = []string{"/"}

	if err := serve.Run(
		ctx,
		httpServer,
		serve.Options{Logger: logger, ShutdownTimeout: 2 * time.Second},
		def,
	); err != nil {
		return fmt.Errorf("running standalone test server: %w", err)
	}

	return nil
}

func runTestListener(t *testing.T, run func(context.Context, *slog.Logger) error) (string, func()) {
	t.Helper()

	ctx, cancel := context.WithCancel(t.Context())
	addr := make(chan string, 1)
	logger := slog.New(testListenerLog{Handler: slog.DiscardHandler, addr: addr})
	done := make(chan struct{})

	var runErr error

	go func() {
		defer close(done)

		runErr = run(ctx, logger)
	}()

	stop := sync.OnceFunc(func() {
		cancel()

		select {
		case <-done:
			if runErr != nil {
				t.Error(runErr)
			}
		case <-time.After(listenerTestMax):
			t.Error("runner did not stop")
		}
	})
	t.Cleanup(stop)

	select {
	case address := <-addr:
		return address, stop
	case <-done:
		t.Fatalf("runner returned before serving: %v", runErr)
	case <-time.After(listenerTestMax):
		t.Fatal("runner did not start")
	}

	return "", stop
}

type testListenerLog struct {
	slog.Handler

	addr chan<- string
}

func (testListenerLog) Enabled(context.Context, slog.Level) bool { return true }

func (log testListenerLog) Handle(_ context.Context, record slog.Record) error {
	if record.Message == "starting server" {
		record.Attrs(func(attr slog.Attr) bool {
			if attr.Key == "address" {
				log.addr <- attr.Value.String()

				return false
			}

			return true
		})
	}

	return nil
}

func playgroundRequest(
	t *testing.T, client *http.Client, method, target, payload string,
) (int, []byte) {
	t.Helper()

	req, err := http.NewRequestWithContext(t.Context(), method, target, strings.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}

	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Hasura-Admin-Secret", playgroundAdminSecret)
	}

	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			t.Error(err)
		}
	}()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}

	return resp.StatusCode, body
}

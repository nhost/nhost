package server_test

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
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
		name, mount, path, endpoint string
	}{
		{"standalone", "", "/", "/v1/graphql"},
		{"mount", "/graphql", "/graphql", "/graphql/v1/graphql"},
		{"mount with trailing slash", "/graphql", "/graphql/", "/graphql/v1/graphql"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			def := server.Definition(server.Config{
				MetadataPath:                 sqliteMetadata(t),
				AdminSecret:                  playgroundAdminSecret,
				JWTSecret:                    `{"type":"HS256","key":"test-jwt-secret-32-bytes-long-1234"}`,
				GraphQLRequestBodyLimitBytes: 1024,
				EnablePlayground:             true,
			})
			if tt.mount != "" {
				def = serve.Mount(tt.mount, def)
			}

			origin := runPlaygroundServer(t, def)
			client := &http.Client{
				Timeout:       3 * time.Second,
				CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
			}
			t.Cleanup(client.CloseIdleConnections)

			status, page := playgroundRequest(t, client, http.MethodGet, origin+tt.path, "")
			// Both spellings of the mount serve the page directly; do not hide redirects.
			if status != http.StatusOK {
				t.Fatalf("GET %s = %d; want 200 without redirect", tt.path, status)
			}

			match := playgroundEndpointPattern.FindSubmatch(page)
			if match == nil {
				t.Fatal("playground did not render a same-origin endpoint")
			}

			var endpoint string
			if err := json.Unmarshal(match[1], &endpoint); err != nil {
				t.Fatalf("decoding playground endpoint: %v", err)
			}

			if endpoint != tt.endpoint {
				t.Errorf("rendered endpoint = %q; want %q", endpoint, tt.endpoint)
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
		})
	}
}

func runPlaygroundServer(t *testing.T, def serve.Definition) string {
	t.Helper()

	ctx, cancel := context.WithCancel(t.Context())
	address := make(chan string, 1)
	stopped := make(chan error, 1)
	logger := slog.New(slog.NewTextHandler(new(bytes.Buffer), &slog.HandlerOptions{
		ReplaceAttr: func(_ []string, attr slog.Attr) slog.Attr {
			if attr.Key == "address" {
				select {
				case address <- attr.Value.String():
				default:
				}
			}

			return attr
		},
	}))

	go func() {
		stopped <- serve.Run(ctx, serve.Options{
			Logger: logger, Addr: "127.0.0.1:0", ShutdownTimeout: time.Second,
		}, def)

		close(stopped)
	}()

	t.Cleanup(func() {
		cancel()

		select {
		case err := <-stopped:
			if err != nil {
				t.Errorf("serve.Run: %v", err)
			}
		case <-time.After(3 * time.Second):
			t.Error("serve.Run did not stop")
		}
	})

	// The runner logs the actual ephemeral address after binding the listener.
	select {
	case addr := <-address:
		return "http://" + addr
	case err := <-stopped:
		t.Fatalf("serve.Run exited before listening: %v", err)
	case <-time.After(3 * time.Second):
		t.Fatal("serve.Run did not start listening")
	}

	return ""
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

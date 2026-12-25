package server

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/nhost/nhost/services/constellation/internal/hasuraproxy"
)

// supportedServeRoutes is the canonical list of (method, path) pairs the
// constellation gin router serves natively. Anything not in this list is
// expected to fall through to the Hasura proxy fallback.
func supportedServeRoutes() []struct{ Method, Path string } {
	return []struct{ Method, Path string }{
		{http.MethodGet, "/healthz"},
		{http.MethodHead, "/healthz"},
		{http.MethodGet, "/v1/version"},
		{http.MethodPost, "/v1/metadata"},
		{http.MethodPost, "/v1/graphql"},
		{http.MethodGet, "/v1/graphql"},
		{http.MethodPost, "/v1"},
		{http.MethodGet, "/v1"},
	}
}

// Subtests are run sequentially on purpose: they share a single upstream
// httptest.Server and inspect a closure-captured proxyCalled flag. Making
// the subtests parallel would race on that flag and tear the server down
// underneath them via the deferred Close.
//
//nolint:paralleltest
func TestServeRouter_SupportedRoutesDoNotHitProxy(t *testing.T) {
	var proxyCalled atomic.Bool

	upstream := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, _ *http.Request) {
			proxyCalled.Store(true)

			w.WriteHeader(http.StatusOK)
		},
	))
	defer upstream.Close()

	proxy, err := hasuraproxy.New(upstream.URL, "", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("hasuraproxy.New: %v", err)
	}

	router := buildRealServeRouter(t, proxy)

	front := httptest.NewServer(router)
	defer front.Close()

	for _, tc := range supportedServeRoutes() {
		t.Run(tc.Method+" "+tc.Path, func(t *testing.T) {
			proxyCalled.Store(false)

			req, err := http.NewRequestWithContext(
				t.Context(), tc.Method, front.URL+tc.Path,
				strings.NewReader(`{}`),
			)
			if err != nil {
				t.Fatalf("building request: %v", err)
			}

			req.Header.Set("Content-Type", "application/json")

			resp, err := front.Client().Do(req)
			if err != nil {
				t.Fatalf("request: %v", err)
			}

			if err := resp.Body.Close(); err != nil {
				t.Errorf("closing response: %v", err)
			}

			if proxyCalled.Load() {
				t.Errorf("proxy was called for supported route %s %s", tc.Method, tc.Path)
			}
		})
	}
}

type proxyRequest struct {
	method, path string
	host         string
	body         string
	header       string
}

// Subtests are sequential for the same reason as
// TestServeRouter_SupportedRoutesDoNotHitProxy: they share one upstream
// server, and the deferred Close would otherwise race parallel subtests.
//
//nolint:paralleltest
func TestServeRouter_UnsupportedRoutesProxiedToHasura(t *testing.T) {
	hits := make(chan proxyRequest, 16)

	upstream := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Errorf("reading upstream request: %v", err)
			}

			hits <- proxyRequest{
				method: r.Method,
				path:   r.URL.Path,
				host:   r.Host,
				body:   string(body),
				header: r.Header.Get("X-Hasura-Admin-Secret"),
			}

			w.WriteHeader(http.StatusOK)
		},
	))
	defer upstream.Close()

	proxy, err := hasuraproxy.New(upstream.URL, "", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("hasuraproxy.New: %v", err)
	}

	upstreamHost := strings.TrimPrefix(upstream.URL, "http://")
	router := buildRealServeRouter(t, proxy)

	front := httptest.NewServer(router)
	defer front.Close()

	unsupported := []struct {
		method, path, body string
	}{
		{http.MethodPost, "/v2/query", `{"type":"run_sql"}`},
		{http.MethodGet, "/apis/migrate", ""},
		{http.MethodPost, "/apis/migrate", `{"name":"init"}`},
		{http.MethodGet, "/apis/migrate/settings", ""},
		{http.MethodPost, "/apis/migrate/squash/create", `{}`},
		{http.MethodPost, "/apis/migrate/squash/delete", `{}`},
		{http.MethodPost, "/apis/metadata", `{"type":"export"}`},
		{http.MethodGet, "/totally/unknown", ""},
		{http.MethodDelete, "/v1/something-new", ""},
	}

	for _, tc := range unsupported {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			req, err := http.NewRequestWithContext(
				t.Context(), tc.method, front.URL+tc.path,
				strings.NewReader(tc.body),
			)
			if err != nil {
				t.Fatalf("building request: %v", err)
			}

			req.Header.Set("X-Hasura-Admin-Secret", "the-secret")

			resp, err := front.Client().Do(req)
			if err != nil {
				t.Fatalf("request: %v", err)
			}

			if err := resp.Body.Close(); err != nil {
				t.Errorf("closing response: %v", err)
			}

			select {
			case got := <-hits:
				want := proxyRequest{
					method: tc.method,
					path:   tc.path,
					host:   upstreamHost,
					body:   tc.body,
					header: "the-secret",
				}
				if got != want {
					t.Errorf("forwarded request = %+v; want %+v", got, want)
				}
			default:
				t.Errorf("upstream not called for %s %s", tc.method, tc.path)
			}
		})
	}
}

func TestServeRouter_NoProxyConfigured_UnsupportedReturns404(t *testing.T) {
	t.Parallel()

	router := buildRealServeRouter(t, nil)

	front := httptest.NewServer(router)
	t.Cleanup(front.Close)

	req, err := http.NewRequestWithContext(
		t.Context(), http.MethodGet, front.URL+"/totally/unknown", nil,
	)
	if err != nil {
		t.Fatalf("building request: %v", err)
	}

	resp, err := front.Client().Do(req)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("status = %d; want %d", resp.StatusCode, http.StatusNotFound)
	}
}

// TestServeRouter_RoutesListed checks that routing cases cover every production
// route registered with the playground disabled.
func TestServeRouter_RoutesListed(t *testing.T) {
	t.Parallel()

	router := buildRealServeRouter(t, nil)

	declared := make(map[string]bool)
	for _, r := range supportedServeRoutes() {
		declared[r.Method+" "+r.Path] = true
	}

	for _, route := range router.Routes() {
		key := route.Method + " " + route.Path
		if !declared[key] {
			t.Errorf("router has route %s but supportedServeRoutes does not list it; "+
				"add it there so the routing tests cover it", key)
		}
	}
}

func TestDefinition_ProxyAndRequestLimits(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct{ name, base string }{
		{"root", ""},
		{"service path", "/graphql"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			testProxyAndRequestLimits(t, tt.base)
		})
	}
}

func testProxyAndRequestLimits(t *testing.T, basePath string) {
	t.Helper()

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Only echo complete bodies. The capped fallback may abort the upstream read.
		body, err := io.ReadAll(r.Body)
		if err != nil {
			return
		}

		if r.URL.Path != "/v1/metadata" && r.URL.Path != "/v2/query" {
			t.Errorf("unexpected Hasura path %q", r.URL.Path)
		}

		w.WriteHeader(http.StatusAccepted)

		if _, err := w.Write(body); err != nil {
			t.Errorf("echoing upstream request body: %v", err)
		}
	}))
	t.Cleanup(upstream.Close)
	cfg := testConfig(t)
	cfg.BasePath = basePath
	cfg.AdminSecret = routerTestAdminSecret
	cfg.HasuraUpstreamURL = upstream.URL
	cfg.GraphQLRequestBodyLimitBytes = 64
	logger := slog.New(slog.DiscardHandler)

	const capBytes = 64

	handlers := make(map[int64]http.Handler)
	for _, limit := range []int64{capBytes, 0} {
		cfg.HasuraProxyRequestBodyLimitBytes = limit

		service, err := Definition(cfg).Build(t.Context(), logger)
		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			if err := service.Close(t.Context()); err != nil {
				t.Error(err)
			}
		})

		handlers[limit] = service.Handler
	}

	const metadata = `{"type":"run_sql","args":{}}`

	large := metadata + strings.Repeat(" ", capBytes)
	for _, tc := range []struct {
		name, path, body, secret string
		proxyCap                 int64
		status                   int
	}{
		{"native metadata fallback", "/v1/metadata", metadata, cfg.AdminSecret, capBytes, http.StatusAccepted},
		{"NoRoute fallback", "/v2/query", `{}`, "", capBytes, http.StatusAccepted},
		{"metadata gates before cap", "/v1/metadata", large, "", capBytes, http.StatusUnauthorized},
		{"metadata cap", "/v1/metadata", large, cfg.AdminSecret, capBytes, http.StatusRequestEntityTooLarge},
		{"NoRoute cap", "/v2/query", large, "", capBytes, http.StatusRequestEntityTooLarge},
		{"GraphQL cap", "/v1/graphql", large, cfg.AdminSecret, capBytes, http.StatusRequestEntityTooLarge},
		{"metadata without proxy cap", "/v1/metadata", large, cfg.AdminSecret, 0, http.StatusAccepted},
		{"NoRoute without proxy cap", "/v2/query", large, "", 0, http.StatusAccepted},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			req := httptest.NewRequestWithContext(
				t.Context(),
				http.MethodPost,
				basePath+tc.path,
				strings.NewReader(tc.body),
			)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-Hasura-Admin-Secret", tc.secret)

			rec := httptest.NewRecorder()
			handlers[tc.proxyCap].ServeHTTP(rec, req)

			if rec.Code != tc.status {
				t.Fatalf("status = %d %s; want %d", rec.Code, rec.Body.String(), tc.status)
			}

			if tc.status == http.StatusAccepted && rec.Body.String() != tc.body {
				t.Errorf(
					"upstream echoed %q; want the full request body %q",
					rec.Body.String(),
					tc.body,
				)
			}
		})
	}
}

package server_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nhost/nhost/internal/lib/serve"
	"github.com/nhost/nhost/services/storage/api"
	"github.com/nhost/nhost/services/storage/controller"
	"github.com/nhost/nhost/services/storage/server"
)

const waitLimit = 5 * time.Second

func testConfig(hasuraURL, prefix string) server.Config {
	return server.Config{
		PublicURL:               "http://storage.example.test",
		APIRootPrefix:           prefix,
		HasuraEndpoint:          hasuraURL,
		S3Endpoint:              "http://s3.example.test",
		S3Region:                "test-region",
		S3AccessKey:             "test-key",
		S3SecretKey:             "test-secret",
		S3Bucket:                "test-bucket",
		CORSAllowOrigins:        []string{"http://client.example.test"},
		CORSAllowCredentials:    true,
		ImageTransformerWorkers: 1,
	}
}

// cleanupStub is a Hasura stub that holds the cleanup worker's first sweep
// until the request is cancelled.
type cleanupStub struct {
	url       string
	sweep     chan struct{}
	cancelled chan struct{}
}

func newCleanupStub(ctx context.Context, t *testing.T) *cleanupStub {
	t.Helper()

	stub := &cleanupStub{sweep: make(chan struct{}, 1), cancelled: make(chan struct{}, 1)}
	hasura := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assertCleanupRequest(t, r)

		stub.sweep <- struct{}{}

		select {
		case <-r.Context().Done():
			stub.cancelled <- struct{}{}
		case <-ctx.Done():
			// The test timeout must not leave the stub blocked in Close.
			w.WriteHeader(http.StatusGatewayTimeout)
		}
	}))
	t.Cleanup(hasura.Close)
	stub.url = hasura.URL

	return stub
}

func buildService(t *testing.T, cfg server.Config) *serve.Service {
	t.Helper()

	def := server.Definition(cfg)
	if def.Name != "storage" {
		t.Fatalf("unexpected Storage definition name: %q", def.Name)
	}

	service, err := def.Build(t.Context(), slog.New(slog.DiscardHandler))
	checkError(t, err)

	// Callers that serve register the HTTP server's cleanup after this one,
	// so it stops first. The test context is already cancelled when cleanup runs.
	if service.Close != nil {
		t.Cleanup(func() {
			ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), waitLimit)
			defer cancel()

			checkError(t, service.Close(ctx))
		})
	}

	return service
}

// TestDefinitionRoutes checks the paths served over plain HTTP, as in
// deployments behind ingress.
func TestDefinitionRoutes(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		prefix string
		served string
	}{
		{"/v1", "/v1"},
		{"", ""},
		{"/", ""},
		// A Gin path parameter; the base serves it, so it must keep working.
		{"/v1:beta", "/v1:beta"},
		// /v1/version already returned 200 on main with the trailing slash.
		{"/v1/", "/v1"},
		// Gin cleaned these prefixes on main, but the OpenAPI matcher still
		// used the raw prefixes and returned 400 for their API requests.
		{"/old:/../v1", "/v1"},
		{"/a:/..", ""},
	} {
		t.Run("prefix "+tc.prefix, func(t *testing.T) {
			t.Parallel()

			service := buildService(t, testConfig("http://hasura.example.test", tc.prefix))

			srv := httptest.NewServer(service.Handler)
			t.Cleanup(srv.Close)

			checkRoutes(t.Context(), t, srv.Client(), srv.URL, tc.served)
		})
	}
}

// TestDefinitionCanonicalTLSHost protects the production request shape, not
// which OpenAPI server entry matched. The shared oapi matcher test checks that
// the schema's own server still matches under a different local prefix.
func TestDefinitionCanonicalTLSHost(t *testing.T) {
	t.Parallel()

	for _, prefix := range []string{"/v1", "/old:/../v1"} {
		t.Run(prefix, func(t *testing.T) {
			t.Parallel()

			service := buildService(t, testConfig("http://hasura.example.test", prefix))
			srv := httptest.NewTLSServer(service.Handler)
			t.Cleanup(srv.Close)

			for _, path := range []string{"/v1/version", "/healthz"} {
				req, err := http.NewRequestWithContext(
					t.Context(),
					http.MethodGet,
					srv.URL+path,
					nil,
				)
				checkError(t, err)

				req.Host = "subdomain.storage.eu-central-1.nhost.run"
				doRoute(t, srv.Client(), req)
			}
		})
	}
}

// TestDefinitionPresignedURL checks that the URL embeds the same canonical
// prefix as the route that issued it.
func TestDefinitionPresignedURL(t *testing.T) {
	t.Parallel()

	const fileID = "55af1e60-0f28-454e-885e-ea6aab2bb288"

	for _, tc := range []struct {
		prefix string
		served string
	}{
		{"/", ""},
		{"/v1/", "/v1"},
		{"/v1", "/v1"},
	} {
		t.Run("prefix "+tc.prefix, func(t *testing.T) {
			t.Parallel()

			hasura := newPresignedURLHasura(t, fileID)
			cfg := testConfig(hasura.URL, tc.prefix)
			service := buildService(t, cfg)
			srv := httptest.NewServer(service.Handler)
			t.Cleanup(srv.Close)

			path := tc.served + "/files/" + fileID + "/presignedurl"
			body, _ := requestRoute(t.Context(), t, srv.Client(), srv.URL+path)

			var payload api.PresignedURLResponse
			checkError(t, json.Unmarshal(body, &payload))

			base, query, _ := strings.Cut(payload.Url, "?")

			want := cfg.PublicURL + path + "/contents"
			if base != want || strings.Contains(strings.TrimPrefix(base, "http://"), "//") {
				t.Errorf("presigned URL base = %q; want %q without double slashes", base, want)
			}

			params, err := url.ParseQuery(query)
			checkError(t, err)

			if params.Get("X-Amz-Signature") == "" {
				t.Error("presigned URL is missing its S3 signature")
			}
		})
	}
}

func TestDefinitionLegacyPresignedDownload(t *testing.T) {
	t.Parallel()

	const (
		fileID   = "55af1e60-0f28-454e-885e-ea6aab2bb288"
		contents = "bytes from the signed object"
	)

	hasura := newPresignedURLHasura(t, fileID)
	cfg := testConfig(hasura.URL, "/v1/")

	var signedQuery atomic.Pointer[string]

	cfg.S3Endpoint = newSignedObjectS3(t, "/"+cfg.S3Bucket+"/"+fileID, contents, &signedQuery)

	// Each request gets its own Storage handler. Storage hands Gin's pooled
	// context to its outbound Hasura and S3 requests, and their transport
	// goroutines can read it after the handler returns, while Gin reuses it for
	// the next request on the same engine. That race exists on main and needs a
	// separate Storage fix; a fresh handler per request keeps this compatibility
	// check deterministic under -race without relying on timing.
	issuer := buildService(t, cfg)

	const route = "/v1/files/" + fileID + "/presignedurl"

	issued := httptest.NewRecorder()
	issuer.Handler.ServeHTTP(
		issued,
		httptest.NewRequestWithContext(t.Context(), http.MethodGet, route, nil),
	)

	if issued.Code != http.StatusOK {
		t.Fatalf("issuing a URL: got status %d, want 200", issued.Code)
	}

	var payload api.PresignedURLResponse
	checkError(t, json.Unmarshal(issued.Body.Bytes(), &payload))
	signedURL, err := url.Parse(payload.Url)
	checkError(t, err)

	if signedURL.Path != route+"/contents" {
		t.Fatal("the service should still issue the canonical /contents path")
	}

	query := signedURL.Query()
	signedQuery.Store(new(query.Encode()))
	query.Set("X-Amz-Signature", strings.Repeat("0", 64))

	for _, tc := range []struct {
		name   string
		path   string
		query  string
		status int
	}{
		{"canonical", route + "/contents", signedURL.RawQuery, http.StatusOK},
		{"legacy", route + "/content", signedURL.RawQuery, http.StatusOK},
		{"legacy tampered", route + "/content", query.Encode(), http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			service := buildService(t, cfg)
			response := httptest.NewRecorder()
			request := httptest.NewRequestWithContext(
				t.Context(),
				http.MethodGet,
				tc.path+"?"+tc.query,
				nil,
			)
			service.Handler.ServeHTTP(response, request)

			if response.Code != tc.status {
				t.Fatalf("got status %d, want %d", response.Code, tc.status)
			}

			if tc.status == http.StatusOK && response.Body.String() != contents {
				t.Fatal("response did not contain the original object bytes")
			}
		})
	}
}

// newSignedObjectS3 starts an S3 stub that verifies presigned downloads: it
// serves contents only for objectPath with the query stored in signedQuery.
func newSignedObjectS3(
	t *testing.T, objectPath, contents string, signedQuery *atomic.Pointer[string],
) string {
	t.Helper()

	s3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		want := signedQuery.Load()
		if r.Method != http.MethodGet || r.URL.Path != objectPath ||
			want == nil || r.URL.Query().Encode() != *want {
			w.WriteHeader(http.StatusForbidden)

			_, err := io.WriteString(w, "<Error><Code>SignatureDoesNotMatch</Code>"+
				"<Message>Signature does not match</Message></Error>")
			if err != nil {
				t.Errorf("writing S3 rejection: %v", err)
			}

			return
		}

		w.Header().Set("Content-Type", "application/octet-stream")

		if _, err := io.WriteString(w, contents); err != nil {
			t.Errorf("writing S3 object: %v", err)
		}
	}))
	t.Cleanup(s3.Close)

	return s3.URL
}

// TestDefinitionBasePath serves Storage under the engine's service path through
// the shared runner, with the engine's ServeMux patterns. Routes live under the
// base path, while issued links keep the public path that the ingress prefixes.
func TestDefinitionBasePath(t *testing.T) {
	t.Parallel()

	const (
		fileID   = "55af1e60-0f28-454e-885e-ea6aab2bb288"
		contents = "bytes from the signed object"
		basePath = "/storage"
	)

	ctx, cancel := context.WithTimeout(t.Context(), waitLimit)
	defer cancel()

	cfg := testConfig(newPresignedURLHasura(t, fileID).URL, "/v1/")
	cfg.BasePath = basePath

	var signedQuery atomic.Pointer[string]

	cfg.S3Endpoint = newSignedObjectS3(t, "/"+cfg.S3Bucket+"/"+fileID, contents, &signedQuery)

	def := server.Definition(cfg)
	def.Patterns = []string{basePath, basePath + "/"}
	base, stop := runService(ctx, t, def)

	client := &http.Client{
		Transport:     &http.Transport{},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}

	checkRoutes(ctx, t, client, base+basePath, "/v1")

	// The ServeMux routes nothing outside the service path to Storage.
	if status := routeStatus(ctx, t, client, base+"/v1/version"); status != http.StatusNotFound {
		t.Errorf("/v1/version outside the base path: got status %d, want 404", status)
	}

	const public = "/v1/files/" + fileID + "/presignedurl"

	issued, _ := requestRoute(ctx, t, client, base+basePath+public)

	var payload api.PresignedURLResponse
	checkError(t, json.Unmarshal(issued, &payload))
	signedURL, err := url.Parse(payload.Url)
	checkError(t, err)

	if got := signedURL.Scheme + "://" + signedURL.Host + signedURL.Path; got !=
		cfg.PublicURL+public+"/contents" {
		t.Fatalf("issued URL %q; want the public path %q", got, cfg.PublicURL+public+"/contents")
	}

	query := signedURL.Query()
	signedQuery.Store(new(query.Encode()))
	query.Set("X-Amz-Signature", strings.Repeat("0", 64))

	// The ingress prepends the base path to the public link. The downloads run
	// one at a time on purpose: they share one handler and S3 stub.
	for _, tc := range []struct {
		name   string
		path   string
		query  string
		status int
	}{
		{"canonical", basePath + signedURL.Path, signedURL.RawQuery, http.StatusOK},
		{"legacy", basePath + public + "/content", signedURL.RawQuery, http.StatusOK},
		{"tampered", basePath + signedURL.Path, query.Encode(), http.StatusForbidden},
	} {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+tc.path+"?"+tc.query, nil)
		checkError(t, err)

		if tc.status != http.StatusOK {
			if status := doStatus(t, client, req); status != tc.status {
				t.Errorf("%s download: got status %d, want %d", tc.name, status, tc.status)
			}

			continue
		}

		if body, _ := doRoute(t, client, req); string(body) != contents {
			t.Errorf("%s download did not return the original object bytes", tc.name)
		}
	}

	client.CloseIdleConnections()
	stop()
}

// A base path needs an absolute API prefix to join; standalone keeps its own
// checks for the same value.
func TestDefinitionBasePathRejectsRelativePrefix(t *testing.T) {
	t.Parallel()

	cfg := testConfig("http://hasura.example.test", "v1")
	cfg.BasePath = "/storage"

	built, err := server.Definition(cfg).Build(t.Context(), slog.New(slog.DiscardHandler))
	if built != nil || err == nil ||
		!strings.Contains(err.Error(), "nonempty prefix must start with a slash") {
		t.Fatalf("Build() = %v, %v; want the relative prefix error", built, err)
	}
}

func routeStatus(ctx context.Context, t *testing.T, client *http.Client, url string) int {
	t.Helper()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	checkError(t, err)

	return doStatus(t, client, req)
}

func doStatus(t *testing.T, client *http.Client, req *http.Request) int {
	t.Helper()

	resp, err := client.Do(req)
	checkError(t, err)

	_, err = io.Copy(io.Discard, resp.Body)
	checkError(t, errors.Join(err, resp.Body.Close()))

	return resp.StatusCode
}

func newPresignedURLHasura(t *testing.T, fileID string) *httptest.Server {
	t.Helper()

	hasura := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			OperationName string            `json:"operationName"`
			Variables     map[string]string `json:"variables"`
		}

		if r.Method != http.MethodPost || r.URL.Path != "/graphql" {
			http.Error(w, "expected POST /graphql", http.StatusBadRequest)

			return
		}

		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)

			return
		}

		const bucketID = "test-bucket"

		var data string

		switch {
		case request.OperationName == "GetFile" && request.Variables["id"] == fileID:
			data = fmt.Sprintf(`{"file":{"id":%q,"bucketId":%q,"isUploaded":true,
				"createdAt":"2025-01-01T00:00:00Z","updatedAt":"2025-01-01T00:00:00Z"}}`, fileID, bucketID)
		case request.OperationName == "GetBucket" && request.Variables["id"] == bucketID:
			data = fmt.Sprintf(`{"bucket":{"id":%q,"presignedUrlsEnabled":true,
				"downloadExpiration":30,"cacheControl":"max-age=0"}}`, bucketID)
		default:
			http.Error(w, "unexpected Hasura operation or ID", http.StatusBadRequest)

			return
		}

		w.Header().Set("Content-Type", "application/json")

		if _, err := fmt.Fprintf(w, `{"data":%s}`, data); err != nil {
			t.Errorf("writing Hasura response: %v", err)
		}
	}))
	t.Cleanup(hasura.Close)

	return hasura
}

// TestDefinitionCleanupWorker runs the real cleanup worker against a Hasura
// stub and checks that cancelling its context stops it.
func TestDefinitionCleanupWorker(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(t.Context(), waitLimit)
	defer cancel()

	stub := newCleanupStub(ctx, t)
	service := buildService(t, testConfig(stub.url, "/v1"))

	workerCtx, stop := context.WithCancel(ctx)

	done := make(chan error, 1)
	go func() { done <- service.Background(workerCtx) }()

	waitFor(t, stub.sweep, "initial cleanup sweep")
	stop()
	waitFor(t, stub.cancelled, "cleanup request cancellation")

	select {
	case err := <-done:
		checkError(t, err)
	case <-time.After(waitLimit):
		t.Fatal("cleanup worker did not return after cancellation")
	}
}

// TestDefinitionNative runs the real Storage definition through the native runner.
func TestDefinitionNative(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(t.Context(), waitLimit)
	defer cancel()

	stub := newCleanupStub(ctx, t)
	def := server.Definition(testConfig(stub.url, "/api"))
	def.Patterns = []string{"/"}

	base, stop := runService(ctx, t, def)
	waitFor(t, stub.sweep, "initial cleanup sweep")

	// A dedicated transport, closed before stopping, so no idle or never-used
	// client connection holds the runner's drain open.
	client := &http.Client{
		Transport:     &http.Transport{},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}

	checkRoutes(ctx, t, client, base, "/api")
	checkNativeRedirect(ctx, t, client, base)
	client.CloseIdleConnections()
	stop()
	waitFor(t, stub.cancelled, "cleanup request cancellation")
}

// checkNativeRedirect follows Gin's trailing-slash redirect to the native version route.
func checkNativeRedirect(ctx context.Context, t *testing.T, client *http.Client, base string) {
	t.Helper()

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		base+"/api/version/?q=1",
		nil,
	)
	checkError(t, err)

	resp, err := client.Do(req)
	checkError(t, err)
	checkError(t, resp.Body.Close())

	if got := resp.Header.Get("Location"); resp.StatusCode != http.StatusMovedPermanently ||
		got != "/api/version?q=1" {
		t.Fatalf(
			"native redirect = %d %q; want 301 /api/version?q=1",
			resp.StatusCode,
			got,
		)
	}

	version, _ := requestRoute(ctx, t, client, base+resp.Header.Get("Location"))
	if !strings.Contains(string(version), "buildVersion") {
		t.Errorf("following the native redirect returned %s; want the version handler", version)
	}
}

func assertCleanupRequest(t *testing.T, r *http.Request) {
	t.Helper()

	if r.Method != http.MethodPost || r.URL.Path != "/graphql" {
		t.Errorf("cleanup request = %s %s; want POST /graphql", r.Method, r.URL.Path)
	}

	var request struct {
		OperationName string `json:"operationName"`
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		t.Errorf("decoding cleanup request: %v", err)
	}

	if request.OperationName != "ListFilesToDelete" {
		t.Errorf("cleanup operation = %q; want ListFilesToDelete", request.OperationName)
	}
}

// boundAddress records the address from the runner's "starting server" log,
// which the runner writes after binding its listener.
type boundAddress struct {
	slog.Handler

	addr chan string
}

// Enabled is always true: the wrapped discard handler would otherwise stop
// records before Handle sees the address.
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

// runService runs def on an ephemeral port and returns its
// base URL and a function that stops it and checks the result.
func runService(ctx context.Context, t *testing.T, def serve.Definition) (string, func()) {
	t.Helper()

	ctx, cancel := context.WithCancel(ctx)
	logs := boundAddress{Handler: slog.DiscardHandler, addr: make(chan string, 1)}

	// done closes once Run returns; runErr is read only after that.
	var runErr error

	done := make(chan struct{})
	go func() {
		defer close(done)

		runErr = serve.Run(ctx, &http.Server{Addr: "127.0.0.1:0"}, serve.Options{
			Logger: slog.New(logs), ShutdownTimeout: time.Second,
		}, def)
	}()

	stop := sync.OnceFunc(func() {
		cancel()

		select {
		case <-done:
			checkError(t, runErr)
		case <-time.After(waitLimit):
			t.Error("runner did not return after cancellation")
		}
	})

	select {
	case addr := <-logs.addr:
		t.Cleanup(stop)

		return "http://" + addr, stop
	case <-done:
		cancel()
		t.Fatalf("runner returned before serving: %v", runErr)
	case <-time.After(waitLimit):
		t.Cleanup(stop)
		t.Fatal("runner did not start")
	}

	return "", stop
}

func waitFor(t *testing.T, signal <-chan struct{}, event string) {
	t.Helper()

	select {
	case <-signal:
	case <-time.After(waitLimit):
		t.Fatalf("timed out waiting for %s", event)
	}
}

func checkRoutes(ctx context.Context, t *testing.T, client *http.Client, baseURL, prefix string) {
	t.Helper()

	health, headers := requestRoute(ctx, t, client, baseURL+"/healthz")
	if got := headers.Get("X-Content-Type-Options"); string(health) != "ok" || got != "" {
		t.Errorf(
			"healthz body = %q, X-Content-Type-Options = %q; want ok and no header",
			health,
			got,
		)
	}

	version, headers := requestRoute(ctx, t, client, baseURL+prefix+"/version")

	var payload map[string]string
	checkError(t, json.Unmarshal(version, &payload))

	if got, ok := payload["buildVersion"]; !ok || got != controller.Version() {
		t.Errorf("version body = %s; want buildVersion %q", version, controller.Version())
	}

	if got := headers.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("version X-Content-Type-Options = %q; want nosniff", got)
	}
}

func requestRoute(
	ctx context.Context, t *testing.T, client *http.Client, url string,
) ([]byte, http.Header) {
	t.Helper()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	checkError(t, err)

	return doRoute(t, client, req)
}

func doRoute(t *testing.T, client *http.Client, req *http.Request) ([]byte, http.Header) {
	t.Helper()

	resp, err := client.Do(req)

	checkError(t, err)
	defer func() { checkError(t, resp.Body.Close()) }()

	body, err := io.ReadAll(resp.Body)
	checkError(t, err)

	if resp.StatusCode != http.StatusOK {
		t.Fatalf(
			"%s (Host %s): got status %d, body %s; want 200",
			req.URL,
			req.Host,
			resp.StatusCode,
			body,
		)
	}

	return body, resp.Header
}

func TestDefinitionBuildRejectsMalformedAWSConfig(t *testing.T) {
	// AWS config discovery reads process-wide environment variables.
	path := filepath.Join(t.TempDir(), "config")
	checkError(
		t,
		os.WriteFile(path, []byte("[default]\nmax_attempts = not-an-integer\n"), 0o600),
	)
	t.Setenv("AWS_CONFIG_FILE", path)
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", filepath.Join(filepath.Dir(path), "credentials"))
	t.Setenv("AWS_PROFILE", "default")

	cfg := testConfig("", "/v1")
	// The invalid migration source must not be tried before loading AWS config.
	cfg.PostgresMigrations = true
	cfg.PostgresMigrationsSource = "postgres://%"

	built, err := server.Definition(cfg).
		Build(t.Context(), slog.New(slog.DiscardHandler))
	// A valid prefix is not blamed for an unrelated configuration failure.
	if err == nil || !strings.Contains(err.Error(), "loading AWS configuration") ||
		!strings.Contains(err.Error(), "max_attempts") ||
		strings.Contains(err.Error(), "api-root-prefix") || built != nil {
		t.Fatalf("Build() = %v, %v; want no service and an AWS configuration error", built, err)
	}
}

// TestDefinitionBuildRejectsInvalidAPIRootPrefix checks that an invalid
// prefix fails Build before migrations, Hasura metadata or AWS configuration.
func TestDefinitionBuildRejectsInvalidAPIRootPrefix(t *testing.T) {
	t.Parallel()

	for _, prefix := range []string{
		"/*prefix", `/bad\prefix`, "/bad%", "/a:", "/a:b:c", "v1",
		// The pinned OpenAPI router panics on these as undefined server variables.
		"/v1:{p}", "/v1:{p", "{p}",
		// The pinned gorilla/mux router panics on a capture group in a route variable.
		"/v1{x:(y)}",
	} {
		t.Run(prefix, func(t *testing.T) {
			t.Parallel()

			var hasuraCalls atomic.Int32

			hasura := httptest.NewServer(
				http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					hasuraCalls.Add(1)
					w.WriteHeader(http.StatusInternalServerError)
				}),
			)
			t.Cleanup(hasura.Close)

			cfg := testConfig(hasura.URL, prefix)
			// Either of these would fail or call Hasura if it ran first.
			cfg.PostgresMigrations = true
			cfg.PostgresMigrationsSource = "postgres://%"
			cfg.HasuraMetadata = true

			built, err := server.Definition(cfg).
				Build(t.Context(), slog.New(slog.DiscardHandler))

			want := fmt.Sprintf("invalid APIRootPrefix (--api-root-prefix) %q", prefix)
			if built != nil || err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("Build() = %v, %v; want an error containing %q", built, err, want)
			}

			if n := hasuraCalls.Load(); n != 0 {
				t.Errorf("Hasura was called %d times before the prefix was rejected", n)
			}
		})
	}
}

// TestDefinitionBuildChecksAntivirusBeforeMigrations enables both migrations
// with an invalid ClamAV address: the antivirus error must come first, with
// no Postgres migration attempt and no Hasura call.
func TestDefinitionBuildChecksAntivirusBeforeMigrations(t *testing.T) {
	t.Parallel()

	var hasuraCalls atomic.Int32

	hasura := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hasuraCalls.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(hasura.Close)

	cfg := testConfig(hasura.URL, "/v1")
	cfg.ClamavServer = "http://127.0.0.1:3310"
	// An unparseable source: a Postgres migration attempt would fail here.
	cfg.PostgresMigrations = true
	cfg.PostgresMigrationsSource = "postgres://%"
	cfg.HasuraMetadata = true

	built, err := server.Definition(cfg).
		Build(t.Context(), slog.New(slog.DiscardHandler))
	if built != nil || err == nil || !strings.Contains(err.Error(), "configuring antivirus") ||
		!strings.Contains(err.Error(), "invalid scheme: http") ||
		strings.Contains(err.Error(), "migrations") {
		t.Fatalf("Build() = %v, %v; want only the antivirus configuration error", built, err)
	}

	if n := hasuraCalls.Load(); n != 0 {
		t.Errorf("Hasura was called %d times before the antivirus error", n)
	}
}

// TestDefinitionBuildChecksPrefixBeforeAWS uses a malformed AWS config: if AWS
// configuration were loaded first, Build would report that error instead.
func TestDefinitionBuildChecksPrefixBeforeAWS(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	checkError(
		t,
		os.WriteFile(path, []byte("[default]\nmax_attempts = not-an-integer\n"), 0o600),
	)
	t.Setenv("AWS_CONFIG_FILE", path)
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", filepath.Join(filepath.Dir(path), "credentials"))
	t.Setenv("AWS_PROFILE", "default")

	_, err := server.Definition(testConfig("", "/bad%")).
		Build(t.Context(), slog.New(slog.DiscardHandler))
	if err == nil ||
		!strings.Contains(err.Error(), `invalid APIRootPrefix (--api-root-prefix) "/bad%"`) {
		t.Fatalf("Build() error = %v; want the prefix error before AWS configuration", err)
	}
}

func checkError(t *testing.T, err error) {
	t.Helper()

	if err != nil {
		t.Fatal(err)
	}
}

package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/nhost/nhost/internal/lib/serve"
	"github.com/stretchr/testify/assert"
)

func checkErr(t *testing.T, err error) {
	t.Helper()

	if err != nil {
		t.Fatal(err)
	}
}

func TestMetricsFlag(t *testing.T) {
	for _, tt := range []struct {
		name, env string
		args      []string
		enabled   bool
	}{
		{"default", "", nil, false},
		{"environment", "true", nil, true},
		{"flag", "", []string{"--metrics"}, true},
		{"override", "true", []string{"--metrics=false"}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			setEngineConfigEnv(t)

			if tt.env != "" {
				t.Setenv("ENGINE_METRICS_ENABLED", tt.env)
			}

			start := func(_ context.Context, _ *http.Server, _ serve.Options, defs ...serve.Definition) error {
				if tt.enabled {
					if !assert.Len(t, defs, 5) {
						return errStopBeforeBind
					}

					assert.Equal(t, "metrics", defs[4].Name)
					assert.Equal(t, []string{"GET /metrics"}, defs[4].Patterns)
				} else {
					assert.Len(t, defs, 4)
				}

				return errStopBeforeBind
			}

			args := append([]string{"nhost-engine", "serve"}, tt.args...)

			err := engineCommand(commandServe(start, newLogger)).Run(t.Context(), args)
			if !errors.Is(err, errStopBeforeBind) {
				t.Fatalf("starting engine: %v", err)
			}
		})
	}
}

type listenerLog struct {
	slog.Handler

	bound chan string
}

func (l listenerLog) Enabled(context.Context, slog.Level) bool { return true }
func (l listenerLog) Handle(_ context.Context, record slog.Record) error {
	if record.Message == "starting server" {
		record.Attrs(func(a slog.Attr) bool {
			if a.Key == "address" {
				l.bound <- a.Value.String()
			}

			return true
		})
	}

	return nil
}

func startListener(t *testing.T, opts serve.Options, routes []serve.Definition) (string, func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	log := listenerLog{Handler: slog.DiscardHandler, bound: make(chan string, 1)}
	opts.Logger = slog.New(log)

	done := make(chan error, 1)

	server := &http.Server{Addr: "127.0.0.1:0"}
	go func() { done <- serve.Run(ctx, server, opts, routes...) }()

	stop := sync.OnceFunc(func() {
		cancel()

		if err := <-done; err != nil {
			t.Error(err)
			return
		}
		// Once draining, even the probe and previously mounted services must reject requests.
		for _, path := range []string{"/healthz", routes[0].Patterns[0]} {
			w := httptest.NewRecorder()
			server.Handler.ServeHTTP(
				w,
				httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil),
			)
			assert.Equal(t, http.StatusServiceUnavailable, w.Code, path)
		}
	})
	t.Cleanup(stop)

	select {
	case addr := <-log.bound:
		return "http://" + addr, stop
	case <-time.After(5 * time.Second):
		t.Fatal("listener did not start")
	}

	return "", stop
}

func get(t *testing.T, url string, status int, marker ...string) string {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
	checkErr(t, err)

	for _, value := range marker {
		req.Header.Add(ingressHeader, value)
	}

	res, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	checkErr(t, err)
	body, err := io.ReadAll(res.Body)
	checkErr(t, res.Body.Close())
	checkErr(t, err)
	assert.Equal(t, status, res.StatusCode)

	return string(body)
}

func TestEngineEndpoints(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name    string
		enabled bool
		status  int
	}{
		{"disabled", false, http.StatusNotFound},
		{"enabled", true, http.StatusOK},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			base, _ := startListener(
				t,
				serve.Options{ShutdownTimeout: 5 * time.Second},
				engineRoutes(tt.enabled, mount{"/auth", shutdownFixture("auth", false, false)}),
			)
			assert.Equal(t, "ok", get(t, base+"/healthz", http.StatusOK))
			get(t, base+"/readyz", http.StatusNotFound)

			for _, marker := range []string{"1", "0", ""} {
				get(t, base+"/metrics", http.StatusNotFound, marker)
			}

			body := get(t, base+"/metrics", tt.status)
			if tt.enabled {
				assertService(t, body, "auth", "0", "0", "0")
			}
		})
	}
}

func assertService(t *testing.T, body, service, total, active, samples string) {
	t.Helper()

	label := `{embedded_service="` + service + `"} `
	assert.Contains(t, body, "nhost_engine_http_requests_total"+label+total+"\n")
	assert.Contains(t, body, "nhost_engine_http_requests_in_flight"+label+active+"\n")
	assert.Contains(t, body, "nhost_engine_http_request_duration_seconds_count"+label+samples+"\n")
}

func TestServiceSeries(t *testing.T) {
	t.Parallel()

	base, _ := startListener(t, serve.Options{ShutdownTimeout: 5 * time.Second}, engineRoutes(true,
		mount{"/auth", shutdownFixture("auth", false, false)},
		mount{"/storage", shutdownFixture("storage", false, false)},
		mount{"/graphql", shutdownFixture("constellation", false, false)},
	))
	for _, path := range []string{"/auth/users/abc", "/auth/users/def", "/auth/?id=42", "/storage/files/123", "/storage"} {
		get(t, base+path, http.StatusNoContent)
	}

	body := get(t, base+"/metrics", http.StatusOK)
	assertService(t, body, "auth", "3", "0", "3")
	assertService(t, body, "storage", "2", "0", "2")
	assertService(t, body, "constellation", "0", "0", "0")

	var families []string
	for line := range strings.SplitSeq(body, "\n") {
		if strings.HasPrefix(line, "# TYPE ") {
			families = append(families, line)
		}

		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		assert.Regexp(
			t,
			`^nhost_engine_http_(requests_total|requests_in_flight|request_duration_seconds_(count|sum|bucket))\{embedded_service="(auth|storage|constellation)"(,le="[^"]+")?\} `,
			line,
		)
	}

	assert.ElementsMatch(
		t,
		[]string{
			"# TYPE nhost_engine_http_requests_total counter",
			"# TYPE nhost_engine_http_requests_in_flight gauge",
			"# TYPE nhost_engine_http_request_duration_seconds histogram",
		},
		families,
	)
	assert.Contains(
		t,
		body,
		`nhost_engine_http_request_duration_seconds_bucket{embedded_service="auth",le="300"} 3`,
	)
}

func testMount(handler http.HandlerFunc) mount {
	return mount{
		"/service",
		serve.Definition{
			Name: "test",
			Build: func(context.Context, *slog.Logger) (*serve.Service, error) {
				return &serve.Service{Handler: handler}, nil
			},
		},
	}
}

func TestMetricsPanic(t *testing.T) {
	t.Parallel()

	routes := engineRoutes(
		true,
		testMount(func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }),
	)
	base, _ := startListener(t, serve.Options{ShutdownTimeout: 5 * time.Second}, routes)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, base+"/service", nil)
	checkErr(t, err)

	res, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err == nil {
		checkErr(t, res.Body.Close())
		t.Fatal("middleware swallowed the panic")
	}

	assertService(t, get(t, base+"/metrics", http.StatusOK), "test", "1", "0", "1")
}

func TestMetricsStreamAndDrain(t *testing.T) {
	t.Parallel()

	routes := engineRoutes(true, testMount(func(w http.ResponseWriter, r *http.Request) {
		drained := make(chan struct{})
		defer serve.AfterShutdown(r.Context(), func() { close(drained) })()

		rc := http.NewResponseController(w)
		if err := rc.SetWriteDeadline(time.Now().Add(5 * time.Second)); err != nil {
			t.Error(err)
			return
		}

		if _, err := io.WriteString(w, "first"); err != nil {
			t.Error(err)
			return
		}

		if err := rc.Flush(); err != nil {
			t.Error(err)
			return
		}

		select {
		case <-drained:
		case <-r.Context().Done():
		}
	}))
	base, stop := startListener(t, serve.Options{ShutdownTimeout: 5 * time.Second}, routes)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, base+"/service", nil)
	checkErr(t, err)
	res, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)

	checkErr(t, err)
	defer func() { checkErr(t, res.Body.Close()) }()

	buf := make([]byte, 5)
	_, err = io.ReadFull(res.Body, buf)
	checkErr(t, err)
	assert.Equal(t, "first", string(buf))
	assertService(t, get(t, base+"/metrics", http.StatusOK), "test", "1", "1", "0")
	stop()
	assertAfterStop(t, routes, "1")
}

func assertAfterStop(t *testing.T, routes []serve.Definition, samples string) {
	t.Helper()
	// The listener is closed, but the scrape handler still owns the same registry.
	metrics, err := routes[2].Build(t.Context(), slog.Default())
	checkErr(t, err)

	w := httptest.NewRecorder()
	metrics.Handler.ServeHTTP(
		w,
		httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", nil),
	)
	assertService(t, w.Body.String(), "test", "1", "0", samples)
}

func closeSocket(t *testing.T, conn *websocket.Conn) {
	t.Helper()

	if err := conn.CloseNow(); err != nil && !errors.Is(err, net.ErrClosed) {
		t.Error(err)
	}
}

func TestMetricsWebsocket(t *testing.T) {
	t.Parallel()

	routes := engineRoutes(true, testMount(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer closeSocket(t, conn)

		kind, data, err := conn.Read(r.Context())
		if err != nil {
			t.Error(err)
			return
		}

		if err := conn.Write(r.Context(), kind, data); err != nil {
			t.Error(err)
			return
		}

		_, _, err = conn.Read(r.Context())
		if websocket.CloseStatus(err) != websocket.StatusNormalClosure {
			t.Errorf("closing echo: %v", err)
		}
	}))
	base, stop := startListener(t, serve.Options{ShutdownTimeout: 5 * time.Second}, routes)

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	//nolint:bodyclose // websocket.Dial owns the handshake response body.
	conn, _, err := websocket.Dial(ctx, base+"/service", nil)

	checkErr(t, err)
	defer closeSocket(t, conn)

	checkErr(t, conn.Write(ctx, websocket.MessageText, []byte("ping")))
	_, data, err := conn.Read(ctx)
	checkErr(t, err)
	assert.Equal(t, "ping", string(data))
	assertService(t, get(t, base+"/metrics", http.StatusOK), "test", "1", "1", "0")
	checkErr(t, conn.Close(websocket.StatusNormalClosure, ""))
	stop()
	assertAfterStop(t, routes, "0")
}

func TestMetricsMultipart(t *testing.T) {
	t.Parallel()

	const size = 8 << 20

	base, _ := startListener(
		t,
		serve.Options{ShutdownTimeout: 5 * time.Second},
		engineRoutes(true, testMount(func(w http.ResponseWriter, r *http.Request) {
			file, _, err := r.FormFile("file")
			if err != nil {
				t.Error(err)
				return
			}

			n, err := io.Copy(io.Discard, file)
			if closeErr := file.Close(); closeErr != nil {
				t.Error(closeErr)
			}

			if err != nil || n != size {
				t.Errorf("read %d bytes: %v", n, err)
				return
			}

			w.WriteHeader(http.StatusNoContent)
		})),
	)

	var body bytes.Buffer

	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", "payload")
	checkErr(t, err)
	_, err = part.Write(make([]byte, size))
	checkErr(t, err)
	checkErr(t, writer.Close())
	req, err := http.NewRequestWithContext(
		t.Context(),
		http.MethodPost,
		base+"/service/upload",
		&body,
	)
	checkErr(t, err)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	res, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	checkErr(t, err)
	checkErr(t, res.Body.Close())
	assert.Equal(t, http.StatusNoContent, res.StatusCode)
	assertService(t, get(t, base+"/metrics", http.StatusOK), "test", "1", "0", "1")
}

package serve

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

const testWait = 3 * time.Second

func waitFor[T any](t *testing.T, ch <-chan T) T {
	t.Helper()

	select {
	case result := <-ch:
		return result
	case <-time.After(testWait):
		t.Fatal("timed out waiting for event")

		var zero T

		return zero
	}
}

func loopback(t *testing.T) net.Listener {
	t.Helper()

	var cfg net.ListenConfig

	listener, err := cfg.Listen(t.Context(), "tcp", "127.0.0.1:0")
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

type observedListener struct {
	net.Listener

	closed chan struct{}
	once   sync.Once
}

func (l *observedListener) Close() error {
	err := l.Listener.Close()
	l.once.Do(func() { close(l.closed) })

	if err != nil {
		return fmt.Errorf("closing observed listener: %w", err)
	}

	return nil
}

func TestBind_StandaloneHandlerAndTimeouts(t *testing.T) {
	t.Parallel()

	opts := Options{
		Addr:              "127.0.0.1:0",
		IdleTimeout:       43 * time.Second,
		ReadHeaderTimeout: 4 * time.Second,
	}
	handler := http.NewServeMux()
	limits := RequestTimeouts{Read: 41 * time.Second, Write: 42 * time.Second}
	server := bindForTest(t, opts, []builtService{
		{name: "standalone", timeouts: limits, service: &Service{Handler: handler}},
		{
			name: "worker", timeouts: RequestTimeouts{Read: time.Second, Write: time.Second},
			service: &Service{Background: func(context.Context) error { return nil }},
		},
	})

	if server.Handler != handler {
		t.Error("standalone handler was wrapped")
	}

	if got, want := [4]time.Duration{
		server.ReadTimeout, server.WriteTimeout, server.IdleTimeout, server.ReadHeaderTimeout,
	}, [4]time.Duration{
		limits.Read, limits.Write, opts.IdleTimeout, opts.ReadHeaderTimeout,
	}; got != want {
		t.Errorf("read, write, idle and read-header timeouts = %v; want %v", got, want)
	}
}

func bindForTest(t *testing.T, opts Options, services []builtService) *http.Server {
	t.Helper()

	server, listener, err := bind(t.Context(), opts, services)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := listener.Close(); err != nil {
			t.Error(err)
		}
	})

	return server
}

func TestBind_SingleMountedTimeouts(t *testing.T) {
	t.Parallel()

	server := bindForTest(t, Options{Addr: "127.0.0.1:0"}, []builtService{{
		name: "mounted", mountPath: "/mounted",
		timeouts: RequestTimeouts{Read: time.Second, Write: time.Minute},
		service:  &Service{Handler: http.NewServeMux()},
	}})

	// The native fallback, not the service's limits, is on the listener.
	if server.ReadTimeout != 10*time.Second {
		t.Errorf("mounted ReadTimeout = %s; want the 10s fallback", server.ReadTimeout)
	}

	if server.WriteTimeout != 10*time.Second {
		t.Errorf("mounted WriteTimeout = %s; want the 10s fallback", server.WriteTimeout)
	}
}

func TestBind_HeaderAndIdleTimeouts(t *testing.T) {
	t.Parallel()

	// anyNegative expects net/http's "disabled" value without depending on the
	// constant the runner uses to express it.
	const anyNegative = time.Duration(math.MinInt64)

	mounted := func() []builtService {
		return []builtService{{
			name: "mounted", mountPath: "/mounted", service: &Service{Handler: http.NewServeMux()},
		}}
	}
	standalone := func() []builtService {
		return []builtService{{name: "standalone", service: &Service{Handler: http.NewServeMux()}}}
	}

	for _, tc := range []struct {
		name                 string
		services             func() []builtService
		header, idle         time.Duration
		wantHeader, wantIdle time.Duration
	}{
		{"mounted zero header", mounted, 0, 7 * time.Second, anyNegative, 7 * time.Second},
		{"mounted zero idle", mounted, 3 * time.Second, 0, 3 * time.Second, anyNegative},
		{"mounted both zero", mounted, 0, 0, anyNegative, anyNegative},
		{
			"mounted negative passes through", mounted, -2 * time.Second, -5 * time.Second,
			-2 * time.Second, -5 * time.Second,
		},
		{"standalone zero passes through", standalone, 0, 0, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			opts := Options{Addr: "127.0.0.1:0", ReadHeaderTimeout: tc.header, IdleTimeout: tc.idle}
			server := bindForTest(t, opts, tc.services())

			for _, field := range []struct {
				name      string
				got, want time.Duration
			}{
				{"ReadHeaderTimeout", server.ReadHeaderTimeout, tc.wantHeader},
				{"IdleTimeout", server.IdleTimeout, tc.wantIdle},
			} {
				switch {
				case field.want == anyNegative && field.got >= 0:
					t.Errorf("%s = %s; want a negative (disabled) value", field.name, field.got)
				case field.want != anyNegative && field.got != field.want:
					t.Errorf("%s = %s; want %s", field.name, field.got, field.want)
				}
			}
		})
	}
}

var (
	errWriteDeadline = errors.New("write deadline refused")
	errReadDeadline  = errors.New("read deadline refused")
)

// deadlineWriter lets a test choose which deadline setter fails.
type deadlineWriter struct {
	*httptest.ResponseRecorder

	writeErr, readErr error
}

func (w *deadlineWriter) SetWriteDeadline(time.Time) error { return w.writeErr }

func (w *deadlineWriter) SetReadDeadline(time.Time) error { return w.readErr }

func TestRequestDeadlines_SetterFailures(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name              string
		writeErr, readErr error
		wantOperation     string
		wantErr           error
	}{
		{"write deadline fails", errWriteDeadline, nil, "setting write deadline", errWriteDeadline},
		{"read deadline fails", nil, errReadDeadline, "setting read deadline", errReadDeadline},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var (
				logs   strings.Builder
				called bool
			)

			logger := slog.New(slog.NewTextHandler(&logs, nil))
			built := builtService{
				name:     "mounted",
				timeouts: RequestTimeouts{Read: time.Second, Write: time.Second},
				service: &Service{
					Handler: http.HandlerFunc(
						func(http.ResponseWriter, *http.Request) { called = true },
					),
				},
			}
			writer := &deadlineWriter{
				ResponseRecorder: httptest.NewRecorder(),
				writeErr:         tc.writeErr,
				readErr:          tc.readErr,
			}
			// The request has a body, so the read deadline is attempted when
			// the write deadline succeeds.
			req := httptest.NewRequestWithContext(
				t.Context(),
				http.MethodPost,
				"/",
				strings.NewReader("body"),
			)
			withRequestDeadlines(built, logger).ServeHTTP(writer, req)

			if called {
				t.Error("handler ran without its configured deadline")
			}

			if writer.Code != http.StatusInternalServerError {
				t.Errorf("status = %d; want 500", writer.Code)
			}

			for _, want := range []string{
				tc.wantOperation + ": " + tc.wantErr.Error(),
				"service=mounted",
			} {
				if !strings.Contains(logs.String(), want) {
					t.Errorf("log %q does not contain %q", logs.String(), want)
				}
			}

			if n := strings.Count(logs.String(), "level=ERROR"); n != 1 {
				t.Errorf("logged %d errors; want 1", n)
			}
		})
	}
}

func TestRunHTTP_DrainAndTeardown(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name    string
		expires bool
	}{{"drains", false}, {"drain expires", true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			testDrain(t, tc.expires)
		})
	}
}

func testDrain(t *testing.T, expires bool) {
	t.Helper()
	listener := &observedListener{Listener: loopback(t), closed: make(chan struct{})}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	admitted := make(chan struct{})
	releaseRequest := make(chan struct{})

	finishRequest := sync.OnceFunc(func() { close(releaseRequest) })
	defer finishRequest()

	server := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			close(admitted)
			<-releaseRequest
			w.WriteHeader(http.StatusNoContent)
		}),
	}

	opts := Options{Logger: slog.New(slog.DiscardHandler), ShutdownTimeout: time.Second}
	if expires {
		opts.ShutdownTimeout = 120 * time.Millisecond
	}

	workers := make(chan string, 2)
	closed := make(chan string, 2)

	services := drainServices(t, workers, closed)
	if expires {
		services = drainTimeoutServices(t, closed)
	}

	runResult := make(chan error, 1)
	go func() { runResult <- runHTTP(ctx, opts, services, server, listener) }()

	requestDone := make(chan error, 1)
	go func() {
		client := &http.Client{Timeout: testWait}

		resp, err := client.Get("http://" + listener.Addr().String())
		if err == nil {
			err = resp.Body.Close()
		}

		requestDone <- err
	}()

	waitFor(t, admitted)
	cancel()
	waitFor(t, listener.closed)

	select {
	case name := <-workers:
		t.Fatalf("%s worker cancelled before the HTTP request drained", name)
	default:
	}

	if !expires {
		finishRequest()

		if err := waitFor(t, requestDone); err != nil {
			t.Fatal(err)
		}
	}

	err := waitFor(t, runResult)
	if expires {
		if !errors.Is(err, context.DeadlineExceeded) ||
			!strings.Contains(err.Error(), "failed to shutdown server") {
			t.Errorf("run error = %v; want HTTP drain timeout", err)
		}
	} else {
		if err != nil {
			t.Fatalf("run failed: %v", err)
		}

		if got := []string{
			waitFor(t, closed),
			waitFor(t, closed),
		}; !slices.Equal(
			got,
			[]string{"last", "first"},
		) {
			t.Fatalf("close order = %v; want last, first", got)
		}
	}

	if expires {
		waitFor(t, closed)
		waitFor(t, closed)
		finishRequest()

		if err := waitFor(t, requestDone); err != nil {
			t.Error(err)
		}
	}
}

func drainServices(t *testing.T, workers, closed chan string) []builtService {
	t.Helper()

	services := make([]builtService, 0, 2)
	for _, name := range []string{"first", "last"} {
		service := &Service{
			Background: func(ctx context.Context) error {
				<-ctx.Done()

				workers <- name

				return ctx.Err()
			},
			Close: func(ctx context.Context) error {
				if len(workers) != 2 || ctx.Err() != nil {
					t.Errorf(
						"closing %s before both workers finished or with invalid context: %v",
						name,
						ctx.Err(),
					)
				}

				closed <- name

				return nil
			},
		}
		services = append(services, builtService{name: name, service: service})
	}

	return services
}

func drainTimeoutServices(t *testing.T, closed chan<- string) []builtService {
	t.Helper()

	services := make([]builtService, 0, 2)
	for _, name := range []string{"first", "last"} {
		services = append(services, builtService{name: name, service: &Service{
			Close: func(ctx context.Context) error {
				if !errors.Is(ctx.Err(), context.DeadlineExceeded) {
					t.Errorf("%s Close received a fresh deadline after drain timeout", name)
				}

				closed <- name

				return nil
			},
		}})
	}

	return services
}

func TestRunHTTP_ServeExit(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		stop func(*http.Server, net.Listener) error
		want error
	}{
		{"clean", func(server *http.Server, _ net.Listener) error { return server.Close() }, nil},
		{"unexpected", func(_ *http.Server, listener net.Listener) error { return listener.Close() }, net.ErrClosed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			listener := loopback(t)

			ctx, cancel := context.WithTimeout(t.Context(), testWait)
			defer cancel()

			server := &http.Server{Handler: http.NewServeMux()}
			opts := Options{Logger: slog.New(slog.DiscardHandler), ShutdownTimeout: time.Second}

			result := make(chan error, 1)
			go func() { result <- runHTTP(ctx, opts, nil, server, listener) }()

			client := &http.Client{Timeout: testWait}

			resp, err := client.Get("http://" + listener.Addr().String())
			if err != nil {
				t.Fatal(err)
			}

			if err := resp.Body.Close(); err != nil {
				t.Fatal(err)
			}

			if err := tc.stop(server, listener); err != nil {
				t.Fatal(err)
			}

			if err := waitFor(t, result); ctx.Err() != nil || !errors.Is(err, tc.want) {
				t.Errorf("Serve exit: %v; want %v before caller deadline", err, tc.want)
			}
		})
	}
}

const (
	muxTestFallback = 150 * time.Millisecond
	// redirectStatus stands for any 3xx: ServeMux picks the redirect code
	// (307 for a POST to an uncleaned path in Go 1.27).
	redirectStatus = 300
)

// TestMountedFallback checks the native fallback on a real listener: requests
// net/http or the mux answer themselves are bounded, while matched services
// with zero or longer limits can finish an upload and respond after it.
func TestMountedFallback(t *testing.T) {
	t.Parallel()

	addr, client := serveMountedForTest(t)

	for _, tc := range []struct {
		name, path string
		status     int
	}{
		{"outer 404", "/unknown", http.StatusNotFound},
		{"outer redirect", "/unlimited/x/../y", redirectStatus},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			assertBounded(t, addr, "POST "+tc.path, tc.status)

			got := postStatus(t, client, "http://"+addr+tc.path, strings.NewReader("complete"))
			if !matchStatus(got, tc.status) {
				t.Errorf("complete-body status = %d; want %d", got, tc.status)
			}
		})
	}

	t.Run("OPTIONS *", func(t *testing.T) {
		t.Parallel()

		// net/http answers OPTIONS * itself, before the mux.
		assertBounded(t, addr, "OPTIONS *", http.StatusOK)

		got, header, err := rawStatus(t, addr, "OPTIONS * HTTP/1.1\r\nHost: test\r\n\r\n")
		if err != nil {
			t.Fatal(err)
		}

		if got != http.StatusOK || header.Get("Content-Length") != "0" {
			t.Errorf("OPTIONS * = %d with Content-Length %q; want 200 and 0",
				got, header.Get("Content-Length"))
		}
	})

	for _, tc := range []struct {
		name, path string
		status     int
	}{
		{"longer limits finish upload", "/capped/upload", http.StatusOK},
		{"zero limits finish upload", "/unlimited/upload", http.StatusOK},
		{"zero limits keep service 404", "/unlimited/missing", http.StatusNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			reader, writer := io.Pipe()
			go func() {
				_, _ = io.WriteString(writer, "a")

				time.Sleep(2 * muxTestFallback)

				_, _ = io.WriteString(writer, "b")
				_ = writer.Close()
			}()

			if got := postStatus(t, client, "http://"+addr+tc.path, reader); got != tc.status {
				t.Errorf("status = %d; want %d from the service", got, tc.status)
			}
		})
	}
}

// slowUploadHandler reads the whole body, then responds only after the
// fallback would have expired. A failed or wrong body read is a 400.
func slowUploadHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil || string(body) != "ab" {
			http.Error(w, fmt.Sprintf("body %q: %v", body, err), http.StatusBadRequest)

			return
		}

		time.Sleep(2 * muxTestFallback)

		if r.URL.Path == "/missing" {
			http.NotFound(w, r)

			return
		}

		w.WriteHeader(http.StatusOK)
	})
}

// serveMountedForTest serves a service with longer limits and one with zero
// limits through the runner's real server configuration, with a short fallback.
func serveMountedForTest(t *testing.T) (string, *http.Client) {
	t.Helper()

	opts := Options{Logger: slog.New(slog.DiscardHandler), ReadHeaderTimeout: testWait}

	server, err := newServer(opts, []builtService{
		{
			name: "capped", mountPath: "/capped", service: &Service{Handler: slowUploadHandler()},
			timeouts: RequestTimeouts{Read: time.Minute, Write: time.Minute},
		},
		{
			name:      "unlimited",
			mountPath: "/unlimited",
			service:   &Service{Handler: slowUploadHandler()},
		},
	}, muxTestFallback)
	if err != nil {
		t.Fatal(err)
	}

	if server.ReadTimeout != muxTestFallback || server.WriteTimeout != muxTestFallback {
		t.Fatalf("server read/write timeouts = %s/%s; want the %s fallback",
			server.ReadTimeout, server.WriteTimeout, muxTestFallback)
	}

	listener := loopback(t)

	served := make(chan error, 1)
	go func() { served <- server.Serve(listener) }()

	t.Cleanup(func() {
		if err := server.Close(); err != nil {
			t.Error(err)
		}

		if err := waitFor(t, served); !errors.Is(err, http.ErrServerClosed) {
			t.Error(err)
		}
	})

	client := &http.Client{
		Transport:     &http.Transport{},
		Timeout:       testWait,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	t.Cleanup(client.CloseIdleConnections)

	return listener.Addr().String(), client
}

// assertBounded sends the request line with one chunk of a chunked body and
// then stalls. Without the fallback net/http would wait for the rest of the
// body before responding. When the read fallback expires the write fallback
// has expired too, so the server may close instead of answering; both
// outcomes are bounded.
func assertBounded(t *testing.T, addr, requestLine string, want int) {
	t.Helper()

	start := time.Now()

	got, _, err := rawStatus(t, addr, requestLine+" HTTP/1.1\r\nHost: test\r\n"+
		"Transfer-Encoding: chunked\r\n\r\n1\r\na\r\n")

	switch {
	case err == nil && !matchStatus(got, want):
		t.Errorf("status = %d; want %d", got, want)
	case err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF):
		t.Errorf("reading response: %v", err)
	}

	if elapsed := time.Since(start); elapsed > testWait/2 {
		t.Errorf("response took %s; want it bounded near %s", elapsed, muxTestFallback)
	}
}

func matchStatus(got, want int) bool {
	if want == redirectStatus {
		return got >= 300 && got < 400
	}

	return got == want
}

func postStatus(t *testing.T, client *http.Client, url string, body io.Reader) int {
	t.Helper()

	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url, body)
	if err != nil {
		t.Fatal(err)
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

	if _, err := io.Copy(io.Discard, resp.Body); err != nil {
		t.Logf("reading response: %v", err)
	}

	return resp.StatusCode
}

// rawStatus writes request on a new connection and returns the response status
// and headers, or the read error if the server closed instead. The connection
// is bounded by testWait.
func rawStatus(t *testing.T, addr, request string) (int, http.Header, error) {
	t.Helper()

	var dialer net.Dialer

	conn, err := dialer.DialContext(t.Context(), "tcp", addr)
	if err != nil {
		t.Fatal(err)
	}

	defer conn.Close()

	if err := conn.SetDeadline(time.Now().Add(testWait)); err != nil {
		t.Fatal(err)
	}

	if _, err := io.WriteString(conn, request); err != nil {
		t.Fatal(err)
	}

	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		return 0, nil, err //nolint:wrapcheck // Callers distinguish a closed connection.
	}

	if err := resp.Body.Close(); err != nil {
		t.Logf("closing response: %v", err)
	}

	return resp.StatusCode, resp.Header, nil
}

package serve

import (
	"bufio"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"syscall"
	"testing"
	"time"
)

type testRun struct {
	cancel context.CancelFunc
	bound  <-chan string
	done   <-chan struct{}
	err    error
	joined bool
}

func (run *testRun) addr(t *testing.T) net.Addr {
	t.Helper()

	select {
	case address := <-run.bound:
		addr, err := net.ResolveTCPAddr("tcp", address)
		if err != nil {
			t.Fatal(err)
		}

		return addr
	case <-run.done:
		run.joined = true
		t.Fatalf("Run exited while waiting for its listener: %v", run.err)
	case <-time.After(testWait):
		t.Fatal("timed out waiting for the listener address")
	}

	return nil
}

func (run *testRun) wait(t *testing.T) error {
	t.Helper()

	waitTest(t, run.done, "Run to return")
	run.joined = true

	return run.err
}

type startupLog struct {
	slog.Handler

	bound   chan<- string
	onStart func()
}

func (h startupLog) Enabled(context.Context, slog.Level) bool { return true }

func (h startupLog) Handle(ctx context.Context, rec slog.Record) error {
	if rec.Message == "starting server" {
		rec.Attrs(func(a slog.Attr) bool {
			if a.Key == "address" {
				h.bound <- a.Value.String()
			}

			return true
		})

		if h.onStart != nil {
			h.onStart()
		}
	}

	return h.Handler.Handle(ctx, rec) //nolint:wrapcheck // Delegates to the discard handler.
}

func startTestServer(t *testing.T, budget time.Duration, definitions ...Definition) *testRun {
	t.Helper()

	return startHTTPTestServer(t, &http.Server{Addr: "127.0.0.1:0"}, budget, definitions...)
}

func startHTTPTestServer(
	t *testing.T,
	server *http.Server,
	budget time.Duration,
	definitions ...Definition,
) *testRun {
	t.Helper()

	ctx, cancel := context.WithCancel(t.Context())
	address := make(chan string, 1)
	done := make(chan struct{})
	run := &testRun{cancel: cancel, bound: address, done: done}

	logger := slog.New(startupLog{Handler: slog.DiscardHandler, bound: address})
	go func() {
		defer close(done)

		run.err = Run(ctx, server,
			Options{Logger: logger, ShutdownTimeout: budget}, definitions...)
	}()

	t.Cleanup(func() {
		cancel()

		if !run.joined {
			if err := run.wait(t); err != nil {
				t.Error(err)
			}
		}
	})

	return run
}

func testDefinition(name string, handler http.Handler) Definition {
	return serviceWithHooks(name, handler, nil, nil)
}

func serviceWithHooks(
	name string,
	handler http.Handler,
	worker, hook func(context.Context) error,
) Definition {
	return Definition{
		Name:     name,
		Patterns: []string{"/"},
		Build: func(context.Context, *slog.Logger) (*Service, error) {
			return &Service{Handler: handler, Background: worker, Close: hook}, nil
		},
	}
}

const testWait = 3 * time.Second

func waitTest[T any](t *testing.T, ch <-chan T, event string) T {
	t.Helper()

	select {
	case result := <-ch:
		return result
	case <-time.After(testWait):
		t.Fatalf("timed out waiting for %s", event)

		var zero T

		return zero
	}
}

func assertPending[T any](t *testing.T, ch <-chan T, message string) {
	t.Helper()

	select {
	case <-ch:
		t.Fatal(message)
	default:
	}
}

func testRoute(
	t *testing.T,
	config *http.Server,
	handler http.Handler,
	patterns ...string,
) (http.Handler, func()) {
	t.Helper()

	ctx, stop := context.WithCancel(t.Context())
	t.Cleanup(stop)

	def := testDefinition("test", handler)
	def.Patterns = patterns

	mux, services, err := prepareRoutes([]Definition{def}, ctx.Done())
	if err != nil {
		t.Fatal(err)
	}

	native, defaults := prepareServerTimeouts(config)
	logger := slog.New(slog.DiscardHandler)

	services[0].Handler = handler
	if err := configureServiceHandler(&services[0], def, native, defaults, logger); err != nil {
		t.Fatal(err)
	}

	installHTTP(config, mux, native, Options{Logger: logger})

	return config.Handler, stop
}

func newRoutingTestServer(t *testing.T, handler http.Handler, patterns ...string) *httptest.Server {
	t.Helper()

	server := httptest.NewTestServer(t, nil)
	testRoute(t, server.Config, handler, patterns...)

	return server
}

// http1Client keeps requests and responses on the same connection so tests can
// observe reuse, partial bodies, and peer closure directly.
type http1Client struct {
	t      *testing.T
	conn   net.Conn
	reader *bufio.Reader
}

func dialHTTP1(t *testing.T, addr net.Addr) *http1Client {
	t.Helper()

	dialer := net.Dialer{Timeout: testWait}

	conn, err := dialer.DialContext(t.Context(), addr.Network(), addr.String())
	if err != nil {
		t.Fatalf("dialing the listener: %v", err)
	}

	return newHTTP1Client(t, conn)
}

func dialTestHTTP1(t *testing.T, server *httptest.Server) *http1Client {
	t.Helper()

	transport, ok := server.Client().Transport.(*http.Transport)
	if !ok {
		t.Fatal("expected the test server's HTTP transport")
	}

	conn, err := transport.DialContext(t.Context(), "tcp", "example.com:80")
	if err != nil {
		t.Fatalf("dialing the in-memory listener: %v", err)
	}

	return newHTTP1Client(t, conn)
}

func newHTTP1Client(t *testing.T, conn net.Conn) *http1Client {
	t.Helper()
	t.Cleanup(func() { closeTestConn(t, conn) })

	return &http1Client{t: t, conn: conn, reader: bufio.NewReader(conn)}
}

func (c *http1Client) send(data string) {
	c.t.Helper()

	if err := c.conn.SetWriteDeadline(time.Now().Add(testWait)); err != nil {
		c.t.Fatalf("setting test write deadline: %v", err)
	}

	if _, err := io.WriteString(c.conn, data); err != nil {
		c.t.Fatalf("writing an HTTP request: %v", err)
	}
}

func (c *http1Client) readResponse(within time.Duration) *http.Response {
	c.t.Helper()
	c.setReadDeadline(time.Now().Add(within))

	resp, err := http.ReadResponse(c.reader, nil)
	if err != nil {
		c.t.Fatalf("reading an HTTP response: %v", err)
	}

	return resp
}

func (c *http1Client) expectStatus(want int, within time.Duration) {
	c.t.Helper()

	resp := c.readResponse(within)
	if resp.StatusCode != want {
		c.t.Errorf("status = %d, want %d", resp.StatusCode, want)
	}

	if err := resp.Body.Close(); err != nil {
		c.t.Fatalf("closing response body: %v", err)
	}
}

func (c *http1Client) expectSilence(within time.Duration) {
	c.t.Helper()
	c.setReadDeadline(time.Now().Add(within))

	if _, err := c.reader.ReadByte(); !errors.Is(err, os.ErrDeadlineExceeded) {
		c.t.Fatalf("expected an open connection without response data, got %v", err)
	}
}

func (c *http1Client) expectPeerClose(by time.Time) {
	c.t.Helper()
	c.setReadDeadline(by)

	if _, err := c.reader.ReadByte(); !errors.Is(err, io.EOF) &&
		!errors.Is(err, syscall.ECONNRESET) {
		c.t.Fatalf("expected the peer to close the connection, got %v", err)
	}
}

func (c *http1Client) setReadDeadline(deadline time.Time) {
	c.t.Helper()

	if err := c.conn.SetReadDeadline(deadline); err != nil {
		c.t.Fatalf("setting test read deadline: %v", err)
	}
}

func closeTestConn(t *testing.T, socket net.Conn) {
	t.Helper()

	if err := socket.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
		t.Error(err)
	}
}

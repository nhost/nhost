package server_test

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/nhost/nhost/internal/lib/serve"
	"github.com/nhost/nhost/services/constellation/server"
)

var (
	errUpgradeConnNotTCP        = errors.New("upstream upgrade did not use a TCP connection")
	errClientDidNotHalfClose    = errors.New("client did not half-close")
	errClientDidNotBackpressure = errors.New("client did not block the proxy's writes")
)

func TestHasuraProxyUpgradeHalfCloseAndShutdown(t *testing.T) {
	t.Parallel()

	const path = "/apis/upgrade"

	clientWrite := make(chan error, 1)
	upstreamDone := make(chan error, 1)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(upstreamDone)

		if r.URL.Path != path {
			t.Errorf("upstream path = %s; want %s", r.URL.Path, path)
		}

		upstreamDone <- runUpgradeUpstream(t, w, clientWrite)
	}))
	t.Cleanup(upstream.Close)

	def := server.Definition(server.Config{
		MetadataPath: sqliteMetadata(t), AdminSecret: nativeAdmin,
		JWTSecret:         `{"type":"HS256","key":"test-jwt-secret-32-bytes-long-1234"}`,
		HasuraUpstreamURL: upstream.URL, HasuraProxyRequestBodyLimitBytes: 1024,
		GraphQLRequestBodyLimitBytes: 1024,
	})
	addr, stop := runTestListener(t, func(ctx context.Context, logger *slog.Logger) error {
		return runStandaloneTestServer(ctx, logger, &http.Server{
			ReadTimeout: listenerTestMax, WriteTimeout: listenerTestMax,
			ReadHeaderTimeout: listenerTestMax, IdleTimeout: listenerTestMax,
		}, def)
	})
	conn := dialTestListener(t, addr)

	if _, err := fmt.Fprintf(
		conn,
		"GET %s HTTP/1.1\r\nHost: %s\r\nConnection: Upgrade\r\nUpgrade: test-stream\r\n\r\n",
		path,
		addr,
	); err != nil {
		t.Fatal(err)
	}

	reader := bufio.NewReader(conn)

	resp, err := http.ReadResponse(reader, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer closeNative(t, resp.Body)

	if resp.StatusCode != http.StatusSwitchingProtocols ||
		resp.Header.Get("Upgrade") != "test-stream" {
		t.Fatalf("upgrade = %s, %q", resp.Status, resp.Header.Get("Upgrade"))
	}

	// The upstream stopped writing, but the reverse direction must still work.
	payload, err := io.ReadAll(reader)
	if err != nil || string(payload) != "upstream data\n" {
		t.Fatalf("reading to upstream half-close: %q, %v", payload, err)
	}

	if _, err := io.WriteString(conn, "client data\n"); err != nil {
		t.Fatal(err)
	}

	select {
	case err := <-clientWrite:
		if err != nil {
			t.Fatalf("upstream reading after half-close: %v", err)
		}
	case <-time.After(listenerTestMax):
		t.Fatal("proxy did not preserve the write side of the upgraded connection")
	}

	// Keep the write side open. Draining must cancel the proxy's request,
	// close the upstream socket and join the hijacked handler without a timeout.
	stop()

	select {
	case err := <-upstreamDone:
		if !errors.Is(err, io.EOF) {
			t.Errorf("upstream after shutdown: got %v, want EOF", err)
		}
	case <-time.After(listenerTestMax):
		t.Fatal("proxy did not close its upstream socket")
	}
}

func runUpgradeUpstream(t *testing.T, w http.ResponseWriter, clientWrite chan<- error) error {
	t.Helper()

	conn, rw, err := http.NewResponseController(w).Hijack()
	if err != nil {
		return fmt.Errorf("hijacking upstream: %w", err)
	}
	defer closeNative(t, conn)

	if err := conn.SetDeadline(time.Now().Add(listenerTestMax)); err != nil {
		return fmt.Errorf("setting upstream deadline: %w", err)
	}

	if _, err := rw.WriteString(
		"HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: test-stream\r\n\r\nupstream data\n",
	); err != nil {
		return fmt.Errorf("sending upstream upgrade: %w", err)
	}

	if err := rw.Flush(); err != nil {
		return fmt.Errorf("flushing upstream upgrade: %w", err)
	}

	tcp, ok := conn.(*net.TCPConn)
	if !ok {
		return fmt.Errorf("%w: %T", errUpgradeConnNotTCP, conn)
	}

	if err := tcp.CloseWrite(); err != nil {
		return fmt.Errorf("half-closing upstream: %w", err)
	}

	line, err := rw.ReadString('\n')
	if err != nil || line != "client data\n" {
		clientWrite <- fmt.Errorf("reading client data: got %q (%w)", line, err)

		return nil
	}

	clientWrite <- nil

	if _, err := rw.ReadByte(); err != nil {
		return fmt.Errorf("waiting for upstream shutdown: %w", err)
	}

	return nil
}

func TestSharedProxyShutdownUnblocksWriteAfterHalfClose(t *testing.T) {
	t.Parallel()

	progress := make(chan struct{}, 1)
	upstreamDone := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		defer close(upstreamDone)

		if err := writeAfterProxyClientEOF(t, w, progress); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(upstream.Close)

	def := server.Definition(server.Config{
		BasePath:     "/graphql",
		MetadataPath: sqliteMetadata(t), AdminSecret: nativeAdmin,
		JWTSecret:         "{\"type\":\"HS256\",\"key\":\"test-jwt-secret-32-bytes-long-1234\"}",
		HasuraUpstreamURL: upstream.URL, HasuraProxyRequestBodyLimitBytes: 1024,
		GraphQLRequestBodyLimitBytes: 1024,
	})
	def.Patterns = []string{"/graphql/"}

	addr, stop := runTestListener(t, func(ctx context.Context, logger *slog.Logger) error {
		return serve.Run(ctx, &http.Server{Addr: "127.0.0.1:0"}, serve.Options{
			Logger:          logger,
			ShutdownTimeout: 2 * time.Second,
		}, def)
	})
	conn := dialTestListener(t, addr)

	tcp, ok := conn.(*net.TCPConn)
	if !ok {
		t.Fatalf("client connection = %T", conn)
	}

	if err := tcp.SetReadBuffer(4096); err != nil {
		t.Fatal(err)
	}

	if _, err := fmt.Fprintf(
		conn,
		"GET /graphql/apis/upgrade HTTP/1.1\r\nHost: %s\r\nConnection: Upgrade\r\nUpgrade: test-stream\r\n\r\n",
		"graphql.example.test",
	); err != nil {
		t.Fatal(err)
	}

	response, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer closeNative(t, response.Body)

	if response.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("upgrade status %d", response.StatusCode)
	}

	if err := tcp.CloseWrite(); err != nil {
		t.Fatal(err)
	}
	// Leave the receive side open without reading the proxy's payload. The
	// upstream starts writing only after our half-close has reached it.
	waitForProxyBackpressure(t, progress)
	stop()

	select {
	case <-upstreamDone:
	case <-time.After(listenerTestMax):
		t.Fatal("upstream upgrade did not finish")
	}
}

func waitForProxyBackpressure(t *testing.T, progress <-chan struct{}) {
	t.Helper()

	timer := time.NewTimer(listenerTestMax)
	defer timer.Stop()

	select {
	case <-progress:
	case <-timer.C:
		t.Fatal("client half-close did not reach the upstream")
	}

	for {
		select {
		case <-progress:
		case <-time.After(100 * time.Millisecond):
			return
		case <-timer.C:
			t.Fatal("the upgraded connection never became blocked")
		}
	}
}

func writeAfterProxyClientEOF(t *testing.T, w http.ResponseWriter, progress chan<- struct{}) error {
	t.Helper()

	conn, rw, err := http.NewResponseController(w).Hijack()
	if err != nil {
		return fmt.Errorf("hijacking upstream: %w", err)
	}
	defer closeNative(t, conn)

	tcp, ok := conn.(*net.TCPConn)
	if !ok {
		return fmt.Errorf("%w: %T", errUpgradeConnNotTCP, conn)
	}

	if err := tcp.SetWriteBuffer(4096); err != nil {
		return fmt.Errorf("limiting upstream send buffer: %w", err)
	}

	if err := tcp.SetDeadline(time.Now().Add(2 * listenerTestMax)); err != nil {
		return fmt.Errorf("setting upstream deadline: %w", err)
	}

	if _, err := rw.WriteString(
		"HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: test-stream\r\n\r\n",
	); err != nil {
		return fmt.Errorf("sending upgraded response: %w", err)
	}

	if err := rw.Flush(); err != nil {
		return fmt.Errorf("flushing upgraded response: %w", err)
	}

	if _, err := rw.ReadByte(); !errors.Is(err, io.EOF) {
		return fmt.Errorf("%w: got %w, want EOF", errClientDidNotHalfClose, err)
	}

	payload := make([]byte, 64<<10)
	for range 256 {
		select {
		case progress <- struct{}{}:
		default:
		}

		if _, err := tcp.Write(payload); err != nil {
			return nil
		}
	}

	return errClientDidNotBackpressure
}

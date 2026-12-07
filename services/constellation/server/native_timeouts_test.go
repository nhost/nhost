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
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/nhost/nhost/services/constellation/internal/lib/testdb"
	"github.com/nhost/nhost/services/constellation/server"
)

const (
	nativeAdmin     = "test-admin-secret"
	nativePath      = "/v1/graphql"
	nativeQuery     = `{"query":"{ items { id } }"}`
	nativeResult    = `{"data":{"items":[{"id":1}]}}`
	nativeBudget    = 200 * time.Millisecond
	listenerTestMax = 5 * time.Second
)

func TestNativeReadAndWriteTimeouts(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name   string
		limits *http.Server
	}{
		{"read", &http.Server{ReadTimeout: nativeBudget, WriteTimeout: 3 * time.Second, ReadHeaderTimeout: nativeBudget, IdleTimeout: listenerTestMax}},
		{"write", &http.Server{ReadTimeout: 3 * time.Second, WriteTimeout: nativeBudget, ReadHeaderTimeout: nativeBudget, IdleTimeout: listenerTestMax}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			addr := startNativeConstellation(t, sqliteMetadata(t), tt.limits)
			assertNativeQuery(t, addr)
			conn, r := startNativeUpload(t, addr)

			if tt.name == "read" {
				// Keep the body pending. Only the read deadline can prevent the
				// handler from waiting for it until the client gives up.
				body := readNativeResponse(t, r, http.StatusBadRequest)
				if !strings.Contains(body, "i/o timeout") {
					t.Fatalf("want a body read timeout, got %s", body)
				}

				return
			}

			// 100 Continue establishes that dispatch already happened. Let the
			// write budget expire before completing the body, within the read budget.
			waitPastNativeBudget(t)

			if _, err := io.WriteString(conn, nativeQuery); err != nil {
				t.Fatal(err)
			}

			if _, err := r.Peek(1); !errors.Is(err, io.EOF) {
				t.Fatalf("response after the write deadline: got %v, want EOF", err)
			}
		})
	}
}

func TestNativeIdleTimeout(t *testing.T) {
	t.Parallel()

	addr := startNativeConstellation(t, sqliteMetadata(t), &http.Server{
		ReadTimeout:       listenerTestMax,
		WriteTimeout:      listenerTestMax,
		ReadHeaderTimeout: listenerTestMax,
		IdleTimeout:       nativeBudget,
	})

	conn := dialTestListener(t, addr)
	if err := conn.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}

	if _, err := fmt.Fprintf(conn, "GET /healthz HTTP/1.1\r\nHost: %s\r\n\r\n", addr); err != nil {
		t.Fatal(err)
	}

	r := bufio.NewReader(conn)
	readNativeResponse(t, r, http.StatusOK)

	if _, err := r.Peek(1); !errors.Is(err, io.EOF) {
		t.Fatalf("idle keep-alive connection: got %v, want EOF before the read timeout", err)
	}
}

func TestNativeReadAndWriteTimeoutsLeaveSubscriptionOpen(t *testing.T) {
	t.Parallel()

	// Subscription polling uses PostgreSQL's multiplexed query wrapper.
	pool := testdb.NewPostgres(
		t,
		`CREATE TABLE items (id integer PRIMARY KEY)`,
		`INSERT INTO items VALUES (1)`,
	)
	metadataPath := fileMetadata(
		t,
		t.TempDir(),
		"postgres",
		pool.Config().ConnConfig.ConnString(),
		"public",
	)
	addr := startNativeConstellation(
		t,
		metadataPath,
		&http.Server{
			ReadTimeout:       nativeBudget,
			WriteTimeout:      nativeBudget,
			ReadHeaderTimeout: nativeBudget,
			IdleTimeout:       listenerTestMax,
		},
	)
	dialer := websocket.Dialer{
		Subprotocols:     []string{"graphql-transport-ws"},
		HandshakeTimeout: listenerTestMax,
	}

	ws, resp, err := dialer.DialContext(t.Context(), "ws://"+addr+nativePath, nil)
	if resp != nil {
		if closeErr := resp.Body.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	}

	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeNative(t, ws) })

	if err := ws.SetReadDeadline(time.Now().Add(listenerTestMax)); err != nil {
		t.Fatal(err)
	}

	if err := ws.SetWriteDeadline(time.Now().Add(listenerTestMax)); err != nil {
		t.Fatal(err)
	}

	writeNativeFrame(
		t,
		ws,
		`{"type":"connection_init","payload":{"headers":{"x-hasura-admin-secret":"`+nativeAdmin+`"}}}`,
	)
	assertNativeFrame(t, ws, `{"type":"connection_ack"}`)
	waitPastNativeBudget(t)
	writeNativeFrame(
		t,
		ws,
		`{"id":"items","type":"subscribe","payload":{"query":"subscription { items { id } }"}}`,
	)
	assertNativeFrame(t, ws, `{"id":"items","type":"next","payload":`+nativeResult+`}`)
}

func writeNativeFrame(t *testing.T, ws *websocket.Conn, frame string) {
	t.Helper()

	if err := ws.WriteMessage(websocket.TextMessage, []byte(frame)); err != nil {
		t.Fatal(err)
	}
}

func assertNativeFrame(t *testing.T, ws *websocket.Conn, want string) {
	t.Helper()

	kind, msg, err := ws.ReadMessage()
	if err != nil || kind != websocket.TextMessage || string(msg) != want {
		t.Fatalf("WebSocket frame = %d %s (%v); want text %s", kind, msg, err, want)
	}
}

func waitPastNativeBudget(t *testing.T) {
	t.Helper()

	timer := time.NewTimer(2 * nativeBudget)
	defer timer.Stop()

	select {
	case <-timer.C:
	case <-t.Context().Done():
		t.Fatal(t.Context().Err())
	}
}

func startNativeUpload(t *testing.T, addr string) (net.Conn, *bufio.Reader) {
	t.Helper()

	conn := dialTestListener(t, addr)

	if _, err := fmt.Fprintf(conn, "POST %s HTTP/1.1\r\nHost: %s\r\n"+
		"X-Hasura-Admin-Secret: %s\r\nContent-Type: application/json\r\n"+
		"Expect: 100-continue\r\nContent-Length: %d\r\n\r\n", nativePath, addr, nativeAdmin, len(nativeQuery)); err != nil {
		t.Fatal(err)
	}

	r := bufio.NewReader(conn)
	readNativeResponse(t, r, http.StatusContinue)

	return conn, r
}

func dialTestListener(t *testing.T, addr string) net.Conn {
	t.Helper()

	dialer := net.Dialer{Timeout: listenerTestMax}

	conn, err := dialer.DialContext(t.Context(), "tcp", addr)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeNative(t, conn) })

	if err := conn.SetDeadline(time.Now().Add(listenerTestMax)); err != nil {
		t.Fatal(err)
	}

	return conn
}

func assertNativeQuery(t *testing.T, addr string) {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), listenerTestMax)
	defer cancel()

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		"http://"+addr+nativePath,
		strings.NewReader(nativeQuery),
	)
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Set("X-Hasura-Admin-Secret", nativeAdmin)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}

	if body := nativeResponseBody(t, resp, http.StatusOK); body != nativeResult {
		t.Errorf("GraphQL response = %s; want %s", body, nativeResult)
	}
}

func readNativeResponse(t *testing.T, r *bufio.Reader, status int) string {
	t.Helper()

	resp, err := http.ReadResponse(r, nil)
	if err != nil {
		t.Fatal(err)
	}

	return nativeResponseBody(t, resp, status)
}

func nativeResponseBody(t *testing.T, resp *http.Response, status int) string {
	t.Helper()
	defer closeNative(t, resp.Body)

	body, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != status {
		t.Fatalf("response = %d %s (%v); want status %d", resp.StatusCode, body, err, status)
	}

	return strings.TrimSpace(string(body))
}

func closeNative(t *testing.T, resource io.Closer) {
	t.Helper()

	if err := resource.Close(); err != nil {
		t.Error(err)
	}
}

func startNativeConstellation(t *testing.T, metadataPath string, limits *http.Server) string {
	t.Helper()

	def := server.Definition(server.Config{
		MetadataPath: metadataPath, AdminSecret: nativeAdmin,
		JWTSecret:                `{"type":"HS256","key":"test-jwt-secret-32-bytes-long-1234"}`,
		SubscriptionPollInterval: 20 * time.Millisecond, GraphQLRequestBodyLimitBytes: 1024,
		MetadataDatabaseURL: "", Version: "", DevMode: false, EnablePlayground: false,
		CORSAllowedOrigins: nil, HasuraUpstreamURL: "", HasuraProxyRequestBodyLimitBytes: 0,
	})
	addr, _ := runTestListener(t, func(ctx context.Context, logger *slog.Logger) error {
		return runStandaloneTestServer(ctx, logger, limits, def)
	})

	return addr
}

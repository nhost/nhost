package controller

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/nhost/nhost/internal/lib/serve"
	"github.com/nhost/nhost/services/constellation/connector"
	csql "github.com/nhost/nhost/services/constellation/connector/sql"
	"github.com/nhost/nhost/services/constellation/connector/sql/graphql/queries/core"
	"github.com/nhost/nhost/services/constellation/internal/lib/testdb"
	"github.com/nhost/nhost/services/constellation/metadata"
	metadatamock "github.com/nhost/nhost/services/constellation/metadata/mock"
	"github.com/nhost/nhost/services/constellation/subscription"
	"go.uber.org/mock/gomock"
)

const lifecycleTestWait = 2 * time.Second

var errLifecycleSubscriberCount = errors.New("expected one SQLite test subscriber")

// heldSQLitePoll runs the real SQLite executor, but holds the second poll open
// even after cancellation to model a driver that is still unwinding.
type heldSQLitePoll struct {
	csql.Driver

	started    chan struct{}
	cancelled  chan struct{}
	release    chan struct{}
	closed     chan struct{}
	calls      atomic.Int32
	closeCalls atomic.Int32
}

func (d *heldSQLitePoll) ExecuteMultiplexedOperation(
	ctx context.Context, _ string, args []any, logger *slog.Logger,
) ([]core.MultiplexedResult, error) {
	if d.calls.Add(1) == 2 {
		close(d.started)

		select {
		case <-ctx.Done():
			close(d.cancelled)
			<-d.release
		case <-d.release:
		}
	}

	// The production multiplexed SQL wrapper uses PostgreSQL UNNEST.
	// Replace just that query at the driver boundary so the lifecycle test
	// can produce a real SQLite result without a PostgreSQL service.
	ids, ok := args[0].([]string)
	if !ok || len(ids) != 1 {
		return nil, errLifecycleSubscriberCount
	}

	result, err := d.Driver.ExecuteMultiplexedOperation(ctx, `SELECT ?,
		json_object('items', json_group_array(json_object('id', id))) FROM items`,
		[]any{ids[0]}, logger,
	)
	if err != nil {
		return nil, fmt.Errorf("executing SQLite poll: %w", err)
	}

	return result, nil
}

func (d *heldSQLitePoll) Close() {
	if d.closeCalls.Add(1) == 1 {
		d.Driver.Close()
		close(d.closed)
	}
}

// heldSubscriptionStop lets the reload test hold the WebSocket itself after
// its last subscription has been removed and its TCP connection has closed.
type heldSubscriptionStop struct {
	subscription.Handler

	stopped      chan struct{}
	shutdownDone chan struct{}
	release      chan struct{}
}

func (h *heldSubscriptionStop) Stop(ctx context.Context, id string) {
	h.Handler.Stop(ctx, id)
	close(h.stopped)
	<-h.release
}

func (h *heldSubscriptionStop) Shutdown(ctx context.Context) {
	h.Handler.Shutdown(ctx)
	close(h.shutdownDone)
}

func TestNativeSQLiteSubscriptionOwnership(t *testing.T) {
	t.Parallel()

	for _, mode := range []string{"shutdown", "reload"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()

			driver := newHeldSQLitePoll(t)

			releasePoll := sync.OnceFunc(func() { close(driver.release) })
			defer releasePoll()

			ctrl, stop, updates := newLifecycleController(t, driver)

			releaseSocket := sync.OnceFunc(func() { close(stop.release) })
			defer releaseSocket()

			addr, cancel, done := runLifecycleController(t, ctrl)
			ws := subscribeLifecycleSocket(t, addr)
			waitLifecycleEvent(t, driver.started, "second SQLite poll")

			wantCloseCode := 0
			if mode == "reload" {
				updates <- metadata.Update{Metadata: &metadata.Metadata{}, Err: nil}
			} else {
				wantCloseCode = websocket.CloseGoingAway

				cancel()
			}

			assertLifecycleSocketClosed(t, ws, wantCloseCode)
			waitLifecycleEvent(t, stop.stopped, "WebSocket subscription removal")

			if mode == "shutdown" {
				// The runner must let the request finish before calling Close.
				releaseSocket()
			}

			select {
			case <-driver.cancelled:
			case <-driver.closed:
				t.Fatal("connector closed before the held poll was cancelled")
			case <-time.After(lifecycleTestWait):
				t.Fatal("held poll was not cancelled")
			}

			assertLifecycleConnectorOpen(t, driver, "poll was still executing")
			releasePoll()

			if mode == "reload" {
				waitLifecycleEvent(t, stop.shutdownDone, "subscription poller join")
				assertLifecycleConnectorOpen(t, driver, "WebSocket was still unwinding")
				releaseSocket()
			}

			waitLifecycleEvent(t, driver.closed, "connector close")
			cancel()
			waitLifecycleEvent(t, done, "graceful runner exit")

			if got := driver.closeCalls.Load(); got != 1 {
				t.Errorf("connector closed %d times, want 1", got)
			}
		})
	}
}

func newHeldSQLitePoll(t *testing.T) *heldSQLitePoll {
	t.Helper()

	return &heldSQLitePoll{
		Driver: testdb.NewSQLite(t, `CREATE TABLE items (id INTEGER PRIMARY KEY);
			INSERT INTO items VALUES (1);`),
		started: make(chan struct{}), cancelled: make(chan struct{}),
		release: make(chan struct{}), closed: make(chan struct{}),
		calls: atomic.Int32{}, closeCalls: atomic.Int32{},
	}
}

func newLifecycleController(
	t *testing.T, driver *heldSQLitePoll,
) (*Controller, *heldSubscriptionStop, chan<- metadata.Update) {
	t.Helper()

	logger := slog.New(slog.DiscardHandler)

	const pollInterval = 20 * time.Millisecond

	conn, err := csql.NewConnector(t.Context(), driver, &metadata.DatabaseMetadata{
		Name: "default", Kind: "sqlite",
		Tables: []metadata.TableMetadata{{Table: metadata.TableSource{Name: "items"}}},
	}, nil, logger)
	if err != nil {
		t.Fatal(err)
	}

	ctrl, err := NewFromConnectors(
		"lifecycle-admin",
		map[string]connector.Connector{"default": conn},
		nil,
		logger,
	)
	if err != nil {
		t.Fatal(err)
	}

	stop := &heldSubscriptionStop{
		Handler: conn.NewSubscriptionHandler(pollInterval, logger),
		stopped: make(
			chan struct{},
		),
		shutdownDone: make(chan struct{}),
		release:      make(chan struct{}),
	}
	ctrl.state.Load().subHandlers = map[string]subscription.Handler{"default": stop}

	updates := make(chan metadata.Update, 1)
	src := metadatamock.NewMockSource(gomock.NewController(t))
	src.EXPECT().Watch(gomock.Any()).DoAndReturn(func(ctx context.Context) <-chan metadata.Update {
		context.AfterFunc(ctx, func() { close(updates) })
		return updates
	})
	ctrl.source = src

	return ctrl, stop, updates
}

func runLifecycleController(
	t *testing.T,
	ctrl *Controller,
) (string, context.CancelFunc, <-chan struct{}) {
	t.Helper()

	address := make(chan string, 1)
	logger := slog.New(lifecycleListenerLog{Handler: slog.DiscardHandler, address: address})
	router := gin.New()
	router.GET("/v1/graphql", ctrl.HandlerGet)

	def := serve.Definition{
		Name:     "constellation",
		Patterns: []string{"/"},
		Build: func(_ context.Context, _ *slog.Logger) (*serve.Service, error) {
			return &serve.Service{
				Handler: router,
				Background: func(ctx context.Context) error {
					ctrl.WatchMetadata(ctx, logger)
					return nil
				},
				Close: func(ctx context.Context) error {
					ctrl.Close(ctx)
					return nil
				},
			}, nil
		},
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})

	var result error

	go func() {
		result = serve.Run(ctx, &http.Server{Addr: "127.0.0.1:0"}, serve.Options{
			Logger: logger, ShutdownTimeout: 10 * time.Second,
		}, def)

		close(done)
	}()

	t.Cleanup(func() {
		cancel()
		waitLifecycleEvent(t, done, "runner exit")

		if result != nil {
			t.Errorf("Run: %v", result)
		}
	})

	select {
	case addr := <-address:
		return addr, cancel, done
	case <-done:
		t.Fatalf("Run exited before listening: %v", result)
	case <-time.After(lifecycleTestWait):
		t.Fatal("listener did not start")
	}

	return "", cancel, done
}

type lifecycleListenerLog struct {
	slog.Handler

	address chan<- string
}

func (l lifecycleListenerLog) Enabled(context.Context, slog.Level) bool { return true }

func (l lifecycleListenerLog) Handle(_ context.Context, r slog.Record) error {
	if r.Message == "starting server" {
		r.Attrs(func(attr slog.Attr) bool {
			if attr.Key == "address" {
				l.address <- attr.Value.String()
				return false
			}

			return true
		})
	}

	return nil
}

func subscribeLifecycleSocket(t *testing.T, addr string) *websocket.Conn {
	t.Helper()

	dialer := websocket.Dialer{
		Subprotocols: []string{"graphql-transport-ws"}, HandshakeTimeout: lifecycleTestWait,
	}

	ws, resp, err := dialer.DialContext(t.Context(), "ws://"+addr+"/v1/graphql", nil)
	if err != nil {
		if resp != nil {
			if closeErr := resp.Body.Close(); closeErr != nil {
				t.Error(closeErr)
			}
		}

		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := ws.Close(); err != nil {
			t.Error(err)
		}
	})

	if err := ws.SetReadDeadline(time.Now().Add(lifecycleTestWait)); err != nil {
		t.Fatal(err)
	}

	if err := ws.SetWriteDeadline(time.Now().Add(lifecycleTestWait)); err != nil {
		t.Fatal(err)
	}

	exchangeLifecycleFrame(
		t,
		ws,
		`{"type":"connection_init","payload":{"headers":{"x-hasura-admin-secret":"lifecycle-admin"}}}`,
		`{"type":"connection_ack"}`,
	)
	exchangeLifecycleFrame(t, ws,
		`{"id":"items","type":"subscribe","payload":{"query":"subscription { items { id } }"}}`,
		`{"id":"items","type":"next","payload":{"data":{"items":[{"id":1}]}}}`,
	)

	return ws
}

func exchangeLifecycleFrame(t *testing.T, ws *websocket.Conn, request, want string) {
	t.Helper()

	if err := ws.WriteMessage(websocket.TextMessage, []byte(request)); err != nil {
		t.Fatal(err)
	}

	_, data, err := ws.ReadMessage()
	if err != nil || string(data) != want {
		t.Fatalf("WebSocket frame = %s, err = %v; want %s", data, err, want)
	}
}

func assertLifecycleSocketClosed(t *testing.T, ws *websocket.Conn, wantCode int) {
	t.Helper()

	if err := ws.SetReadDeadline(time.Now().Add(lifecycleTestWait)); err != nil {
		t.Fatal(err)
	}

	_, _, err := ws.ReadMessage()
	if err == nil {
		t.Fatal("expected the subscription socket to close")
	}

	if _, ok := errors.AsType[net.Error](err); ok {
		t.Fatal("subscription socket did not close before the client deadline")
	}

	if wantCode != 0 && !websocket.IsCloseError(err, wantCode) {
		t.Errorf("WebSocket shutdown = %v, want close code %d", err, wantCode)
	}
}

func assertLifecycleConnectorOpen(t *testing.T, driver *heldSQLitePoll, why string) {
	t.Helper()

	select {
	case <-driver.closed:
		t.Fatalf("connector closed while %s", why)
	case <-time.After(30 * time.Millisecond):
	}
}

func waitLifecycleEvent(t *testing.T, done <-chan struct{}, what string) {
	t.Helper()

	select {
	case <-done:
	case <-time.After(lifecycleTestWait):
		t.Fatalf("timed out waiting for %s", what)
	}
}

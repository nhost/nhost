package serve

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestRunClosesListenerWhileHandlersDrain(t *testing.T) {
	t.Parallel()

	for _, path := range []string{"/", "/service/"} {
		t.Run("path="+path, func(t *testing.T) {
			t.Parallel()

			server := &http.Server{Addr: "127.0.0.1:0"}
			listenerClosed := make(chan struct{})
			server.RegisterOnShutdown(func() { close(listenerClosed) })

			entered := make(chan context.Context, 1)
			finish := make(chan struct{})
			closed := make(chan struct{})

			unblock := sync.OnceFunc(func() { close(finish) })
			defer unblock()

			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				entered <- r.Context()

				<-finish
				w.WriteHeader(http.StatusNoContent)
			})
			def := serviceWithHooks("test", handler, nil, func(context.Context) error {
				close(closed)

				return nil
			})
			def.Patterns = []string{path}

			run := startHTTPTestServer(t, server, 3*time.Second, def)
			addr := run.addr(t)
			conn := dialHTTP1(t, addr)
			target := path + "work"
			conn.send("GET " + target + " HTTP/1.1\r\nHost: localhost\r\n\r\n")

			requestCtx := waitTest(t, entered, "the handler to start")

			run.cancel()
			waitTest(t, listenerClosed, "the listener to close")
			assertPending(t, closed, "service closed before its handler returned")

			dialer := net.Dialer{Timeout: time.Second}

			peer, err := dialer.DialContext(t.Context(), addr.Network(), addr.String())
			if err == nil {
				closeTestConn(t, peer)
				t.Error("listener accepted a new connection during shutdown")
			}

			if requestCtx.Err() != nil {
				t.Fatal("shutdown canceled the admitted request")
			}

			unblock()
			conn.expectStatus(http.StatusNoContent, time.Second)
			waitTest(t, closed, "Close to run")

			if err := run.wait(t); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestFirstRequestRacesShutdown(t *testing.T) {
	t.Parallel()

	// StateActive gives shutdown and the first admission a common starting point.
	// Signaling from inside the handler would synchronize its registration with shutdown.
	incoming := make(chan struct{})
	server := &http.Server{Addr: "127.0.0.1:0", ConnState: func(_ net.Conn, state http.ConnState) {
		if state == http.StateActive {
			close(incoming)
		}
	}}

	idleClosed := make(chan struct{})

	var serviceClosed atomic.Bool

	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		select {
		case <-idleClosed:
		case <-t.Context().Done():
		}

		if serviceClosed.Load() {
			t.Error("service closed before its handler finished")
		}

		w.WriteHeader(http.StatusNoContent)
	})
	service := serviceWithHooks("service", handler, nil, func(context.Context) error {
		serviceClosed.Store(true)
		return nil
	})
	idle := serviceWithHooks("idle", http.NotFoundHandler(), nil, func(context.Context) error {
		close(idleClosed)
		return nil
	})
	service.Patterns = []string{"/service"}
	idle.Patterns = []string{"/idle"}

	run := startHTTPTestServer(t, server, 3*time.Second, service, idle)
	conn := dialHTTP1(t, run.addr(t))
	conn.send("GET /service HTTP/1.1\r\nHost: localhost\r\n\r\n")
	waitTest(t, incoming, "the first request to reach ConnState")
	run.cancel()

	if err := run.wait(t); err != nil {
		t.Fatal(err)
	}
}

func TestRunDrainsEachServiceIndependently(t *testing.T) {
	t.Parallel()

	ordinaryEntered := make(chan context.Context, 1)
	hijacked := make(chan (<-chan struct{}), 1)
	finishHijack := make(chan struct{})
	finishOrdinary := make(chan struct{})
	workerStopped := make(chan struct{})
	finishWorker := make(chan struct{})
	closed := make(chan string, 2)

	ordinary := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ordinaryEntered <- r.Context()

		select {
		case <-finishOrdinary:
		case <-t.Context().Done():
		}

		w.WriteHeader(http.StatusNoContent)
	})
	upgraded := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		socket := hijackTestConn(t, w)
		if socket == nil {
			return
		}
		defer closeTestConn(t, socket)

		stopping := make(chan struct{})
		defer AfterShutdown(r.Context(), func() { close(stopping) })()

		hijacked <- stopping

		select {
		case <-finishHijack:
		case <-t.Context().Done():
		}
	})
	first := serviceWithHooks("first", ordinary, nil, func(context.Context) error {
		closed <- "first"
		return nil
	})
	second := serviceWithHooks("second", upgraded, func(ctx context.Context) error {
		<-ctx.Done()
		close(workerStopped)

		select {
		case <-finishWorker:
		case <-t.Context().Done():
		}

		return fmt.Errorf("worker interrupted: %w", ctx.Err())
	}, func(context.Context) error {
		closed <- "second"
		return nil
	})

	first.Patterns = []string{"/first"}
	second.Patterns = []string{"/second"}
	run := startTestServer(t, 2*time.Second, first, second)
	addr := run.addr(t)
	plain := dialHTTP1(t, addr)
	upgrade := dialHTTP1(t, addr)

	plain.send("GET /first HTTP/1.1\r\nHost: localhost\r\n\r\n")
	upgrade.send("GET /second HTTP/1.1\r\nHost: localhost\r\n\r\n")

	plainCtx := waitTest(t, ordinaryEntered, "the ordinary handler to start")
	upgradeStopping := waitTest(t, hijacked, "the upgraded handler to hijack the connection")

	run.cancel()
	waitTest(t, upgradeStopping, "the upgraded handler to receive the shutdown signal")

	if plainCtx.Err() != nil {
		t.Fatal("ordinary request canceled at drain start")
	}

	assertPending(t, workerStopped, "worker canceled before hijacker returned")
	assertPending(t, closed, "dependency closed while handler still running")

	close(finishHijack)
	waitTest(t, workerStopped, "the worker to receive cancellation")
	assertPending(t, closed, "dependency closed while worker still running")
	close(finishWorker)

	if got := waitTest(t, closed, "Close to run"); got != "second" {
		t.Fatalf("first close = %q; only the second pipeline can finish so far", got)
	}

	if plainCtx.Err() != nil {
		t.Fatal("second pipeline's close canceled first pipeline's handler")
	}

	close(finishOrdinary)
	plain.expectStatus(http.StatusNoContent, time.Second)

	if got := waitTest(t, closed, "Close to run"); got != "first" {
		t.Fatalf("second close = %q", got)
	}

	if err := run.wait(t); err != nil {
		t.Fatal(err)
	}
}

func TestRunDeadlineClosesConnectionsAndDefersCleanup(t *testing.T) {
	t.Parallel()

	entered := make(chan context.Context, 1)
	workerStopped := make(chan struct{})
	handlerClosed := make(chan struct{})
	workerClosed := make(chan struct{})
	closeStarted := make(chan struct{})
	closeReturned := make(chan struct{})

	release := make(chan struct{})

	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()

	blocked := serviceWithHooks(
		"handler",
		http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			entered <- r.Context()

			<-release
		}),
		nil,
		func(context.Context) error {
			close(handlerClosed)
			return nil
		},
	)
	worker := serviceWithHooks("worker", http.NotFoundHandler(), func(ctx context.Context) error {
		<-ctx.Done()
		close(workerStopped)
		<-release

		return ctx.Err()
	}, func(context.Context) error {
		close(workerClosed)
		return nil
	})
	closing := serviceWithHooks(
		"closing",
		http.NotFoundHandler(),
		nil,
		func(context.Context) error {
			close(closeStarted)
			<-release
			close(closeReturned)

			return nil
		},
	)

	const budget = 200 * time.Millisecond

	blocked.Patterns = []string{"/blocked"}
	worker.Patterns = []string{"/worker"}
	closing.Patterns = []string{"/closing"}
	run := startTestServer(t, budget, blocked, worker, closing)
	conn := dialHTTP1(t, run.addr(t))
	conn.send("GET /blocked HTTP/1.1\r\nHost: localhost\r\n\r\n")

	requestCtx := waitTest(t, entered, "the handler to start")
	started := time.Now()

	run.cancel()
	waitTest(t, workerStopped, "the worker to receive cancellation")
	waitTest(t, closeStarted, "the blocked Close to start")

	if err := run.wait(t); !errors.Is(err, ErrShutdownTimeout) ||
		!errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Run = %v, want timeout", err)
	}

	if elapsed := time.Since(started); elapsed < budget || elapsed > budget+time.Second {
		t.Fatalf("return after %s, want shared %s budget", elapsed, budget)
	}

	waitTest(t, requestCtx.Done(), "the request context to cancel")
	conn.expectPeerClose(time.Now().Add(time.Second))
	assertPending(t, closeReturned, "returned only after Close finished")
	assertPending(t, handlerClosed, "closed while handler was running")
	assertPending(t, workerClosed, "closed while worker was running")
	unblock()
	waitTest(t, closeReturned, "the blocked Close to return")
	waitTest(t, handlerClosed, "the handler resources to close")
	waitTest(t, workerClosed, "the worker resources to close")
}

func TestRunDrainsUnreadBodiesDuringShutdown(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name, extraHeader string
		status            int
	}{
		{"handler rejection", "", http.StatusForbidden},
		{"unsupported expectation", "Expect: unknown\r\n", http.StatusExpectationFailed},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if tt.status != http.StatusForbidden {
					t.Error("the protocol-level 417 reached the handler")
				}

				w.WriteHeader(http.StatusForbidden)
			})
			run := startTestServer(
				t, abandonedBodyWindow+2*time.Second, testDefinition("body", handler),
			)
			conn := dialHTTP1(t, run.addr(t))

			conn.send(
				"POST / HTTP/1.1\r\nHost: localhost\r\nContent-Length: 2\r\n" + tt.extraHeader + "\r\nx",
			)
			conn.expectStatus(tt.status, promptResponse)

			started := time.Now()

			run.cancel()
			conn.expectPeerClose(started.Add(abandonedBodyWindow + time.Second))

			if err := run.wait(t); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func hijackTestConn(t *testing.T, w http.ResponseWriter) net.Conn {
	t.Helper()

	socket, _, err := http.NewResponseController(w).Hijack()
	if err != nil {
		t.Error(err)
		return nil
	}

	return socket
}

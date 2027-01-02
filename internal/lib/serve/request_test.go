package serve_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nhost/nhost/internal/lib/serve"
)

func TestAfterShutdownOutsideRun(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		ctx  func() context.Context
	}{
		{"background", context.Background},
		{"standalone request", httptest.NewRequest(http.MethodGet, "/", nil).Context},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				stop := serve.AfterShutdown(
					tt.ctx(),
					func() { t.Error("callback ran outside Run") },
				)
				if stop() {
					t.Error("stopped a callback outside Run")
				}
			})
		})
	}
}

func TestAfterShutdownDuringRun(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		draining := make(chan struct{})
		serve.AfterShutdown(r.Context(), func() { close(draining) })

		stop := serve.AfterShutdown(r.Context(), func() { t.Error("stopped callback ran") })
		if !stop() {
			t.Error("could not stop callback before shutdown")
		}

		select {
		case <-draining:
			t.Error("callback ran before shutdown")
		default:
		}

		cancel()

		select {
		case <-draining:
			if err := r.Context().Err(); err != nil {
				t.Errorf("request canceled at drain start: %v", err)
			}

			w.WriteHeader(http.StatusNoContent)
		case <-r.Context().Done():
			t.Error("request ended before drain notification")
		}
	})
	addr := runServer(ctx, t, &http.Server{}, nil, route("shutdown", nil, handler))

	req, err := http.NewRequestWithContext(
		t.Context(),
		http.MethodGet,
		"http://"+addr+"/shutdown",
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}

	req.Close = true
	client := http.Client{Timeout: 10 * time.Second}

	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}

	if err := resp.Body.Close(); err != nil {
		t.Error(err)
	}

	if resp.StatusCode != http.StatusNoContent {
		t.Errorf("status = %s", resp.Status)
	}
}

func TestBeforeRouting(t *testing.T) {
	t.Parallel()

	before := func(r *http.Request) {
		if r.RequestURI == "*" {
			t.Error("called BeforeRouting for OPTIONS *")
		}

		r.URL.Path = "/upload"
	}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil || string(body) != "payload" {
			t.Errorf("reading upload: got %q, %v", body, err)
		}

		w.WriteHeader(http.StatusNoContent)
	})
	// With a read timeout, the runner doesn't replace the Connection header. If
	// BeforeRouting ran after the unread-body check, the client would see a close.
	server := &http.Server{ReadTimeout: 5 * time.Second}
	addr := runServer(t.Context(), t, server, before, route("upload", nil, handler))

	tests := []struct {
		method, target, body string
		status               int
	}{
		{http.MethodPost, "/unmatched", "payload", http.StatusNoContent},
		{http.MethodOptions, "*", "", http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.method, func(t *testing.T) {
			t.Parallel()

			req, err := http.NewRequestWithContext(
				t.Context(),
				tt.method,
				"http://"+addr,
				strings.NewReader(tt.body),
			)
			if err != nil {
				t.Fatal(err)
			}

			req.URL.Path = tt.target

			// A shared transport can leave a late dial without a request, delaying shutdown.
			client := http.Client{Transport: &http.Transport{}, Timeout: 5 * time.Second}
			t.Cleanup(client.CloseIdleConnections)

			resp, err := client.Do(req)
			if err != nil {
				t.Fatal(err)
			}

			if err := resp.Body.Close(); err != nil {
				t.Error(err)
			}

			if resp.StatusCode != tt.status || resp.Close {
				t.Errorf(
					"status = %s, close = %t; want %d, keep-alive",
					resp.Status,
					resp.Close,
					tt.status,
				)
			}
		})
	}
}

func TestRunRequestTimeouts(t *testing.T) {
	t.Parallel()

	// Reverse which operation expires, so a missing override or one leaking
	// into the other service changes the observed I/O errors.
	server := &http.Server{ReadTimeout: time.Minute, WriteTimeout: time.Nanosecond}
	override := &serve.RequestTimeouts{Read: time.Nanosecond, Write: 0}

	type result struct{ read, write error }

	tests := []struct {
		name              string
		limits            *serve.RequestTimeouts
		read, write       error
		entered, uploaded chan struct{}
		results           chan result
	}{
		{name: "override", limits: override, read: os.ErrDeadlineExceeded},
		{name: "default", write: os.ErrDeadlineExceeded},
	}

	defs := make([]serve.Definition, 0, len(tests))
	for i := range tests {
		tt := &tests[i]
		tt.entered = make(chan struct{})
		tt.uploaded = make(chan struct{})
		tt.results = make(chan result, 1)
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			close(tt.entered)

			select {
			case <-tt.uploaded:
			case <-t.Context().Done():
				return
			}

			_, readErr := io.ReadFull(r.Body, make([]byte, 1))
			tt.results <- result{readErr, http.NewResponseController(w).Flush()}
		})
		defs = append(defs, route(tt.name, tt.limits, handler))
	}

	addr := runServer(t.Context(), t, server, nil, defs...)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()

			var dialer net.Dialer

			conn, err := dialer.DialContext(ctx, "tcp", addr)
			if err != nil {
				t.Fatal(err)
			}

			defer func() {
				if err := conn.Close(); err != nil {
					t.Error(err)
				}
			}()
			// Keep the byte out of net/http's header buffer so the read must
			// hit the socket, even when the client is faster than the handler.
			if _, err := io.WriteString(
				conn,
				"POST /"+tt.name+" HTTP/1.1\r\nHost: localhost\r\nContent-Length: 1\r\nConnection: close\r\n\r\n",
			); err != nil {
				t.Fatal(err)
			}

			select {
			case <-tt.entered:
			case <-ctx.Done():
				t.Fatal("handler did not start")
			}

			if _, err := io.WriteString(conn, "x"); err != nil {
				t.Fatal(err)
			}

			close(tt.uploaded)

			select {
			case got := <-tt.results:
				if !errors.Is(got.read, tt.read) || !errors.Is(got.write, tt.write) {
					t.Errorf(
						"read/write = %v/%v, want %v/%v",
						got.read,
						got.write,
						tt.read,
						tt.write,
					)
				}
			case <-ctx.Done():
				t.Fatal("handler did not finish I/O")
			}
		})
	}
}

func route(name string, limits *serve.RequestTimeouts, handler http.Handler) serve.Definition {
	return serve.Definition{
		Name:     name,
		Patterns: []string{"/" + name},
		Timeouts: limits,
		Build: func(context.Context, *slog.Logger) (*serve.Service, error) {
			return &serve.Service{Handler: handler, Background: nil, Close: nil}, nil
		},
	}
}

func runServer(
	ctx context.Context,
	t *testing.T,
	server *http.Server,
	before func(*http.Request),
	defs ...serve.Definition,
) string {
	t.Helper()

	server.Addr = "127.0.0.1:0"
	bound := make(chan string, 1)
	logger := slog.New(listenerLog{Handler: slog.DiscardHandler, bound: bound})
	opts := serve.Options{Logger: logger, ShutdownTimeout: 5 * time.Second, BeforeRouting: before}

	done := make(chan error, 1)
	go func() { done <- serve.Run(ctx, server, opts, defs...) }()

	select {
	case addr := <-bound:
		t.Cleanup(func() {
			if err := <-done; err != nil {
				t.Error(err)
			}
		})

		return addr
	case err := <-done:
		t.Fatalf("Run exited before binding: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not report bound address")
	}

	return ""
}

// Run reports the ephemeral port once the loopback listener is bound.
type listenerLog struct {
	slog.Handler

	bound chan<- string
}

func (listenerLog) Enabled(context.Context, slog.Level) bool { return true }

func (l listenerLog) Handle(_ context.Context, rec slog.Record) error {
	if rec.Message == "starting server" {
		rec.Attrs(func(a slog.Attr) bool {
			if a.Key == "address" {
				l.bound <- a.Value.String()
			}

			return true
		})
	}

	return nil
}

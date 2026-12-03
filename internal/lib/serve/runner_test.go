package serve_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptrace"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nhost/nhost/internal/lib/serve"
)

var (
	errTest  = errors.New("test failure")
	errClose = errors.New("close failure")
)

const waitLimit = 3 * time.Second

func options() serve.Options {
	return serve.Options{
		Addr: "127.0.0.1:0", Logger: slog.New(slog.DiscardHandler), ShutdownTimeout: time.Second,
	}
}

func definition(name string, service *serve.Service) serve.Definition {
	return serve.Definition{
		Name:  name,
		Build: func(context.Context, *slog.Logger) (*serve.Service, error) { return service, nil },
	}
}

func receive[T any](t *testing.T, ch <-chan T) T {
	t.Helper()

	select {
	case result := <-ch:
		return result
	case <-time.After(waitLimit):
		t.Fatal("timed out waiting for result")

		var zero T

		return zero
	}
}

func TestRun_ValidatesBeforeBuilding(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		alter func(*serve.Options, []serve.Definition) []serve.Definition
	}{
		{
			"missing logger",
			func(o *serve.Options, ds []serve.Definition) []serve.Definition { o.Logger = nil; return ds },
		},
		{
			"missing budget",
			func(o *serve.Options, ds []serve.Definition) []serve.Definition { o.ShutdownTimeout = 0; return ds },
		},
		{
			"no definitions",
			func(_ *serve.Options, _ []serve.Definition) []serve.Definition { return nil },
		},
		{
			"missing name",
			func(_ *serve.Options, ds []serve.Definition) []serve.Definition { ds[1].Name = ""; return ds },
		},
		{
			"duplicate name",
			func(_ *serve.Options, ds []serve.Definition) []serve.Definition { ds[1].Name = ds[0].Name; return ds },
		},
		{
			"missing build",
			func(_ *serve.Options, ds []serve.Definition) []serve.Definition { ds[1].Build = nil; return ds },
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			opts := options()
			defs := []serve.Definition{
				{Name: "first", Build: func(context.Context, *slog.Logger) (*serve.Service, error) {
					t.Error("built before validating all options and definitions")
					return nil, errTest
				}},
				definition("second", nil),
			}

			defs = tc.alter(&opts, defs)
			if err := serve.Run(t.Context(), opts, defs...); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestRun_RejectsNegativeRequestTimeoutsBeforeBuilding(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		field  string
		limits serve.RequestTimeouts
	}{
		{"Read", serve.RequestTimeouts{Read: -time.Second}},
		{"Write", serve.RequestTimeouts{Write: -time.Second}},
	} {
		t.Run(tc.field, func(t *testing.T) {
			t.Parallel()

			first := serve.Definition{
				Name: "first",
				Build: func(context.Context, *slog.Logger) (*serve.Service, error) {
					t.Error("built before validating request timeouts")

					return nil, errTest
				},
			}
			invalid := definition("invalid", nil)
			invalid.Timeouts = tc.limits

			want := "invalid: " + tc.field + " timeout must not be negative"
			if err := serve.Run(
				t.Context(),
				options(),
				first,
				invalid,
			); err == nil ||
				err.Error() != want {
				t.Errorf("Run = %v; want %q", err, want)
			}
		})
	}
}

// TestRun_Rollback exercises the stopped-before-start path with real loopback bind errors.
func TestRun_Rollback(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		want         error
		handlerCount int
		wantClosed   []string
	}{
		{"build fails", errTest, 1, []string{"second", "first"}},
		{"nil build result", nil, 1, []string{"second", "first"}},
		{"startup cancelled", context.Canceled, 1, []string{"second", "first"}},
		{"no handler", nil, 0, []string{"second", "first"}},
		{"occupied port", syscall.EADDRINUSE, 1, []string{"second", "first"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			testRollback(t, tc.name, tc.want, tc.handlerCount, tc.wantClosed)
		})
	}
}

func TestRun_BuildPanicRollsBackWithinShutdownBudget(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		var logs syncBuffer

		opts := options()
		opts.Logger = slog.New(slog.NewTextHandler(&logs, nil))
		opts.ShutdownTimeout = 30 * time.Second

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		type closeCall struct {
			name     string
			deadline time.Time
			err      error
		}

		closed := make(chan closeCall, 4)

		release := make(chan struct{})
		defer close(release)

		sentinel := new(int)
		wantDeadline := time.Now().Add(opts.ShutdownTimeout)
		closeHook := func(name string) func(context.Context) error {
			return func(ctx context.Context) error {
				if name == "B" {
					want := fmt.Sprintf(
						`level=ERROR msg="build panicked; rolling back earlier services" service=C panic=%v`,
						sentinel,
					)
					if got := logs.String(); !strings.Contains(got, want) {
						t.Errorf(
							"log at entry to first Close = %q; want record containing %q",
							got,
							want,
						)
					}
				}

				deadline, _ := ctx.Deadline()
				closed <- closeCall{name: name, deadline: deadline, err: ctx.Err()}

				if name == "A" {
					// Run must stop waiting at the deadline even if Close is still blocked.
					<-release
				}

				return nil
			}
		}

		defer func() {
			if got := recover(); got != sentinel {
				t.Errorf("recovered panic = %v; want original sentinel %p", got, sentinel)
			}

			order := make([]string, 0, len(closed))
			for range len(closed) {
				call := <-closed
				order = append(order, call.name)

				if call.deadline != wantDeadline || call.err != nil {
					t.Errorf(
						"Close(%s) context: deadline %v, error %v; want live deadline %v",
						call.name,
						call.deadline,
						call.err,
						wantDeadline,
					)
				}
			}

			if want := []string{"B", "A"}; !slices.Equal(order, want) {
				t.Errorf("close order = %v; want exactly %v", order, want)
			} else if now := time.Now(); now != wantDeadline {
				t.Errorf("panic propagated at %v; want shutdown deadline %v", now, wantDeadline)
			}
		}()

		err := serve.Run(ctx, opts,
			definition("A", &serve.Service{Handler: http.NewServeMux(), Close: closeHook("A")}),
			definition("B", &serve.Service{Close: closeHook("B")}),
			serve.Definition{
				Name: "C",
				Build: func(context.Context, *slog.Logger) (*serve.Service, error) {
					cancel()

					panic(sentinel)
				},
			},
		)
		t.Errorf("Run returned %v instead of panicking", err)
	})
}

func TestRun_BuildPanicSurvivesClosePanic(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		var logs syncBuffer

		opts := options()
		opts.Logger = slog.New(slog.NewTextHandler(&logs, nil))

		sentinel := new(int)

		const closePanic = "secondary close panic"

		closed := make(chan string, 4)

		defer func() {
			if got := recover(); got != sentinel {
				t.Errorf("recovered panic = %v; want original sentinel %p", got, sentinel)
			}

			synctest.Wait()

			order := make([]string, 0, len(closed))
			for range len(closed) {
				order = append(order, <-closed)
			}

			if want := []string{"B", "A"}; !slices.Equal(order, want) {
				t.Errorf("close order = %v; want exactly %v", order, want)
			}

			want := `level=ERROR msg="close panicked during build rollback" service=B panic="` +
				closePanic + `"`
			if got := logs.String(); !strings.Contains(got, want) {
				t.Errorf("log = %q; want record containing %q", got, want)
			}
		}()

		err := serve.Run(t.Context(), opts,
			definition("A", &serve.Service{Close: func(context.Context) error {
				closed <- "A"

				return nil
			}}),
			definition("B", &serve.Service{Close: func(context.Context) error {
				closed <- "B"

				panic(closePanic)
			}}),
			serve.Definition{
				Name: "C",
				Build: func(context.Context, *slog.Logger) (*serve.Service, error) {
					panic(sentinel)
				},
			},
		)
		t.Errorf("Run returned %v instead of panicking", err)
	})
}

func testRollback(t *testing.T, mode string, want error, handlerCount int, wantClosed []string) {
	t.Helper()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	opts := options()
	if mode == "occupied port" {
		opts.Addr = occupyPort(t, opts.Addr)
	}

	closed := make(chan string, len(wantClosed))
	defs := rollbackDefinitions(ctx, t, cancel, opts.Logger, mode, handlerCount, closed)

	switch mode {
	case "build fails":
		defs = append(
			defs,
			serve.Definition{
				Name: "broken",
				Build: func(context.Context, *slog.Logger) (*serve.Service, error) {
					return nil, errTest
				},
			},
		)
	case "nil build result":
		defs = append(defs, definition("broken", nil))
	}

	if err := serve.Run(ctx, opts, defs...); err == nil || (want != nil && !errors.Is(err, want)) {
		t.Fatalf("rollback error = %v; want failure wrapping %v", err, want)
	}

	got := make([]string, 0, len(closed))
	for range len(closed) {
		got = append(got, <-closed)
	}

	if !slices.Equal(got, wantClosed) {
		t.Fatalf("close order = %v; want %v", got, wantClosed)
	}
}

func rollbackDefinitions(ctx context.Context, t *testing.T, cancel context.CancelFunc,
	expectedLogger *slog.Logger, mode string, handlerCount int, closed chan<- string,
) []serve.Definition {
	t.Helper()

	defs := make([]serve.Definition, 0, 3)
	for i, name := range []string{"first", "second"} {
		defs = append(
			defs,
			serve.Definition{
				Name: name,
				Build: func(got context.Context, logger *slog.Logger) (*serve.Service, error) {
					if got != ctx || logger != expectedLogger {
						t.Error("Build did not receive the original context and logger")
					}

					if mode == "startup cancelled" && i == 1 {
						cancel()
					}

					service := &serve.Service{
						Background: func(context.Context) error { t.Error("worker started during rollback"); return nil },
						Close: func(shutdownCtx context.Context) error {
							if shutdownCtx.Err() != nil {
								t.Errorf("rollback context is expired: %v", shutdownCtx.Err())
							}

							closed <- name

							return nil
						},
					}
					if i < handlerCount {
						service.Handler = http.NewServeMux()
					}

					return service, nil
				},
			},
		)
	}

	return defs
}

// TestRun_InvalidMountsRunNoBuilders checks that statically invalid,
// duplicate and overlapping mount paths are rejected before any Build runs.
func TestRun_InvalidMountsRunNoBuilders(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name, firstMount, secondMount, want string
	}{
		{"relative", "/a", "b", `second: invalid mount path "b"`},
		{"unclean", "/a", "/b/../c", `second: invalid mount path "/b/../c"`},
		{"trailing slash", "/a", "/b/", `second: invalid mount path "/b/"`},
		{"root", "/a", "/", `second: invalid mount path "/"`},
		{"pattern", "/a", "/{b}", `second: invalid mount path "/{b}"`},
		{"whitespace", "/a", "/b c", `second: invalid mount path "/b c"`},
		{
			"duplicate",
			"/a",
			"/a",
			`second: duplicate or overlapping mount path "/a" conflicts with first at "/a"`,
		},
		{"nested", "/a", "/a/b", `second: duplicate or overlapping mount path "/a/b"`},
		{"inverse nested", "/a/b", "/a", `second: duplicate or overlapping mount path "/a"`},
		{"first invalid", "a", "/b", `first: invalid mount path "a"`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var builds atomic.Int32

			build := func(context.Context, *slog.Logger) (*serve.Service, error) {
				builds.Add(1)

				return &serve.Service{Handler: http.NewServeMux()}, nil
			}
			defs := []serve.Definition{
				serve.Mount(tc.firstMount, serve.Definition{Name: "first", Build: build}),
				serve.Mount(tc.secondMount, serve.Definition{Name: "second", Build: build}),
			}

			err := serve.Run(t.Context(), options(), defs...)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Run = %v; want error containing %q", err, tc.want)
			}

			if n := builds.Load(); n != 0 {
				t.Errorf("%d builders ran; want none for a statically invalid mount", n)
			}
		})
	}
}

// TestRun_MountRollback covers mount rules that depend on what Build returns.
// Both services are built, then closed in reverse order.
func TestRun_MountRollback(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		firstMount    string
		secondMount   string
		secondHandler bool
		want          string
	}{
		{"background only", "/a", "/b", false, `second: mount path requires a handler "/b"`},
		{
			"missing",
			"/a",
			"",
			true,
			`second: explicit mount path required with multiple handlers (got "")`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ctx, cancel := context.WithTimeout(t.Context(), waitLimit)
			defer cancel()

			opts := options()
			closed := make(chan string, 2)

			handlerCount := 1
			if tc.secondHandler {
				handlerCount++
			}

			defs := rollbackDefinitions(ctx, t, cancel, opts.Logger, "", handlerCount, closed)
			defs[0] = serve.Mount(tc.firstMount, defs[0])
			defs[1] = serve.Mount(tc.secondMount, defs[1])

			if err := serve.Run(
				ctx,
				opts,
				defs...); err == nil ||
				!strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Run = %v; want error containing %q", err, tc.want)
			}

			if got := []string{
				receive(t, closed),
				receive(t, closed),
			}; !slices.Equal(
				got,
				[]string{"second", "first"},
			) {
				t.Fatalf("close order = %v; want second, first", got)
			}
		})
	}
}

func TestRun_Mounts(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	opts := options()

	var config net.ListenConfig

	listener, err := config.Listen(ctx, "tcp", opts.Addr)
	if err != nil {
		cancel()
		t.Fatal(err)
	}

	opts.Addr = listener.Addr().String()
	if err := listener.Close(); err != nil {
		cancel()
		t.Fatal(err)
	}

	mounted := func(name, path string) serve.Definition {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Service", name)
			w.Header().Set("X-Path", r.URL.Path)
			w.Header().Set("X-Raw-Path", r.URL.RawPath)
			w.WriteHeader(http.StatusNoContent)
		})

		return serve.Mount(path, definition(name, &serve.Service{Handler: handler}))
	}

	started := make(chan struct{})

	result := make(chan error, 1)
	go func() {
		result <- serve.Run(ctx, opts,
			mounted("first", "/a"),
			mounted("second", "/ab"),
			definition("worker", &serve.Service{Background: func(ctx context.Context) error {
				close(started)
				<-ctx.Done()

				return ctx.Err()
			}}),
		)
	}()

	t.Cleanup(func() {
		cancel()

		if err := receive(t, result); err != nil {
			t.Errorf("Run failed: %v", err)
		}
	})

	receive(t, started) // Workers start after Run binds the listener.

	client := &http.Client{
		Timeout:       waitLimit,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	t.Cleanup(client.CloseIdleConnections)

	tests := []struct {
		path     string
		status   int
		service  string
		stripped string
		rawPath  string
	}{
		{"/a/v1/x", http.StatusNoContent, "first", "/v1/x", ""},
		{"/ab/v1/x", http.StatusNoContent, "second", "/v1/x", ""},
		{"/ab/v1%2Fx", http.StatusNoContent, "second", "/v1/x", "/v1%2Fx"},
		{"/a", http.StatusNoContent, "first", "/", ""},
		{"/outside", http.StatusNotFound, "", "", ""},
	}
	for _, tc := range tests {
		t.Run(tc.path, func(t *testing.T) {
			t.Parallel()

			status, headers := getMount(t, client, "http://"+opts.Addr+tc.path)
			if status != tc.status {
				t.Errorf("status = %d; want %d", status, tc.status)
			}

			got := [3]string{
				headers.Get("X-Service"),
				headers.Get("X-Path"),
				headers.Get("X-Raw-Path"),
			}
			if want := [3]string{tc.service, tc.stripped, tc.rawPath}; got != want {
				t.Errorf("service, path, raw path = %q; want %q", got, want)
			}
		})
	}
}

const (
	requestLimit = 120 * time.Millisecond
	pastLimit    = 2 * requestLimit
)

func runMountedTimeouts(
	t *testing.T, limits serve.RequestTimeouts, capped, unlimited http.Handler,
) (*http.Client, string) {
	t.Helper()

	opts := options()

	var cfg net.ListenConfig

	listener, err := cfg.Listen(t.Context(), "tcp", opts.Addr)
	if err != nil {
		t.Fatal(err)
	}

	opts.Addr = listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}

	started := make(chan struct{})
	limited := serve.Mount("/capped", definition("capped", &serve.Service{
		Handler: capped,
		Background: func(ctx context.Context) error {
			close(started)
			<-ctx.Done()

			return ctx.Err()
		},
	}))
	limited.Timeouts = limits
	unbounded := serve.Mount(
		"/unlimited",
		definition("unlimited", &serve.Service{Handler: unlimited}),
	)

	ctx, cancel := context.WithCancel(t.Context())

	result := make(chan error, 1)
	go func() { result <- serve.Run(ctx, opts, limited, unbounded) }()

	t.Cleanup(func() {
		cancel()

		if err := receive(t, result); err != nil {
			t.Errorf("Run failed: %v", err)
		}
	})

	receive(t, started) // The runner has bound the listener before starting workers.

	client := &http.Client{Transport: &http.Transport{}, Timeout: waitLimit}
	t.Cleanup(client.CloseIdleConnections)

	return client, "http://" + opts.Addr
}

func TestRun_MountedTimeouts_Upload(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		path string
		want error
	}{
		{"/capped", os.ErrDeadlineExceeded},
		{"/unlimited", nil},
	} {
		t.Run(tc.path, func(t *testing.T) {
			t.Parallel()

			firstRead := make(chan struct{})
			readResult := make(chan error, 1)
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				err := readPacedUpload(r, firstRead)
				readResult <- err

				if err != nil {
					http.Error(w, "reading upload failed", http.StatusRequestTimeout)

					return
				}

				w.WriteHeader(http.StatusOK)
			})
			client, url := runMountedTimeouts(
				t,
				serve.RequestTimeouts{Read: requestLimit},
				handler,
				handler,
			)
			req := pacedUpload(t.Context(), t, url+tc.path, firstRead)

			resp, err := client.Do(req)
			if tc.want == nil {
				assertTimeoutResponse(t, resp, err, http.StatusOK, "", nil)
			} else if err == nil {
				// The capped connection may close while the client is still uploading.
				// The handler's read error, not the client result, proves the timeout.
				assertTimeoutResponse(
					t,
					resp,
					nil,
					http.StatusRequestTimeout,
					"reading upload failed\n",
					nil,
				)
			}

			receive(t, firstRead)

			if got := receive(t, readResult); !errors.Is(got, tc.want) {
				t.Errorf("handler body read = %v; want %v", got, tc.want)
			}
		})
	}
}

func pacedUpload(
	ctx context.Context,
	t *testing.T,
	url string,
	firstRead <-chan struct{},
) *http.Request {
	t.Helper()

	reader, writer := io.Pipe()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, reader)
	if err != nil {
		t.Fatal(err)
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		defer func() {
			if err := writer.Close(); err != nil {
				t.Error(err)
			}
		}()

		if _, err := io.WriteString(writer, "a"); err != nil {
			return // The HTTP client closed the pipe.
		}

		select {
		case <-firstRead:
		case <-ctx.Done():
			return
		}

		select {
		case <-time.After(pastLimit):
			if _, err := io.WriteString(
				writer,
				"b",
			); err != nil &&
				!errors.Is(err, io.ErrClosedPipe) {
				t.Error(err)
			}
		case <-ctx.Done():
		}
	}()

	t.Cleanup(func() {
		if err := reader.Close(); err != nil {
			t.Error(err)
		}

		receive(t, done)
	})

	return req
}

func readPacedUpload(r *http.Request, firstRead chan<- struct{}) error {
	var first [1]byte
	if _, err := io.ReadFull(r.Body, first[:]); err != nil {
		return fmt.Errorf("reading first chunk: %w", err)
	}

	if first[0] != 'a' || r.ContentLength != -1 {
		return fmt.Errorf("unexpected first chunk (%q, length %d): %w",
			first, r.ContentLength, errTest)
	}

	close(firstRead)

	rest, err := io.ReadAll(r.Body)
	if err != nil {
		return fmt.Errorf("reading remaining chunks: %w", err)
	}

	if string(rest) != "b" {
		return fmt.Errorf("unexpected remaining chunks %q: %w", rest, errTest)
	}

	return nil
}

func TestRun_MountedTimeouts_Stream(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		path    string
		body    string
		flush   error
		readErr error
	}{
		{"/capped", "first\n", os.ErrDeadlineExceeded, io.ErrUnexpectedEOF},
		{"/unlimited", "first\nlast\n", nil, nil},
	} {
		t.Run(tc.path, func(t *testing.T) {
			t.Parallel()

			flushResult := make(chan error, 1)
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				flushResult <- streamPastDeadline(t, w, r)
			})
			client, url := runMountedTimeouts(
				t,
				serve.RequestTimeouts{Write: requestLimit},
				handler,
				handler,
			)
			resp, err := client.Get(url + tc.path)
			assertTimeoutResponse(t, resp, err, http.StatusOK, tc.body, tc.readErr)

			if got := receive(t, flushResult); !errors.Is(got, tc.flush) {
				t.Errorf("late flush = %v; want %v", got, tc.flush)
			}
		})
	}
}

func streamPastDeadline(t *testing.T, w http.ResponseWriter, r *http.Request) error {
	t.Helper()

	if _, ok := w.(http.Flusher); !ok {
		t.Error("response writer does not implement http.Flusher")
	}

	controller := http.NewResponseController(w)
	if _, err := io.WriteString(w, "first\n"); err != nil {
		return fmt.Errorf("writing first chunk: %w", err)
	}

	if err := controller.Flush(); err != nil {
		t.Errorf("first flush: %v", err)

		return fmt.Errorf("flushing first chunk: %w", err)
	}

	select {
	case <-time.After(pastLimit):
	case <-r.Context().Done():
		return fmt.Errorf("waiting to flush last chunk: %w", r.Context().Err())
	}

	// Past the deadline either the final write or the flush can report it.
	if _, err := io.WriteString(w, "last\n"); err != nil {
		return fmt.Errorf("writing last chunk: %w", err)
	}

	if err := controller.Flush(); err != nil {
		return fmt.Errorf("flushing last chunk: %w", err)
	}

	return nil
}

func TestRun_MountedTimeouts_BodylessGet(t *testing.T) {
	t.Parallel()

	result := make(chan error, 1)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(pastLimit):
		case <-r.Context().Done():
		}

		result <- r.Context().Err()

		w.WriteHeader(http.StatusOK)
	})
	client, url := runMountedTimeouts(
		t,
		serve.RequestTimeouts{Read: requestLimit},
		handler,
		http.NewServeMux(),
	)
	resp, err := client.Get(url + "/capped")
	assertTimeoutResponse(t, resp, err, http.StatusOK, "", nil)

	if err := receive(t, result); err != nil {
		t.Errorf("bodyless request context cancelled: %v", err)
	}
}

func TestRun_MountedTimeouts_ReusedConnection(t *testing.T) {
	t.Parallel()

	firstRead := make(chan struct{})
	streamResult := make(chan error, 1)
	capped := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.Copy(io.Discard, r.Body); err != nil {
			t.Errorf("reading short upload: %v", err)
			http.Error(w, "reading short upload failed", http.StatusRequestTimeout)

			return
		}

		if _, err := io.WriteString(w, "accepted"); err != nil {
			t.Errorf("writing short upload response: %v", err)
		}
	})
	unlimited := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := readPacedUpload(r, firstRead); err != nil {
			streamResult <- err

			http.Error(w, "reading paced upload failed", http.StatusRequestTimeout)

			return
		}

		streamResult <- streamPastDeadline(t, w, r)
	})
	limits := serve.RequestTimeouts{Read: requestLimit, Write: requestLimit}
	client, url := runMountedTimeouts(t, limits, capped, unlimited)
	resp, err := client.Post(url+"/capped", "text/plain", strings.NewReader("short upload"))
	assertTimeoutResponse(t, resp, err, http.StatusOK, "accepted", nil)

	var reused atomic.Bool

	ctx := httptrace.WithClientTrace(t.Context(), &httptrace.ClientTrace{
		GotConn: func(info httptrace.GotConnInfo) { reused.Store(info.Reused) },
	})
	req := pacedUpload(ctx, t, url+"/unlimited", firstRead)
	resp, err = client.Do(req)
	assertTimeoutResponse(t, resp, err, http.StatusOK, "first\nlast\n", nil)

	if !reused.Load() {
		t.Error("second request did not reuse the first request's connection")
	}

	if err := receive(t, streamResult); err != nil {
		t.Errorf("unlimited upload and stream: %v", err)
	}
}

func assertTimeoutResponse(
	t *testing.T, resp *http.Response, err error, status int, body string, wantReadErr error,
) {
	t.Helper()

	if err != nil {
		t.Fatal(err)
	}

	got, readErr := io.ReadAll(resp.Body)
	if err := resp.Body.Close(); err != nil {
		t.Error(err)
	}

	if resp.StatusCode != status || string(got) != body || !errors.Is(readErr, wantReadErr) {
		t.Errorf("response = %d, %q, %v; want %d, %q, %v",
			resp.StatusCode, got, readErr, status, body, wantReadErr)
	}
}

func getMount(t *testing.T, client *http.Client, url string) (int, http.Header) {
	t.Helper()

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}

	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := io.Copy(io.Discard, resp.Body); err != nil {
		t.Error(err)
	}

	if err := resp.Body.Close(); err != nil {
		t.Error(err)
	}

	return resp.StatusCode, resp.Header
}

func occupyPort(t *testing.T, addr string) string {
	t.Helper()

	var config net.ListenConfig

	listener, err := config.Listen(t.Context(), "tcp", addr)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := listener.Close(); err != nil {
			t.Error(err)
		}
	})

	return listener.Addr().String()
}

func TestRun_WorkerExit(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		result error
	}{
		{"clean", nil}, {"unexpected", errTest}, {"independent cancellation", context.Canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ctx, cancel := context.WithTimeout(t.Context(), waitLimit)
			defer cancel()

			var closeCalls atomic.Int32

			service := &serve.Service{
				Handler:    http.NewServeMux(),
				Background: func(context.Context) error { return tc.result },
				Close: func(context.Context) error {
					closeCalls.Add(1)

					if tc.result != nil {
						return errClose
					}

					return nil
				},
			}

			err := serve.Run(ctx, options(), definition("test worker", service))
			if ctx.Err() != nil || closeCalls.Load() != 1 || !errors.Is(err, tc.result) ||
				(tc.result != nil && (!errors.Is(err, errClose) || !strings.Contains(err.Error(), "test worker"))) {
				t.Fatalf(
					"Run = %v, %d closes, caller context = %v",
					err,
					closeCalls.Load(),
					ctx.Err(),
				)
			}
		})
	}
}

func TestRun_WorkerExitAfterCancellation(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		result func(error) error
		want   error
	}{
		{"plain cancellation", func(err error) error { return err }, nil},
		{
			"wrapped cancellation",
			func(err error) error { return fmt.Errorf("stopping: %w", err) },
			nil,
		},
		{"joined cancellation", func(err error) error {
			return errors.Join(err, fmt.Errorf("stopping: %w", err))
		}, nil},
		{"joined failure", func(err error) error { return errors.Join(err, errTest) }, errTest},
		{"wrapped cancellation alongside failure", func(err error) error {
			return errors.Join(fmt.Errorf("stopping: %w", err), errTest)
		}, errTest},
		{"nested failure", func(err error) error {
			return errors.Join(err, fmt.Errorf("stopping: %w", errors.Join(errTest, err)))
		}, errTest},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			started := make(chan struct{})
			service := &serve.Service{
				Handler: http.NewServeMux(),
				Background: func(ctx context.Context) error {
					close(started)
					<-ctx.Done()

					return tc.result(ctx.Err())
				},
			}

			const name = "test worker"

			result := make(chan error, 1)
			go func() { result <- serve.Run(ctx, options(), definition(name, service)) }()

			receive(t, started)
			cancel()

			err := receive(t, result)
			if !errors.Is(err, tc.want) {
				t.Fatalf("Run = %v; want %v", err, tc.want)
			}

			if tc.want != nil &&
				(!errors.Is(err, context.Canceled) || !strings.Contains(err.Error(), name)) {
				t.Errorf("Run = %v; want cancellation preserved and worker %q named", err, name)
			}
		})
	}
}

func TestRun_ClosesLateWorkerOnce(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	opts := options()
	opts.ShutdownTimeout = 120 * time.Millisecond
	started := make(chan struct{})
	cancelled := make(chan struct{})
	release := make(chan struct{})

	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()

	lateClosed := make(chan lateCloseObservation, 2)

	type observation struct {
		name     string
		deadline time.Time
		err      error
	}

	eligible := make(chan observation, 2)
	closeHook := func(name string) func(context.Context) error {
		return func(ctx context.Context) error {
			deadline, _ := ctx.Deadline()
			eligible <- observation{name: name, deadline: deadline, err: ctx.Err()}

			return nil
		}
	}

	result := make(chan error, 1)
	go func() {
		result <- serve.Run(ctx, opts,
			definition("first", &serve.Service{Handler: http.NewServeMux(), Close: closeHook("first")}),
			definition("stuck", &serve.Service{
				Background: func(ctx context.Context) error {
					close(started)
					<-ctx.Done()
					close(cancelled)
					<-release

					return ctx.Err()
				},
				Close: func(ctx context.Context) error {
					deadline, ok := ctx.Deadline()
					lateClosed <- lateCloseObservation{done: ctx.Done(), remaining: time.Until(deadline), hasDeadline: ok, err: ctx.Err()}

					return nil
				},
			}),
			definition("last", &serve.Service{Close: closeHook("last")}),
		)
	}()

	receive(t, started)

	start := time.Now()

	cancel()
	receive(t, cancelled)

	err := receive(t, result)
	if elapsed := time.Since(
		start,
	); elapsed < opts.ShutdownTimeout ||
		elapsed > 5*opts.ShutdownTimeout {
		t.Errorf("Run returned after %s; expected near %s", elapsed, opts.ShutdownTimeout)
	}

	if !errors.Is(err, context.DeadlineExceeded) ||
		!strings.Contains(err.Error(), "background for stuck") {
		t.Fatalf("Run = %v; want timeout naming stuck background", err)
	}

	select {
	case <-lateClosed:
		t.Fatal("stuck service closed before its worker returned")
	default:
	}

	// An expired deadline still dispatches both hooks in reverse order.
	// Once dispatched, their goroutines can observe the deadline in either order.
	last := strings.Index(err.Error(), "closing last:")

	first := strings.Index(err.Error(), "closing first:")
	if last < 0 || first <= last {
		t.Errorf("Run = %v; want expired closes reported in reverse order", err)
	}

	one, two := receive(t, eligible), receive(t, eligible)
	if one.name == two.name || one.deadline != two.deadline ||
		!errors.Is(
			one.err,
			context.DeadlineExceeded,
		) || !errors.Is(two.err, context.DeadlineExceeded) {
		t.Errorf("eligible closes = %+v and %+v; want both on the same expired context", one, two)
	}

	unblock()
	assertLateClose(t, lateClosed, opts.ShutdownTimeout)
}

type lateCloseObservation struct {
	done        <-chan struct{}
	remaining   time.Duration
	hasDeadline bool
	err         error
}

func assertLateClose(t *testing.T, lateClosed <-chan lateCloseObservation, timeout time.Duration) {
	t.Helper()

	got := receive(t, lateClosed)
	if !got.hasDeadline || got.err != nil || got.remaining <= 0 || got.remaining > timeout {
		t.Errorf(
			"late Close had %s remaining (deadline present: %t), context error = %v",
			got.remaining,
			got.hasDeadline,
			got.err,
		)
	}

	receive(t, got.done)

	select {
	case <-lateClosed:
		t.Fatal("late Close ran twice")
	case <-time.After(20 * time.Millisecond):
	}
}

func TestRun_CloseTimeoutDoesNotResetDeadline(t *testing.T) {
	t.Parallel()

	opts := options()
	opts.ShutdownTimeout = 100 * time.Millisecond
	deadline := make(chan time.Time, 1)
	laterCtx := make(chan context.Context, 1)

	release := make(chan struct{})
	defer close(release)

	err := serve.Run(t.Context(), opts,
		definition("later", &serve.Service{
			Handler:    http.NewServeMux(),
			Background: func(context.Context) error { return nil },
			Close:      func(ctx context.Context) error { laterCtx <- ctx; return nil },
		}),
		definition("blocking close", &serve.Service{Close: func(ctx context.Context) error {
			end, _ := ctx.Deadline()
			deadline <- end

			<-release

			return nil
		}}),
	)
	if !errors.Is(err, context.DeadlineExceeded) ||
		!strings.Contains(err.Error(), "closing blocking close") {
		t.Fatalf("Run = %v; want named Close timeout", err)
	}

	ctx := receive(t, laterCtx)
	if end, _ := ctx.Deadline(); end != receive(t, deadline) ||
		!errors.Is(ctx.Err(), context.DeadlineExceeded) {
		t.Errorf(
			"later close did not receive the original expired deadline: %v, %v",
			end,
			ctx.Err(),
		)
	}
}

// syncBuffer is a log sink that is safe for concurrent writes and reads.
type syncBuffer struct {
	mu  sync.Mutex
	buf strings.Builder
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.Write(p) //nolint:wrapcheck // strings.Builder never fails.
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.String()
}

func TestRun_LogsBoundAddressAndRoutineStop(t *testing.T) {
	t.Parallel()

	var logs syncBuffer

	opts := options()
	opts.Logger = slog.New(slog.NewTextHandler(&logs, nil))

	started := make(chan struct{})
	ctx, cancel := context.WithCancel(t.Context())

	result := make(chan error, 1)
	go func() {
		result <- serve.Run(ctx, opts, definition("logged", &serve.Service{
			Handler: http.NewServeMux(),
			Background: func(ctx context.Context) error {
				close(started)
				<-ctx.Done()

				return ctx.Err()
			},
		}))
	}()

	receive(t, started)
	cancel()

	if err := receive(t, result); err != nil {
		t.Fatalf("Run = %v", err)
	}

	out := logs.String()
	if strings.Contains(out, "address=127.0.0.1:0 ") ||
		!strings.Contains(out, "address=127.0.0.1:") {
		t.Errorf("starting log does not show the bound port:\n%s", out)
	}

	if !strings.Contains(out, `level=INFO msg="shutting down server"`) ||
		strings.Contains(out, "level=WARN") {
		t.Errorf("routine shutdown logged a warning:\n%s", out)
	}

	if !strings.Contains(out, `level=INFO msg="server stopped"`) ||
		strings.Contains(out, "Server closed") {
		t.Errorf("normal shutdown is not logged as routine:\n%s", out)
	}
}

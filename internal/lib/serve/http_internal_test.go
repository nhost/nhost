package serve

import (
	"bytes"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestRunRoutesServicesOnOneConnection(t *testing.T) {
	t.Parallel()

	patterns := []string{"/auth/", "/storage/", "/graphql/", "/"}
	definitions := make([]Definition, 0, len(patterns))

	for _, path := range patterns {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != path+"version" {
				t.Errorf("%s handler received %q", path, r.URL.Path)
			}

			w.WriteHeader(http.StatusNoContent)
		})

		def := testDefinition("route:"+path, handler)
		def.Patterns = []string{path}
		definitions = append(definitions, def)
	}

	run := startTestServer(t, time.Second, definitions...)
	conn := dialHTTP1(t, run.addr(t))

	for _, path := range patterns {
		conn.send("GET " + path + "version HTTP/1.1\r\nHost: localhost\r\n\r\n")
		conn.expectStatus(http.StatusNoContent, time.Second)
	}
}

func TestServeMuxPreservesEscapedPathsAndPathValues(t *testing.T) {
	t.Parallel()

	const pattern = "GET /files/{id}"

	handler := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path != "/files/a/b" || !strings.HasSuffix(req.URL.RawPath, "/a%2Fb") ||
			req.RequestURI != req.URL.RawPath+"?x=y" || req.Header.Get("X-Forwarded-Prefix") != "/other" {
			t.Errorf("request path, query or prefix changed: %s, %s, %q",
				req.URL, req.RequestURI, req.Header.Get("X-Forwarded-Prefix"))
		}

		if req.Pattern != pattern || req.PathValue("id") != "a/b" {
			t.Errorf(
				"pattern = %q, id = %q, want %q and %q",
				req.Pattern,
				req.PathValue("id"),
				pattern,
				"a/b",
			)
		}

		w.WriteHeader(http.StatusNoContent)
	})
	routes, _ := testRoute(t, &http.Server{ReadTimeout: time.Second}, handler, "/files/", pattern)

	for _, tt := range []struct {
		url      string
		body     string
		status   int
		location string
	}{
		{"/files?x=y", "", http.StatusTemporaryRedirect, "/files/?x=y"},
		{"/files/a%2Fb?x=y", "", http.StatusNoContent, ""},
		{"/%66iles/a%2Fb?x=y", "body", http.StatusNoContent, ""},
		{"/files%2Fa/b?x=y", "", http.StatusNotFound, ""},
		{"/files//a%2Fb?x=y", "", http.StatusTemporaryRedirect, "/files/a%2Fb?x=y"},
		{"/files/./a%2Fb?x=y", "", http.StatusTemporaryRedirect, "/files/a%2Fb?x=y"},
	} {
		t.Run(tt.url, func(t *testing.T) {
			t.Parallel()

			req := httptest.NewRequest(http.MethodGet, tt.url, strings.NewReader(tt.body))
			req.Header.Set("X-Forwarded-Prefix", "/other")

			res := httptest.NewRecorder()
			routes.ServeHTTP(res, req)

			if res.Code != tt.status {
				t.Errorf("status = %d, want %d", res.Code, tt.status)
			}

			if got := res.Header().Get("Location"); got != tt.location {
				t.Errorf("Location = %q, want %q", got, tt.location)
			}
		})
	}
}

func TestDrainRejectsServiceRequestsAndPreservesMuxResponses(t *testing.T) {
	t.Parallel()

	server := &http.Server{ReadTimeout: time.Second}
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	routes, stopAdmission := testRoute(t, server, handler, "/storage", "/storage/")

	requests := []struct {
		method, url string
		running     int
		draining    int
	}{
		{http.MethodGet, "http://localhost/healthz", http.StatusNotFound, http.StatusNotFound},
		{http.MethodGet, "http://localhost/readyz", http.StatusNotFound, http.StatusNotFound},
		{
			http.MethodGet,
			"http://storage.example.test/v1/version",
			http.StatusNotFound,
			http.StatusNotFound,
		},
		{
			http.MethodGet,
			"http://any.example.test/storage/version",
			http.StatusNoContent,
			http.StatusServiceUnavailable,
		},
		{
			http.MethodGet,
			"http://localhost/storage",
			http.StatusNoContent,
			http.StatusServiceUnavailable,
		},
		{
			http.MethodGet,
			"http://localhost/storage/version",
			http.StatusNoContent,
			http.StatusServiceUnavailable,
		},
		{
			http.MethodGet,
			"http://localhost/storage//version",
			http.StatusTemporaryRedirect,
			http.StatusTemporaryRedirect,
		},
		{http.MethodOptions, "*", http.StatusOK, http.StatusOK},
	}

	for _, draining := range []bool{false, true} {
		if draining {
			stopAdmission()
		}

		for _, tc := range requests {
			want := tc.running
			if draining {
				want = tc.draining
			}

			res := httptest.NewRecorder()
			routes.ServeHTTP(res, httptest.NewRequest(tc.method, tc.url, nil))

			if res.Code != want {
				t.Errorf("%s %s while draining=%t returned %d, want %d",
					tc.method, tc.url, draining, res.Code, want)
			}
		}
	}
}

func TestServeMuxRedirectsToCleanPaths(t *testing.T) {
	t.Parallel()

	for _, pattern := range []string{"/", "/auth/"} {
		t.Run("pattern="+pattern, func(t *testing.T) {
			t.Parallel()

			routes, _ := testRoute(t, &http.Server{}, http.NotFoundHandler(), pattern)
			res := httptest.NewRecorder()
			raw := httptest.NewRequest(http.MethodGet, pattern+"/v1/./version?x=y", nil)
			routes.ServeHTTP(res, raw)

			want := pattern + "v1/version?x=y"
			if location := res.Header().
				Get("Location"); res.Code != http.StatusTemporaryRedirect ||
				location != want {
				t.Errorf("GET %s returned %d %q, want 307 %q", raw.URL, res.Code, location, want)
			}
		})
	}
}

var errTestDeadline = errors.New("test deadline rejected")

type deadlineTestWriter struct {
	*httptest.ResponseRecorder

	onRead            func(time.Time)
	readErr, writeErr error
}

func (w deadlineTestWriter) SetReadDeadline(deadline time.Time) error {
	if w.onRead != nil {
		w.onRead(deadline)
	}

	return w.readErr
}

func (w deadlineTestWriter) SetWriteDeadline(time.Time) error { return w.writeErr }

func (w deadlineTestWriter) EnableFullDuplex() error { return nil }

func TestDeadlineSetupErrorSkipsServiceHandler(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name              string
		readErr, writeErr error
	}{
		{"write", nil, errTestDeadline},
		{"read", errTestDeadline, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			called := false
			next := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true })

			var logs bytes.Buffer

			logger := slog.New(slog.NewTextHandler(&logs, nil)).With("service", "test")
			handler := requestHandler(
				next,
				RequestTimeouts{Read: time.Second, Write: time.Second},
				RequestTimeouts{},
				logger,
				time.Second,
			)
			recorder := httptest.NewRecorder()
			writer := deadlineTestWriter{
				ResponseRecorder: recorder,
				readErr:          tt.readErr,
				writeErr:         tt.writeErr,
			}
			request := httptest.NewRequest(http.MethodPost, "/", strings.NewReader("test"))
			handler.ServeHTTP(writer, request)

			if recorder.Code != http.StatusInternalServerError || called {
				t.Errorf(
					"status = %d, handler ran = %t; want 500 without calling handler",
					recorder.Code,
					called,
				)
			}

			if output := logs.String(); strings.Count(output, "applying request deadlines") != 1 ||
				!strings.Contains(output, "setting "+tt.name+" deadline") ||
				!strings.Contains(output, errTestDeadline.Error()) ||
				!strings.Contains(output, "service=test") {
				t.Errorf(
					"expected one deadline failure naming its operation, cause and service, got %q",
					output,
				)
			}
		})
	}
}

func TestReadDeadlineSkipsRequestsWithoutBodies(t *testing.T) {
	t.Parallel()

	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	for _, tc := range []struct {
		name, method string
		limits       RequestTimeouts
	}{
		{"GET with read deadline", http.MethodGet, RequestTimeouts{Read: time.Second}},
		{"HEAD with read deadline", http.MethodHead, RequestTimeouts{Read: time.Second}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			handler := requestHandler(next, RequestTimeouts{}, tc.limits,
				slog.New(slog.DiscardHandler), time.Second)
			writer := deadlineTestWriter{
				ResponseRecorder: httptest.NewRecorder(),
				readErr:          errTestDeadline,
			}
			handler.ServeHTTP(writer, httptest.NewRequest(tc.method, "/files", nil))

			if writer.Code != http.StatusNoContent {
				t.Errorf("status = %d, want 204 without setting a read deadline", writer.Code)
			}
		})
	}
}

func TestUnlimitedReadOverridesNativeDeadline(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		for _, major := range []int{1, 2} {
			var deadlines []time.Time

			writer := deadlineTestWriter{
				ResponseRecorder: httptest.NewRecorder(),
				onRead:           func(value time.Time) { deadlines = append(deadlines, value) },
			}
			next := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				time.Sleep(time.Second)

				if _, err := io.ReadFull(r.Body, make([]byte, 1)); err != nil {
					t.Fatal(err)
				}
			})
			handler := requestHandler(next, RequestTimeouts{Read: time.Minute},
				RequestTimeouts{}, slog.New(slog.DiscardHandler), abandonedBodyWindow)
			req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader("x"))
			req.ProtoMajor = major
			handler.ServeHTTP(writer, req)

			want := []time.Time{{}}
			if major == 1 {
				// The remaining body drain has a deadline after the handler returns.
				want = append(want, time.Now().Add(abandonedBodyWindow))
			}

			if !slices.Equal(deadlines, want) {
				t.Errorf("HTTP/%d read deadlines = %v, want %v", major, deadlines, want)
			}
		}
	})
}

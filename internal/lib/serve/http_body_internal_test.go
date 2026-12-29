package serve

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
	"os"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/gin-gonic/gin"
	"github.com/nhost/nhost/internal/lib/oapi"
	oapimw "github.com/nhost/nhost/internal/lib/oapi/middleware"
)

const promptResponse = controlBodyWindow / 2

// These controls isolate what net/http does before the runner adds body deadlines.
func TestNetHTTPUnreadBodyBehavior(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name       string
		fullDuplex bool
		header     string
		status     int
	}{
		{name: "default response waits for the body"},
		{name: "full duplex sends the response but leaves the connection open", fullDuplex: true, status: http.StatusForbidden},
		{name: "unsupported expectation bypasses the handler", header: "Expect: unknown\r\n", status: http.StatusExpectationFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				server := httptest.NewTestServer(
					t,
					http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
						if tc.status == http.StatusExpectationFailed {
							t.Error("unsupported Expect reached the handler")
						}

						if tc.fullDuplex {
							if err := http.NewResponseController(w).EnableFullDuplex(); err != nil {
								t.Error(err)
							}
						}

						w.WriteHeader(http.StatusForbidden)
					}),
				)
				client := dialTestHTTP1(t, server)
				client.send(
					"POST / HTTP/1.1\r\nHost: localhost\r\nContent-Length: 2\r\n" + tc.header + "\r\nx",
				)

				if tc.status != 0 {
					client.expectStatus(tc.status, promptResponse)
				}

				client.expectSilence(time.Second)
			})
		})
	}
}

func (c *http1Client) expectClosingResponse(want int, within time.Duration) {
	c.t.Helper()

	resp := c.readResponse(within)
	if resp.StatusCode != want || !resp.Close {
		c.t.Errorf("status = %d, close = %t, want %d and close", resp.StatusCode, resp.Close, want)
	}

	if err := resp.Body.Close(); err != nil {
		c.t.Fatalf("closing response body: %v", err)
	}
}

func TestHTTP1EarlyResponsesBoundUnreadBodies(t *testing.T) {
	t.Parallel()

	const (
		smallBody    = "Content-Length: 40\r\n"
		continueBody = smallBody + "Expect: 100-continue\r\n"
	)

	for _, tc := range []struct {
		name, headers, partialBody     string
		flush, largeWrite, readOneByte bool
	}{
		{name: "small fixed length", headers: smallBody, partialBody: "abc"},
		{name: "large fixed length", headers: "Content-Length: 300000\r\n", partialBody: "abc"},
		{name: "unfinished chunk", headers: "Transfer-Encoding: chunked\r\n", partialBody: "4\r\nx"},
		{name: "flush before reading", headers: smallBody, partialBody: "abc", flush: true},
		{name: "response larger than the write buffer", headers: smallBody, partialBody: "abc", largeWrite: true},
		{name: "continue without reading", headers: continueBody},
		{name: "continue after reading one byte", headers: continueBody, partialBody: "a", readOneByte: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				next := rejectUnreadBody(t, tc.readOneByte, tc.flush, tc.largeWrite)
				client := dialTestHTTP1(t, newRoutingTestServer(t, next, "/"))
				headers := "POST / HTTP/1.1\r\nHost: localhost\r\n" + tc.headers + "\r\n"

				if tc.readOneByte {
					client.send(headers)
					client.expectStatus(http.StatusContinue, promptResponse)

					headers = ""
				}

				started := time.Now()

				client.send(headers + tc.partialBody)
				client.expectClosingResponse(http.StatusForbidden, promptResponse)
				client.expectPeerClose(started.Add(abandonedBodyWindow + time.Second))
			})
		})
	}
}

func rejectUnreadBody(t *testing.T, readOneByte, flush, largeWrite bool) http.Handler {
	t.Helper()

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if readOneByte {
			if _, err := io.CopyN(io.Discard, r.Body, 1); err != nil {
				t.Error(err)
			}
		}

		w.WriteHeader(http.StatusForbidden)

		if flush {
			if err := http.NewResponseController(w).Flush(); err != nil {
				t.Error(err)
			}
		}

		if largeWrite {
			if _, err := io.WriteString(w, strings.Repeat("x", 4096)); err != nil {
				t.Error(err)
			}
		}
	})
}

func TestHTTP1GeneralOptionsBoundsUnreadBody(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		next := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			t.Error("OPTIONS * reached the service handler")
		})
		client := dialTestHTTP1(t, newRoutingTestServer(t, next, "/"))
		started := time.Now()

		client.send("OPTIONS * HTTP/1.1\r\nHost: localhost\r\nContent-Length: 40\r\n\r\nabc")
		client.expectClosingResponse(http.StatusOK, promptResponse)
		client.expectPeerClose(started.Add(2 * controlBodyWindow))
	})
}

func TestHTTP1MuxResponsesBoundUnreadBodies(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name, requestLine string
		status            int
	}{
		{"redirect to slash", "GET /files", http.StatusTemporaryRedirect},
		{"unknown path", "POST /missing", http.StatusNotFound},
		{"wrong method", "POST /files/id", http.StatusMethodNotAllowed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				next := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
					t.Error("mux response reached the service handler")
				})
				client := dialTestHTTP1(t, newRoutingTestServer(t, next, "GET /files/"))
				started := time.Now()

				client.send(
					tc.requestLine + " HTTP/1.1\r\nHost: localhost\r\nContent-Length: 40\r\n\r\na",
				)

				resp := client.readResponse(promptResponse)
				defer resp.Body.Close()

				if resp.StatusCode != tc.status || !resp.Close {
					t.Errorf(
						"status = %d, close = %t, want %d and close",
						resp.StatusCode,
						resp.Close,
						tc.status,
					)
				}

				deadline := started.Add(2 * controlBodyWindow)
				client.setReadDeadline(deadline)

				if _, err := io.Copy(io.Discard, resp.Body); err != nil {
					t.Fatal(err)
				}

				client.expectPeerClose(deadline)
			})
		})
	}
}

func TestHTTP1SlowUploadKeepsConnectionReusable(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPost {
				n, err := io.Copy(io.Discard, r.Body)
				if err != nil || n != 3 {
					t.Errorf("upload read = %d, %v", n, err)
				}
			} else if r.Context().Err() != nil {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}

			w.WriteHeader(http.StatusNoContent)
		})
		client := dialTestHTTP1(t, newRoutingTestServer(t, next, "/"))
		pause := abandonedBodyWindow + time.Second

		client.send("POST /upload HTTP/1.1\r\nHost: localhost\r\nContent-Length: 3\r\n\r\na")
		client.expectSilence(pause)
		client.send("b")
		client.expectSilence(pause)
		client.send("c")
		client.expectStatus(http.StatusNoContent, promptResponse)

		// The completed upload must not leave a deadline on the connection.
		client.expectSilence(pause)
		client.send("OPTIONS * HTTP/1.1\r\nHost: localhost\r\n\r\n")
		client.expectStatus(http.StatusOK, promptResponse)

		// Block net/http's final flush past the drain window. A read deadline
		// here would cancel the connection context inherited by the GET.
		conn, ok := client.conn.(interface{ SetReadBufferSize(size int) })
		if !ok {
			t.Fatal("expected an in-memory connection with a configurable read buffer")
		}

		conn.SetReadBufferSize(0)
		client.send(
			"POST /upload HTTP/1.1\r\nHost: localhost\r\nTransfer-Encoding: chunked\r\n\r\n3\r\nabc\r\n0\r\n\r\n",
		)
		synctest.Sleep(pause)
		conn.SetReadBufferSize(-1)
		client.expectStatus(http.StatusNoContent, promptResponse)
		client.send("GET / HTTP/1.1\r\nHost: localhost\r\n\r\n")
		client.expectStatus(http.StatusNoContent, promptResponse)
	})
}

func TestHTTP1ResponseClosesOrKeepsConnection(t *testing.T) {
	t.Parallel()

	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/reject":
			w.WriteHeader(http.StatusForbidden)
		case "/implicit":
			return
		case "/duplex":
			// Race the response with the read that reaches EOF.
			if _, err := io.CopyN(io.Discard, r.Body, r.ContentLength-1); err != nil {
				t.Error(err)
			}

			var wg sync.WaitGroup

			wg.Go(func() {
				w.WriteHeader(http.StatusNoContent)

				if err := http.NewResponseController(w).Flush(); err != nil {
					t.Error(err)
				}
			})

			if _, err := io.Copy(io.Discard, r.Body); err != nil {
				t.Error(err)
			}

			wg.Wait()
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	})
	addr := startTestServer(t, testWait, testDefinition("upload", next)).addr(t)

	for _, tc := range []struct {
		path, upload string
		status       int
	}{
		{"reject", "1048576\r\n\r\nx", http.StatusForbidden},
		{"implicit", "1048576\r\n\r\nx", http.StatusOK},
		{"duplex", "2\r\n\r\nxx", http.StatusNoContent},
	} {
		t.Run(tc.path, func(t *testing.T) {
			t.Parallel()

			client := dialHTTP1(t, addr)
			client.send(
				"POST /" + tc.path + " HTTP/1.1\r\nHost: localhost\r\nContent-Length: " + tc.upload,
			)

			resp := client.readResponse(testWait)
			if err := resp.Body.Close(); err != nil {
				t.Fatal(err)
			}

			if resp.StatusCode != tc.status {
				t.Errorf("status = %d, want %d", resp.StatusCode, tc.status)
			}

			if !resp.Close {
				t.Log("no Connection: close; expecting a follow-up on the same connection")
				client.send("GET / HTTP/1.1\r\nHost: localhost\r\n\r\n")
				client.expectStatus(http.StatusNoContent, testWait)
			}
		})
	}
}

func TestHTTP1HandlerCloseAfterUpload(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if _, err := io.Copy(io.Discard, r.Body); err != nil {
				t.Error(err)
			}

			w.Header().Set("Connection", "close")
			w.WriteHeader(http.StatusNoContent)
		})
		client := dialTestHTTP1(t, newRoutingTestServer(t, next, "/"))
		client.send("POST / HTTP/1.1\r\nHost: localhost\r\nContent-Length: 1\r\n\r\nx")
		client.expectClosingResponse(http.StatusNoContent, promptResponse)
	})
}

func TestHTTP1ShortUploadAnnouncesClose(t *testing.T) {
	t.Parallel()

	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.Copy(io.Discard, r.Body); !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Errorf("short upload: got %v, want unexpected EOF", err)
		}

		// A retry sees EOF even though the upload was cut short.
		if _, err := r.Body.Read(make([]byte, 1)); err != io.EOF {
			t.Errorf("retry: got %v, want EOF", err)
		}

		w.WriteHeader(http.StatusBadRequest)
	})
	run := startTestServer(t, testWait, testDefinition("upload", next))
	client := dialHTTP1(t, run.addr(t))

	conn, ok := client.conn.(*net.TCPConn)
	if !ok {
		t.Fatal("expected a TCP connection")
	}

	client.send("POST / HTTP/1.1\r\nHost: localhost\r\nContent-Length: 2\r\n\r\nx")

	if err := conn.CloseWrite(); err != nil {
		t.Fatal(err)
	}

	client.expectClosingResponse(http.StatusBadRequest, testWait)
}

func TestMultipartSpillFilesAreRemoved(t *testing.T) { //nolint:tparallel // TMPDIR is process-wide.
	t.Setenv("TMPDIR", t.TempDir())

	for _, tc := range []struct {
		name, path, route string
		disconnect        bool
	}{
		{name: "service path", path: "/storage/", route: "/storage/files"},
		{name: "service path then disconnected", path: "/storage/", route: "/storage/files", disconnect: true},
		{name: "standalone", path: "/", route: "/files"},
	} {
		t.Run(
			tc.name,
			func(t *testing.T) {
				t.Parallel()

				synctest.Test(t, func(t *testing.T) {
					filename := make(chan string, 1)
					handler := multipartSpillHandler(t, tc.route, filename, tc.disconnect)
					server := newRoutingTestServer(t, handler, tc.path)

					ctx, cancel := context.WithCancel(t.Context())
					defer cancel()

					req := newMultipartRequest(ctx, t, tc.route)
					client := server.Client()

					result := make(chan error, 1)
					go func() {
						resp, err := client.Do(req)
						if err != nil {
							result <- err
							return
						}

						if resp.StatusCode != http.StatusNoContent {
							t.Errorf("upload status = %d, want 204", resp.StatusCode)
						}

						result <- resp.Body.Close()
					}()

					file := waitTest(t, filename, "the multipart spill filename")

					if tc.disconnect {
						cancel()
					}

					err := waitTest(t, result, "the upload to finish")
					if tc.disconnect && !errors.Is(err, context.Canceled) ||
						!tc.disconnect && err != nil {
						t.Fatalf("upload error = %v, canceled = %t", err, tc.disconnect)
					}

					synctest.Wait()

					if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
						t.Errorf("multipart file after handler returned: %v; want removed", err)
					}
				})
			},
		)
	}
}

func multipartSpillHandler(
	t *testing.T,
	route string,
	filename chan<- string,
	disconnect bool,
) http.Handler {
	t.Helper()

	router, _, err := oapi.NewRouter(
		&openapi3.T{Paths: openapi3.NewPaths()}, "", nil,
		oapimw.CORSOptions{}, slog.New(slog.DiscardHandler),
	)
	if err != nil {
		t.Fatal(err)
	}

	router.POST(route, gin.WrapH(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != route || r.URL.RawQuery != "same=1" {
			t.Errorf("wrong request destination %q", r.URL.String())
		}

		if err := r.ParseMultipartForm(1); err != nil {
			t.Error(err)
			return
		}

		handle, err := r.MultipartForm.File["file"][0].Open()
		if err != nil {
			t.Error(err)
			return
		}
		defer handle.Close()

		diskFile, ok := handle.(*os.File)
		if !ok {
			t.Errorf("expected a disk file, got %T", handle)
			return
		}

		filename <- diskFile.Name()

		if disconnect {
			<-r.Context().Done()
			return
		}

		w.WriteHeader(http.StatusNoContent)
	})))

	return router
}

func newMultipartRequest(ctx context.Context, t *testing.T, path string) *http.Request {
	t.Helper()

	var data bytes.Buffer

	form := multipart.NewWriter(&data)

	part, err := form.CreateFormFile("file", "spill.txt")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := io.WriteString(part, strings.Repeat("sample body\n", 1000)); err != nil {
		t.Fatal(err)
	}

	if err := form.Close(); err != nil {
		t.Fatal(err)
	}

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		"http://localhost"+path+"?same=1",
		&data,
	)
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Set("Content-Type", form.FormDataContentType())

	return req
}

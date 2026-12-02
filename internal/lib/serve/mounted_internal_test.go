package serve

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptrace"
	"net/textproto"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

// mountedTestRouter is a real Gin router with its default trailing-slash
// redirects. Unmatched paths report what the handler saw.
func mountedTestRouter() http.Handler {
	router := gin.New()
	router.GET("/v1/files/:id", func(c *gin.Context) {
		c.String(http.StatusOK, "file %s", c.Param("id"))
	})
	router.GET("/v1/version", func(c *gin.Context) {
		c.String(http.StatusOK, "version %s", c.Request.URL.RawQuery)
	})
	router.POST("/v1/upload", func(c *gin.Context) {
		body, err := io.ReadAll(c.Request.Body)
		if err != nil {
			c.String(http.StatusBadRequest, "%v", err)

			return
		}

		c.String(http.StatusOK, "upload %s", body)
	})
	router.GET("/external", func(c *gin.Context) {
		c.Redirect(http.StatusMovedPermanently, "https://example.com/v1/version")
	})
	router.GET("/auth", func(c *gin.Context) {
		c.Redirect(http.StatusMovedPermanently, "/signin")
	})
	// An intentional case-only redirect is not a trailing-slash correction.
	router.GET("/Docs", func(c *gin.Context) {
		c.Redirect(http.StatusMovedPermanently, "/docs")
	})
	router.NoRoute(func(c *gin.Context) {
		c.String(http.StatusOK, "path=%s raw=%s", c.Request.URL.Path, c.Request.URL.RawPath)
	})

	return router
}

// serveForTest serves services with the runner's real server configuration on
// a test-owned loopback listener.
func serveForTest(t *testing.T, services []builtService) string {
	t.Helper()

	server, err := newServer(
		Options{Logger: slog.New(slog.DiscardHandler), ReadHeaderTimeout: testWait},
		services,
		time.Minute,
	)
	if err != nil {
		t.Fatal(err)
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

	return "http://" + listener.Addr().String()
}

func mountedService(name, mount string, handler http.Handler) builtService {
	return builtService{name: name, mountPath: mount, service: &Service{Handler: handler}}
}

func noFollowClient(t *testing.T) *http.Client {
	t.Helper()

	client := &http.Client{
		Transport:     &http.Transport{},
		Timeout:       testWait,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	t.Cleanup(client.CloseIdleConnections)

	return client
}

type mountedResponse struct {
	status   int
	location string
	body     string
}

func mountedRequest(t *testing.T, client *http.Client, method, url, body string) mountedResponse {
	t.Helper()

	req, err := http.NewRequestWithContext(t.Context(), method, url, strings.NewReader(body))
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

	got, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}

	return mountedResponse{resp.StatusCode, resp.Header.Get("Location"), string(got)}
}

func TestMountedRedirects(t *testing.T) {
	t.Parallel()

	mounts := []string{"/storage", "/svc.v2_x", "/a%b"}

	services := make([]builtService, 0, len(mounts))
	for i, mount := range mounts {
		services = append(
			services,
			mountedService(fmt.Sprint("svc", i), mount, mountedTestRouter()),
		)
	}

	base := serveForTest(t, services)
	client := noFollowClient(t)

	for _, mount := range mounts {
		escaped := (&url.URL{Path: mount}).EscapedPath()

		t.Run(mount, func(t *testing.T) {
			t.Parallel()

			// GET trailing-slash correction keeps the mount, query and 301.
			got := mountedRequest(
				t,
				client,
				http.MethodGet,
				base+escaped+"/v1/version/?q=1&r=2",
				"",
			)
			if want := escaped + "/v1/version?q=1&r=2"; got.status != http.StatusMovedPermanently ||
				got.location != want {
				t.Fatalf("GET redirect = %d %q; want 301 %q", got.status, got.location, want)
			}

			if followed := mountedRequest(
				t,
				client,
				http.MethodGet,
				base+got.location,
				"",
			); followed.status != http.StatusOK ||
				followed.body != "version q=1&r=2" {
				t.Errorf(
					"following redirect = %d %q; want the handler",
					followed.status,
					followed.body,
				)
			}

			// Gin re-escapes the path in its Location; the mount is still kept.
			got = mountedRequest(
				t,
				client,
				http.MethodGet,
				base+escaped+"/v1/files/report(1).pdf/",
				"",
			)
			if want := escaped + "/v1/files/report%281%29.pdf"; got.status != http.StatusMovedPermanently ||
				got.location != want {
				t.Fatalf(
					"re-escaped GET redirect = %d %q; want 301 %q",
					got.status,
					got.location,
					want,
				)
			}

			// POST correction keeps 307, so the method and body survive.
			got = mountedRequest(t, client, http.MethodPost, base+escaped+"/v1/upload/", "data")
			if want := escaped + "/v1/upload"; got.status != http.StatusTemporaryRedirect ||
				got.location != want {
				t.Fatalf("POST redirect = %d %q; want 307 %q", got.status, got.location, want)
			}

			if followed := mountedRequest(
				t,
				client,
				http.MethodPost,
				base+got.location,
				"data",
			); followed.body != "upload data" {
				t.Errorf(
					"following POST redirect = %d %q; want upload data",
					followed.status,
					followed.body,
				)
			}

			// Deliberate redirects to other places are untouched.
			for path, want := range map[string]string{
				"/external": "https://example.com/v1/version",
				"/auth":     "/signin",
				"/Docs":     "/docs",
			} {
				if got := mountedRequest(
					t,
					client,
					http.MethodGet,
					base+escaped+path,
					"",
				); got.location != want {
					t.Errorf(
						"%s redirect Location = %q; want %q unchanged",
						path,
						got.location,
						want,
					)
				}
			}
		})
	}
}

func TestStandaloneRedirectUnchanged(t *testing.T) {
	t.Parallel()

	base := serveForTest(
		t,
		[]builtService{{name: "root", service: &Service{Handler: mountedTestRouter()}}},
	)

	got := mountedRequest(t, noFollowClient(t), http.MethodGet, base+"/v1/version/?q=1", "")
	if got.status != http.StatusMovedPermanently || got.location != "/v1/version?q=1" {
		t.Errorf("standalone redirect = %d %q; want 301 /v1/version?q=1", got.status, got.location)
	}
}

func TestMountedEscapedPaths(t *testing.T) {
	t.Parallel()

	base := serveForTest(t, []builtService{
		mountedService("escaped", "/a%b", mountedTestRouter()),
		mountedService("plain", "/a", mountedTestRouter()),
	})
	client := noFollowClient(t)

	for _, tc := range []struct {
		path   string
		status int
		body   string
	}{
		{"/a%25b/x%2Fy", http.StatusOK, "path=/x/y raw=/x%2Fy"},
		{"/a%25b", http.StatusOK, "path=/ raw="},
		{"/a/x%2Fy", http.StatusOK, "path=/x/y raw=/x%2Fy"},
		// A non-canonical spelling of a mount is not stripped.
		{"/%61/x", http.StatusNotFound, "404 page not found\n"},
	} {
		got := mountedRequest(t, client, http.MethodGet, base+tc.path, "")
		if got.status != tc.status || got.body != tc.body {
			t.Errorf("%s = %d %q; want %d %q", tc.path, got.status, got.body, tc.status, tc.body)
		}
	}
}

func TestMountedWriterTransport(t *testing.T) {
	t.Parallel()

	base := serveForTest(t, []builtService{
		mountedService(
			"hijack",
			"/hijack",
			http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				hijacker, ok := w.(http.Hijacker)
				if !ok {
					http.Error(w, "not a hijacker", http.StatusInternalServerError)

					return
				}

				conn, rw, err := hijacker.Hijack()
				if err != nil {
					t.Error(err)

					return
				}

				defer conn.Close()

				_, _ = rw.WriteString(
					"HTTP/1.1 200 OK\r\nContent-Length: 8\r\nConnection: close\r\n\r\nhijacked",
				)
				_ = rw.Flush()
			}),
		),
		mountedService(
			"copy",
			"/copy",
			http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if _, ok := w.(io.ReaderFrom); !ok {
					t.Error("mounted writer does not implement io.ReaderFrom")
				}

				_, _ = io.Copy(w, strings.NewReader("copied"))
			}),
		),
	})
	client := noFollowClient(t)

	for path, want := range map[string]string{"/hijack": "hijacked", "/copy": "copied"} {
		if got := mountedRequest(
			t,
			client,
			http.MethodGet,
			base+path,
			"",
		); got.status != http.StatusOK ||
			got.body != want {
			t.Errorf("%s = %d %q; want 200 %q", path, got.status, got.body, want)
		}
	}
}

func TestMountedLocationRule(t *testing.T) {
	t.Parallel()

	request := requestTarget{path: "/v1/version/", rawQuery: "q=1"}
	for _, tc := range []struct {
		name, location, want string
		request              requestTarget
	}{
		{"removed slash", "/v1/version?q=1", "/m/v1/version?q=1", request},
		{
			"added slash", "/v1/version/", "/m/v1/version/",
			requestTarget{path: "/v1/version"},
		},
		{
			"empty query kept", "/v1/version?", "/m/v1/version?",
			requestTarget{path: "/v1/version/", forceQuery: true},
		},
		{"empty query dropped", "/v1/version", "", requestTarget{path: "/v1/version/", forceQuery: true}},
		{"case only", "/V1/Version/?q=1", "", request},
		{"case and slash", "/V1/Version?q=1", "", request},
		{"changed query", "/v1/version?q=2", "", request},
		{"dropped query", "/v1/version", "", request},
		{"other path", "/signin?q=1", "", request},
		{"same path", "/v1/version/?q=1", "", request},
		{"two slashes", "/v1?q=1", "", requestTarget{path: "/v1//", rawQuery: "q=1"}},
		{
			"re-escaped path", "/f/report%281%29.pdf", "/m/f/report%281%29.pdf",
			requestTarget{path: "/f/report(1).pdf/"},
		},
		{"re-escaped hex case", "/f/a%2A", "/m/f/a%2A", requestTarget{path: "/f/a%2a/"}},
		{"encoded case differs", "/f/A", "", requestTarget{path: "/f/%61/"}},
		{"absolute URL", "https://example.com/v1/version?q=1", "", request},
		{"network path", "//example.com/v1/version?q=1", "", request},
		{"root to network path", "//", "", requestTarget{path: "/"}},
		{"literal backslash for %5C", "/a\\b", "", requestTarget{path: "/a%5Cb/"}},
		{"literal fragment for %23", "/a#b", "", requestTarget{path: "/a%23b/"}},
		{
			"backslash in query", `/v1/version?q=a\b`, `/m/v1/version?q=a\b`,
			requestTarget{path: "/v1/version/", rawQuery: `q=a\b`},
		},
		{"fragment", "/v1/version?q=1#top", "", request},
		{"encoded separator kept", "/a%2Fb", "/m/a%2Fb", requestTarget{path: "/a%2Fb/"}},
		{"encoded separator decoded", "/a/b", "", requestTarget{path: "/a%2Fb/"}},
	} {
		got, ok := mountedLocation(tc.location, "/m", tc.request)
		if got != tc.want || ok != (tc.want != "") {
			t.Errorf(
				"%s: mountedLocation(%q) = %q, %t; want %q",
				tc.name,
				tc.location,
				got,
				ok,
				tc.want,
			)
		}
	}
}

// TestMountedRedirectEncodedSeparator checks over HTTP that a correction
// keeping an encoded "/" is rebased and one that decodes it is not.
func TestMountedRedirectEncodedSeparator(t *testing.T) {
	t.Parallel()

	base := serveForTest(t, []builtService{mountedService("enc", "/m",
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			target := r.URL.EscapedPath()
			if r.URL.Query().Has("decoded") {
				target = r.URL.Path
			}

			w.Header().Set("Location", strings.TrimSuffix(target, "/")+"?"+r.URL.RawQuery)
			w.WriteHeader(http.StatusMovedPermanently)
		}),
	)})
	client := noFollowClient(t)

	for query, want := range map[string]string{
		"escaped": "/m/a%2Fb?escaped",
		"decoded": "/a/b?decoded",
	} {
		got := mountedRequest(t, client, http.MethodGet, base+"/m/a%2Fb/?"+query, "")
		if got.status != http.StatusMovedPermanently || got.location != want {
			t.Errorf("%s redirect = %d %q; want 301 %q", query, got.status, got.location, want)
		}
	}
}

// requestCountingEarlyHints sends a GET and counts the 103 responses before
// the final one.
func requestCountingEarlyHints(
	t *testing.T, client *http.Client, url string,
) (mountedResponse, int) {
	t.Helper()

	var early atomic.Int32

	ctx := httptrace.WithClientTrace(t.Context(), &httptrace.ClientTrace{
		Got1xxResponse: func(code int, _ textproto.MIMEHeader) error {
			if code == http.StatusEarlyHints {
				early.Add(1)
			}

			return nil
		},
	})

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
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

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}

	return mountedResponse{resp.StatusCode, resp.Header.Get("Location"), string(body)},
		int(early.Load())
}

// TestMountedRedirectCommitment checks over HTTP that net/http, not the
// mounted writer, decides whether a redirect can still change the response,
// and that the handler's own Location is restored after the status is sent.
func TestMountedRedirectCommitment(t *testing.T) {
	t.Parallel()

	base := serveForTest(t, []builtService{mountedService("late", "/m",
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if _, ok := w.(interface{ Unwrap() http.ResponseWriter }); !ok {
				t.Error("mounted writer does not expose Unwrap for http.ResponseController")
			}

			location := strings.TrimSuffix(r.URL.Path, "/")
			w.Header().Set("Location", location)

			switch r.URL.Path {
			case "/early/":
				w.WriteHeader(http.StatusEarlyHints)
			case "/body/":
				_, _ = io.WriteString(w, "body")
			case "/flush/":
				if err := http.NewResponseController(w).Flush(); err != nil {
					t.Error(err)
				}
			}

			w.WriteHeader(http.StatusMovedPermanently)

			if got := w.Header().Get("Location"); got != location {
				t.Errorf("%s: handler Location after WriteHeader = %q; want %q restored",
					r.URL.Path, got, location)
			}
		}),
	)})
	client := noFollowClient(t)

	for _, tc := range []struct {
		path     string
		status   int
		location string
		body     string
		early    int
	}{
		// A 103 does not commit the response, so the 301 is still rebased.
		{"/early/", http.StatusMovedPermanently, "/m/early", "", 1},
		{"/plain/", http.StatusMovedPermanently, "/m/plain", "", 0},
		// Body output or a flush commits a 200; the late 301 changes nothing.
		{"/body/", http.StatusOK, "/body", "body", 0},
		{"/flush/", http.StatusOK, "/flush", "", 0},
	} {
		got, early := requestCountingEarlyHints(t, client, base+"/m"+tc.path)
		if got.status != tc.status || got.location != tc.location || got.body != tc.body ||
			early != tc.early {
			t.Errorf("%s = %d %q %q with %d early hints; want %d %q %q with %d",
				tc.path, got.status, got.location, got.body, early,
				tc.status, tc.location, tc.body, tc.early)
		}
	}
}

// readOnly hides any WriterTo, so io.Copy calls the destination's ReadFrom.
type readOnly struct{ io.Reader }

var errSourceFailed = errors.New("source failed")

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, errSourceFailed }

// TestMountedReadFromCommit checks over HTTP that a body copy through the
// mounted writer commits the response only when the source yields bytes, so an
// empty or failed copy leaves a later redirect eligible for correction.
func TestMountedReadFromCommit(t *testing.T) {
	t.Parallel()

	sources := map[string]func() io.Reader{
		"/empty/":    func() io.Reader { return readOnly{strings.NewReader("")} },
		"/failing/":  func() io.Reader { return readOnly{failingReader{}} },
		"/nonempty/": func() io.Reader { return readOnly{strings.NewReader("body")} },
	}

	base := serveForTest(t, []builtService{mountedService("copy", "/m",
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if _, ok := w.(io.ReaderFrom); !ok {
				t.Error("mounted writer does not implement io.ReaderFrom")
			}

			// A self-redirect for this path, prepared before the body copy.
			w.Header().Set("Location", strings.TrimSuffix(r.URL.Path, "/"))
			_, _ = io.Copy(w, sources[r.URL.Path]())
			w.WriteHeader(http.StatusMovedPermanently)
		}),
	)})
	client := noFollowClient(t)

	for _, tc := range []struct {
		path     string
		status   int
		location string
		body     string
	}{
		// Nothing was written, so the later 301 is rebased onto the mount.
		{"/empty/", http.StatusMovedPermanently, "/m/empty", ""},
		{"/failing/", http.StatusMovedPermanently, "/m/failing", ""},
		// The copy committed a 200; the late 301 is superfluous and ignored.
		{"/nonempty/", http.StatusOK, "/nonempty", "body"},
	} {
		got := mountedRequest(t, client, http.MethodGet, base+"/m"+tc.path, "")
		if got.status != tc.status || got.location != tc.location || got.body != tc.body {
			t.Errorf("%s = %d %q %q; want %d %q %q",
				tc.path, got.status, got.location, got.body, tc.status, tc.location, tc.body)
		}
	}
}

// TestMountedRedirectQueryBackslash checks that a backslash in the unchanged
// query does not stop a trailing-slash correction from keeping the mount.
func TestMountedRedirectQueryBackslash(t *testing.T) {
	t.Parallel()

	base := serveForTest(t, []builtService{mountedService("svc", "/storage", mountedTestRouter())})

	got := mountedRequest(
		t,
		noFollowClient(t),
		http.MethodGet,
		base+`/storage/v1/version/?q=a\b`,
		"",
	)
	if want := `/storage/v1/version?q=a\b`; got.status != http.StatusMovedPermanently ||
		got.location != want {
		t.Errorf("redirect = %d %q; want 301 %q", got.status, got.location, want)
	}
}

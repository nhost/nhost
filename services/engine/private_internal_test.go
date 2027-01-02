package main

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

func echoService(name, base string) mount {
	echo := func(c *gin.Context) {
		r := c.Request
		if r.URL.RawPath != "" {
			c.String(http.StatusOK, "%s %s %s", name, r.URL.EscapedPath(), r.RequestURI)
			return
		}

		c.String(http.StatusOK, "%s %s", name, r.URL.Path)
	}
	router := gin.New()
	router.NoRoute(func(c *gin.Context) { c.String(http.StatusNotFound, "%s", name) })
	router.GET(base+"/healthz", echo)
	router.GET(base+"/v1/echo", echo)
	router.GET(base+"/v1/version", echo)
	router.POST(base+"/v1/echo", echo)
	router.POST(base+"/v1/token/provider/:id", echo)
	router.POST(base+"/v1/token", echo)
	router.POST(base+"/v1/upload", func(c *gin.Context) {
		if err := c.Request.ParseMultipartForm(0); err != nil {
			c.String(http.StatusBadRequest, "%v", err)
			return
		}

		files, err := os.ReadDir(os.TempDir())
		if err != nil || len(files) != 1 {
			c.String(
				http.StatusInternalServerError,
				"expected one spill file, got %v: %v",
				files,
				err,
			)

			return
		}

		echo(c)
	})

	return mount{base, endpoint(name, base, router)}
}

//nolint:paralleltest // The command and the upload use the process environment.
func TestPrivateHosts(t *testing.T) {
	setEngineConfigEnv(t)
	_, opts, _ := engineDefinitions(t)
	base, _ := startListener(t, opts, engineRoutes(true,
		echoService("auth", "/auth"),
		echoService("storage", "/storage"),
		echoService("constellation", "/graphql"),
	))

	// Write the target verbatim, including absolute URLs with userinfo.
	dial := func(t *testing.T) net.Conn {
		t.Helper()

		dialer := net.Dialer{Timeout: 5 * time.Second}
		conn, err := dialer.DialContext(t.Context(), "tcp", strings.TrimPrefix(base, "http://"))
		checkErr(t, err)
		t.Cleanup(func() { checkErr(t, conn.Close()) })
		checkErr(t, conn.SetDeadline(time.Now().Add(5*time.Second)))

		return conn
	}
	request := func(t *testing.T, method, host, target string, marked bool) (int, string) {
		t.Helper()
		conn := dial(t)

		marker := ""
		if marked {
			marker = ingressHeader + ": 1\r\n"
		}

		_, err := fmt.Fprintf(
			conn,
			"%s %s HTTP/1.1\r\nHost: %s\r\n%s\r\n",
			method,
			target,
			host,
			marker,
		)
		checkErr(t, err)

		return readReply(t, conn)
	}

	const (
		auth        = "hasura-auth-service:4000"
		storage     = "hasura-storage-service:5000"
		public      = "app.auth.eu-central-1.nhost.run"
		authDomain  = "hasura-auth-service.com"
		direct      = "engine-service:8000"
		authEcho    = "auth /auth/v1/echo"
		storageEcho = "storage /storage/v1/echo"
		missing     = "404 page not found\n"
	)

	for _, tt := range []struct {
		name, host string
		status     int
		want       string
	}{
		{"auth port", auth, 200, authEcho},
		{"storage port", storage, 200, storageEcho},
		{"auth short", "hasura-auth-service", 200, authEcho},
		{"storage namespace", "hasura-storage-service.nhost-app.", 200, storageEcho},
		{"storage svc", "hasura-storage-service.nhost-app.svc:5000", 200, storageEcho},
		{"auth cluster", "hasura-auth-service.nhost-app.svc.cluster.local.:4000", 200, authEcho},
		{"auth domain", "hasura-auth-service.ns.svc.internal", 200, authEcho},
		{"storage domain", "Hasura-Storage-Service.NS.SVC.K8s.Example.Org.:8080", 200, storageEcho},
		{"lookalike domain", "hasura-auth-service.example.com", 404, missing},
		{"lookalike prefix", "not-hasura-auth-service:4000", 404, missing},
		{"lookalike suffix", "hasura-auth-service-evil", 404, missing},
		{"lookalike subdomain", "x.hasura-auth-service", 404, missing},
	} {
		t.Run(tt.name, func(t *testing.T) {
			status, got := request(t, "GET", tt.host, "/v1/echo", false)
			assert.Equal(t, tt.status, status)
			assert.Equal(t, tt.want, got)
		})
	}

	tests := []struct {
		name, method, host, target string
		marked                     bool
		status                     int
		want                       string
	}{
		{"auth health", "GET", auth, "/healthz", false, 200, "auth /auth/healthz"},
		{"auth metrics", "GET", auth, "/metrics", false, 404, "auth"},
		{"storage metrics", "GET", storage, "/metrics", false, 404, "storage"},
		{"escaped slash", "GET", auth, "/v1%2Fecho", false, 200, "auth /auth/v1%2Fecho /v1%2Fecho"},
		{"forwarded marker", "GET", storage, "/v1/echo", true, 200, storageEcho},
		{"connect", "CONNECT", auth, "/graphql//x", false, 404, "auth"},
		{"double slash", "GET", auth, "//", false, 307, "/"},
		{"unclean path", "GET", auth, "//v1/echo", false, 307, "/v1/echo"},
		{"dot", "GET", storage, "/v1/./version", false, 307, "/v1/version"},
		{"escaped dots", "GET", auth, "/%2e%2e/storage/v1/echo", false, 404, "auth"},
		{"own mount", "GET", auth, "/auth/v1/echo", false, 404, "auth"},
		{"other mount", "GET", auth, "/storage/v1/echo", false, 404, "auth"},

		// Ingress may already have mounted a different service on a custom domain.
		{"marked auth", "GET", auth, "/auth/v1/echo", true, 200, authEcho},
		{"custom storage", "GET", authDomain, "/storage/v1/echo", true, 200, storageEcho},
		{
			"custom graphql", "GET", authDomain, "/graphql/v1/echo", true, 200,
			"constellation /graphql/v1/echo",
		},
		{"bare storage", "GET", authDomain, "/storage", true, 404, "storage"},
		{"public unmounted", "GET", public, "/v1/echo", true, 404, missing},
		{"direct", "GET", direct, "/storage/v1/echo", false, 200, storageEcho},
		{"direct slash", "GET", direct, "/auth/v1/echo/", false, 301, "/auth/v1/echo"},
		{"engine health", "GET", "10.0.0.1:8000", "/healthz", false, 200, "ok"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, got := request(t, tt.method, tt.host, tt.target, tt.marked)
			if status != tt.status || got != tt.want {
				t.Errorf("got %d %.100q, want %d %q", status, got, tt.status, tt.want)
			}
		})
	}

	for _, tt := range []struct {
		name, method, target string
		status               int
		location, body       string
	}{
		{"GET slash", "GET", "/v1/echo/?a=b", 301, "/v1/echo?a=b", authEcho},
		{"POST slash", "POST", "/v1/echo/?a=b", 307, "/v1/echo?a=b", authEcho},
		{"absolute GET", "GET", "http://user@" + auth + "/v1/echo/?a=b", 301, "/v1/echo?a=b", authEcho},
		{"absolute POST", "POST", "http://user@" + auth + "/v1/echo/?a=b", 307, "/v1/echo?a=b", authEcho},
		{"dots", "POST", "/v1/token/provider/%2e%2e/", 307, "/v1/token", "auth /auth/v1/token"},
		{"query", "GET", "/v1/version/?q=é", 301, "/v1/version?q=%c3%a9", "auth /auth/v1/version"},
	} {
		for _, caller := range []struct{ name, host, mount string }{
			{"private", auth, ""},
			{"public", public, "/auth"},
		} {
			marked := caller.mount != ""
			if marked && strings.HasPrefix(tt.target, "http://") {
				continue
			}

			t.Run(caller.name+" "+tt.name, func(t *testing.T) {
				target := caller.mount + tt.target

				status, location := request(t, tt.method, caller.host, target, marked)
				if status != tt.status || location != tt.location {
					t.Fatalf("got %d %q, want %d %q", status, location, tt.status, tt.location)
				}

				status, body := request(t, tt.method, caller.host, caller.mount+location, marked)
				assert.Equal(t, http.StatusOK, status)
				assert.Equal(t, tt.body, body)
			})
		}
	}

	t.Run("multipart spill", func(t *testing.T) {
		checkPrivateUpload(t, dial(t), storage)
	})
}

func checkPrivateUpload(t *testing.T, conn net.Conn, host string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)

	var body bytes.Buffer

	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("file", "payload")
	checkErr(t, err)
	_, err = io.WriteString(part, "payload")
	checkErr(t, err)
	checkErr(t, form.Close())
	req, err := http.NewRequestWithContext(
		t.Context(),
		http.MethodPost,
		"http://"+host+"/v1/upload",
		&body,
	)
	checkErr(t, err)

	req.Header.Set("Content-Type", form.FormDataContentType())

	checkErr(t, req.Write(conn))

	status, got := readReply(t, conn)
	if status != http.StatusOK || got != "storage /storage/v1/upload" {
		t.Fatalf("upload: %d %q", status, got)
	}

	// net/http removes spill files after flushing the response, before reusing the connection.
	_, err = fmt.Fprintf(conn, "GET /healthz HTTP/1.1\r\nHost: %s\r\n\r\n", host)
	checkErr(t, err)
	status, got = readReply(t, conn)
	assert.Equal(t, http.StatusOK, status)
	assert.Equal(t, "storage /storage/healthz", got)

	files, err := os.ReadDir(dir)
	checkErr(t, err)
	assert.Empty(t, files)
}

func readReply(t *testing.T, conn net.Conn) (int, string) {
	t.Helper()

	res, err := http.ReadResponse(bufio.NewReader(conn), nil)
	checkErr(t, err)
	body, err := io.ReadAll(res.Body)
	checkErr(t, res.Body.Close())
	checkErr(t, err)

	if res.StatusCode >= http.StatusMultipleChoices && res.StatusCode < http.StatusBadRequest {
		return res.StatusCode, res.Header.Get("Location")
	}

	return res.StatusCode, string(body)
}

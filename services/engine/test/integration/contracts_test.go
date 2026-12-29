//go:build integration

package integration_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

type endpoint struct {
	addr       string
	standalone map[string]string
	hosts      map[string]string
}

func (e endpoint) route(path string) (string, string) {
	if e.hosts == nil && e.standalone == nil {
		return "http://" + e.addr + path, ""
	}

	service, rest, _ := strings.Cut(strings.TrimPrefix(path, "/"), "/")
	if e.standalone != nil {
		return "http://" + e.standalone[service] + "/" + rest, ""
	}

	return "http://" + e.addr + "/" + rest, e.hosts[service]
}

func (e endpoint) request(t *testing.T, method, path string, body io.Reader) *http.Request {
	t.Helper()

	target, host := e.route(path)
	req, err := http.NewRequestWithContext(t.Context(), method, target, body)
	check(t, err)

	if host != "" {
		req.Host = host
	}

	return req
}

type response struct {
	header http.Header
	data   []byte
}

func send(t *testing.T, req *http.Request, token string, status int) response {
	t.Helper()

	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	client := http.Client{
		Timeout:       20 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}

	res, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: transport failure", req.Method, req.URL.Path)
	}

	data, err := io.ReadAll(res.Body)
	check(t, res.Body.Close())
	check(t, err)

	if status != res.StatusCode {
		t.Fatalf("%s %s: got %d, want %d", req.Method, req.URL.Path, res.StatusCode, status)
	}

	return response{res.Header, data}
}

func (e endpoint) get(t *testing.T, path, token string, status int) response {
	t.Helper()
	return send(t, e.request(t, http.MethodGet, path, nil), token, status)
}

func (e endpoint) post(t *testing.T, path string, body any) *http.Request {
	t.Helper()

	data, err := json.Marshal(body)
	check(t, err)
	req := e.request(t, http.MethodPost, path, bytes.NewReader(data))
	req.Header.Set("Content-Type", "application/json")

	return req
}

func decode[T any](t *testing.T, r response) T {
	t.Helper()

	var result T
	check(t, json.Unmarshal(r.data, &result))

	return result
}

func TestContracts(t *testing.T) {
	t.Parallel()

	s := newStack(t)
	s.up(t)
	s.permissions(t)
	owner := s.rotate(t, s.direct.account(t))
	other := s.ingress.account(t)
	s.direct.waitForPermissions(t, owner)

	for _, tc := range []struct {
		name string
		run  func(*testing.T)
	}{
		{"health", s.health},
		{"ingress", s.redirects},
		{"private", func(t *testing.T) { t.Helper(); s.privateServices(t, owner) }},
		{"storage", func(t *testing.T) { t.Helper(); s.storage(t, owner, other) }},
		{"graphql", func(t *testing.T) { t.Helper(); s.graphql(t, owner, other) }},
		{"direct-subscription", s.direct.subscription},
		{"ingress-subscription", s.ingress.subscription},
		{"sdk", s.sdk},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tc.run(t)
		})
	}
}

func (s *stack) privateServices(t *testing.T, owner session) {
	t.Helper()

	for _, tc := range []struct {
		service, field string
		run            func(*testing.T)
	}{
		{"auth", "version", func(t *testing.T) { t.Helper(); s.private.account(t) }},
		{"storage", "buildVersion", func(t *testing.T) { t.Helper(); s.private.uploadAndDownload(t, owner) }},
	} {
		t.Run(tc.service, func(t *testing.T) {
			prefix := "/" + tc.service
			s.private.get(t, prefix+"/metrics", "", 404)
			version := decode[map[string]any](t, s.private.get(t, prefix+"/v1/version", "", 200))
			assert.Equal(t, s.version, version[tc.field])
			redirect := s.private.get(t, prefix+"/v1/version/", "", 301)
			assert.Equal(t, "/v1/version", redirect.header.Get("Location"))
			tc.run(t)
		})
	}
}

func (s *stack) health(t *testing.T) {
	t.Helper()
	s.compose(
		t,
		"exec",
		"-T",
		"engine",
		"wget",
		"-q",
		"-O",
		"/dev/null",
		"http://127.0.0.1:8000/auth/healthz",
	)
	s.direct.get(t, "/healthz", "", 200)
	s.direct.get(t, "/readyz", "", 404)

	for _, tc := range []struct{ service, field, label string }{
		{"auth", "version", "auth"},
		{"storage", "buildVersion", "storage"},
		{"graphql", "version", "constellation"},
	} {
		t.Run(tc.service, func(t *testing.T) {
			prefix := "/" + tc.service
			s.direct.get(t, prefix+"/healthz", "", 200)
			version := decode[map[string]any](t, s.direct.get(t, prefix+"/v1/version", "", 200))
			assert.Equal(t, s.version, version[tc.field])
			metrics := s.direct.get(t, "/metrics", "", 200)
			assert.Contains(
				t,
				string(metrics.data),
				`nhost_engine_http_requests_total{embedded_service="`+tc.label+`"}`,
			)

			// Public service paths must not expose metrics. They don't reach the root handler.
			s.ingress.get(t, prefix+"/metrics", "", 404)
		})
	}

	marked := s.direct.request(t, http.MethodGet, "/metrics", nil)
	marked.Header.Set("X-Nhost-Engine-Ingress", "1")
	send(t, marked, "", 404)
}

func (s *stack) redirects(t *testing.T) {
	t.Helper()

	const query = "?z=%2f%2B&z=a+b&empty="
	for _, tc := range []struct {
		prefix, path, method string
		status               int
	}{
		{"/auth", "/v1/version", "GET", 301},
		{"/storage", "/v1/version", "GET", 301},
		{"/graphql", "/v1/graphql", "POST", 307},
	} {
		t.Run(strings.TrimPrefix(tc.prefix, "/"), func(t *testing.T) {
			path := tc.prefix + tc.path + "/" + query
			direct := s.direct.request(t, tc.method, path, nil)
			assert.Equal(
				t,
				tc.prefix+tc.path+query,
				send(t, direct, "", tc.status).header.Get("Location"),
			)
			marked := s.direct.request(t, tc.method, path, nil)
			marked.Header.Set("X-Nhost-Engine-Ingress", "1")
			assert.Equal(t, tc.path+query, send(t, marked, "", tc.status).header.Get("Location"))
			public := s.ingress.request(t, tc.method, path, nil)
			assert.Equal(t, tc.path+query, send(t, public, "", tc.status).header.Get("Location"))
		})
	}

	redirect := s.ingress.get(t, "/auth/v1/version/?q=é", "", 301).header.Get("Location")
	assert.Equal(t, "/v1/version?q=%c3%a9", redirect)
	s.ingress.get(t, "/auth"+redirect, "", 200)

	const path = "/auth/v1/verify?ticket=invalid&type=emailVerify&redirectTo=http://localhost:3000"

	location := s.direct.get(t, path, "", 302).header.Get("Location")
	assert.True(t, strings.HasPrefix(location, "http://localhost:3000"))
	assert.Equal(t, location, s.ingress.get(t, path, "", 302).header.Get("Location"))
}

package server

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/nhost/nhost/internal/lib/serve"
)

func TestDefinitionRoutes(t *testing.T) {
	t.Parallel()

	// served is the path prefix used by the health and version requests below.
	for _, tt := range []struct{ name, prefix, base, served string }{
		{"empty", "", "", ""},
		{"prefixed", "/v1", "", "/v1"},
		{"colon prefix", "/v1:beta", "", "/v1:beta"},
		{"trailing slash", "/v1/", "", "/v1"},
		{"dot segments", "/x/../v1", "", "/v1"},
		{"service path", "/v1/", "/auth", "/auth/v1"},
		{"service path without API prefix", "", "/auth", "/auth"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cfg := testConfig(t, tt.prefix, http.StatusOK)
			cfg.BasePath = tt.base

			def := Definition(cfg)
			if def.Name != "auth" {
				t.Fatalf("unexpected Auth definition name: %q", def.Name)
			}

			base := serveRoutes(t, def, tt.base+"/")
			client := &http.Client{
				CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
				Timeout:       waitLimit,
			}
			t.Cleanup(client.CloseIdleConnections)

			apiRoot := base + tt.served

			rootHealth := `"OK"`
			if tt.prefix != "" {
				rootHealth = `{"status":"ok"}`
			}

			checkHealth(t, client, base+tt.base, rootHealth)

			if tt.prefix != "" {
				checkHealth(t, client, apiRoot, `"OK"`)
			}

			result := request(t, client, http.MethodGet, apiRoot+"/version", http.StatusOK)

			var version struct{ Version string }
			checkError(t, json.Unmarshal([]byte(result.body), &version))

			if version.Version != cfg.Version {
				t.Errorf("version = %q; want %q", version.Version, cfg.Version)
			}

			redirect := request(
				t, client, http.MethodGet, apiRoot+"/version/?q=1", http.StatusMovedPermanently,
			)
			if want := tt.served + "/version?q=1"; redirect.location != want {
				t.Errorf("redirect location = %q; want %q", redirect.location, want)
			}
		})
	}
}

// TestTurnstileRunsBeforeRateLimiting checks that Turnstile rejects signup
// before it consumes a global rate-limit slot, including with a trailing slash
// in the configured prefix.
func TestTurnstileRunsBeforeRateLimiting(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct{ name, apiPrefix, basePath string }{
		{"canonical", "/v1", ""},
		{"trailing slash", "/v1/", ""},
		{"service path", "/v1/", "/auth"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cfg := testConfig(t, tt.apiPrefix, http.StatusOK)
			cfg.BasePath = tt.basePath
			cfg.TurnstileSecret = "fixture-turnstile"
			cfg.RateLimit.Enabled = true
			// Every enabled bucket needs an interval; only the global one is exercised.
			other := RateLimitBucket{Burst: 100, Interval: time.Minute}
			cfg.RateLimit.Global = RateLimitBucket{Burst: 1, Interval: time.Minute}
			cfg.RateLimit.Email, cfg.RateLimit.SMS, cfg.RateLimit.BruteForce = other, other, other
			cfg.RateLimit.Signups, cfg.RateLimit.OAuth2Server = other, other

			base := serveRoutes(t, Definition(cfg), cfg.BasePath+"/") + cfg.BasePath
			client := &http.Client{
				Timeout: waitLimit,
			}
			t.Cleanup(client.CloseIdleConnections)

			// If the first request used the global slot, the version request could not pass.
			result := request(
				t,
				client,
				http.MethodPost,
				base+"/v1/signup/email-password",
				http.StatusForbidden,
			)
			if !strings.Contains(result.body, "missing x-cf-turnstile-response header") {
				t.Errorf("expected Turnstile rejection, got %s", result.body)
			}

			request(t, client, http.MethodGet, base+"/v1/version", http.StatusOK)
			request(t, client, http.MethodGet, base+"/v1/version", http.StatusTooManyRequests)
		})
	}
}

func TestDefinitionEndpointRateLimiting(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct{ name, apiPrefix, basePath string }{
		{"canonical", "/v1", ""},
		{"trailing slash", "/v1/", ""},
		{"service path", "/v1/", "/auth"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cfg := testConfig(t, tt.apiPrefix, http.StatusOK)
			cfg.BasePath = tt.basePath
			cfg.Users.DefaultAllowedRoles = []string{cfg.Users.DefaultRole}
			cfg.RateLimit.Enabled = true // No Memcached server or Turnstile secret.
			roomy := RateLimitBucket{Burst: 100, Interval: time.Minute}
			cfg.RateLimit.Global, cfg.RateLimit.Email, cfg.RateLimit.SMS = roomy, roomy, roomy
			cfg.RateLimit.Signups, cfg.RateLimit.OAuth2Server = roomy, roomy
			cfg.RateLimit.BruteForce = RateLimitBucket{Burst: 1, Interval: time.Minute}

			base := serveRoutes(t, Definition(cfg), cfg.BasePath+"/") + cfg.BasePath + "/v1"
			client := &http.Client{
				CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
				Timeout:       waitLimit,
			}
			t.Cleanup(client.CloseIdleConnections)

			// The Betterleaks configuration ignores this placeholder password.
			const credentials = `{"email":"unregistered@example.test","password":"Admin1234!"}`

			signin := base + "/signin/email-password"
			first := sendRequest(t, client, http.MethodPost, signin, credentials)
			assertStatus(t, http.MethodPost, signin, first, http.StatusUnauthorized)

			limited := sendRequest(t, client, http.MethodPost, signin, credentials)
			// Allow one refill boundary between requests, without waiting for one.
			if limited.status == http.StatusUnauthorized {
				limited = sendRequest(t, client, http.MethodPost, signin, credentials)
			}

			assertStatus(t, http.MethodPost, signin, limited, http.StatusTooManyRequests)

			request(t, client, http.MethodGet, base+"/version", http.StatusOK)
			signup := base + "/signup/email-password"
			created := sendRequest(t, client, http.MethodPost, signup, credentials)
			assertStatus(t, http.MethodPost, signup, created, http.StatusOK)
		})
	}
}

func checkHealth(t *testing.T, client *http.Client, base, want string) {
	t.Helper()

	health := request(t, client, http.MethodGet, base+"/healthz", http.StatusOK)
	if strings.TrimSpace(health.body) != want {
		t.Errorf("%s/healthz = %s; want %s", base, health.body, want)
	}

	request(t, client, http.MethodHead, base+"/healthz", http.StatusOK)
}

type response struct {
	status   int
	body     string
	location string
}

func request(t *testing.T, client *http.Client, method, target string, status int) response {
	t.Helper()

	result := sendRequest(t, client, method, target, "")
	assertStatus(t, method, target, result, status)

	return result
}

func sendRequest(t *testing.T, client *http.Client, method, target, jsonBody string) response {
	t.Helper()

	var body io.Reader
	if jsonBody != "" {
		body = strings.NewReader(jsonBody)
	}

	req, err := http.NewRequestWithContext(t.Context(), method, target, body)
	checkError(t, err)

	if jsonBody != "" {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := client.Do(req)

	checkError(t, err)
	defer func() { checkError(t, resp.Body.Close()) }()

	data, err := io.ReadAll(resp.Body)
	checkError(t, err)

	return response{
		status:   resp.StatusCode,
		body:     string(data),
		location: resp.Header.Get("Location"),
	}
}

func assertStatus(t *testing.T, method, target string, got response, want int) {
	t.Helper()

	if got.status != want {
		t.Fatalf("%s %s = %d %s; want %d", method, target, got.status, got.body, want)
	}
}

// serveRoutes runs def and returns its base URL. Cleanup requires a clean stop.
func serveRoutes(t *testing.T, def serve.Definition, pattern string) string {
	t.Helper()

	def.Patterns = []string{pattern}
	running := runService(t, def, time.Second)
	t.Cleanup(func() {
		running.cancel()
		checkError(t, running.result(t))
	})

	return running.base
}

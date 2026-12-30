package server

import (
	"bytes"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"

	oapimw "github.com/nhost/nhost/internal/lib/oapi/middleware"
)

func runGetCorsOptions(t *testing.T, origins []string) (oapimw.CORSOptions, *bytes.Buffer) {
	t.Helper()

	var buf bytes.Buffer

	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	opts := getCorsOptions(t.Context(), origins, logger)

	return opts, &buf
}

func TestGetCorsOptions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		args []string
		// wantOrigins is the expected AllowedOrigins.
		wantOrigins []string
		// wantWarn asserts whether the deny-all startup warning fired.
		wantWarn bool
	}{
		{
			name:        "empty origins deny all cross-origin requests and warn",
			args:        nil,
			wantOrigins: []string{},
			wantWarn:    true,
		},
		{
			name: "explicit origins are accepted without warning",
			args: []string{
				"https://app.example.com",
				"https://admin.example.com",
			},
			wantOrigins: []string{"https://app.example.com", "https://admin.example.com"},
			wantWarn:    false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			opts, buf := runGetCorsOptions(t, tt.args)

			assertSafeDefaultOpts(t, opts, tt.wantOrigins)
			assertDenyAllWarning(t, buf.String(), tt.wantWarn)
		})
	}
}

// TestValidateConfigRejectsWildcardCORS pins the fail-closed path: an
// allow-all origin with credentials is refused before any startup work, and
// the error names the flag so operators know what to fix.
func TestValidateConfigRejectsWildcardCORS(t *testing.T) {
	t.Parallel()

	cfg := testConfig(t)
	cfg.CORSAllowedOrigins = []string{"*"}

	assertWildcardError(t, validateConfig(cfg), oapimw.ErrWildcardWithCredentials)
}

func TestGetCorsOptionsAllowHeadersFunc(t *testing.T) {
	t.Parallel()

	opts, _ := runGetCorsOptions(t, []string{"https://app.example.com"})

	if opts.AllowHeadersFunc == nil {
		t.Fatal("AllowHeadersFunc is nil; want non-nil so X-Hasura-*/X-Nhost-* pass CORS")
	}

	cases := []struct {
		name   string
		header string
		want   bool
	}{
		{name: "authorization", header: "Authorization", want: true},
		{name: "content_type", header: "Content-Type", want: true},
		{name: "hasura_session_var", header: "X-Hasura-User-Id", want: true},
		{name: "hasura_lowercase", header: "x-hasura-role", want: true},
		{name: "nhost_webhook_secret", header: "X-Nhost-Webhook-Secret", want: true},
		{name: "unrelated_header", header: "X-Random", want: false},
		{name: "prefix_only_no_dash", header: "X-Hasura", want: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if got := opts.AllowHeadersFunc(tc.header); got != tc.want {
				t.Errorf("AllowHeadersFunc(%q) = %v; want %v", tc.header, got, tc.want)
			}
		})
	}
}

// assertWildcardError checks the validation-error path: the returned error must
// wrap the expected sentinel and name the flag so operators know what to fix.
func assertWildcardError(t *testing.T, err, want error) {
	t.Helper()

	if !errors.Is(err, want) {
		t.Fatalf("validateConfig error = %v; want wrapping %v", err, want)
	}

	if !strings.Contains(err.Error(), flagCORSAllowedOrigins) {
		t.Errorf("error %q does not name flag %q", err, flagCORSAllowedOrigins)
	}
}

// assertSafeDefaultOpts locks in the safe-default guarantee: AllowedOrigins is
// never nil (a nil slice would allow all origins), matches the expected list,
// and credentials stay enabled.
func assertSafeDefaultOpts(t *testing.T, opts oapimw.CORSOptions, wantOrigins []string) {
	t.Helper()

	if opts.AllowedOrigins == nil {
		t.Errorf("AllowedOrigins is nil; want non-nil (nil would allow all origins)")
	}

	if got := opts.AllowedOrigins; !slices.Equal(got, wantOrigins) {
		t.Errorf("AllowedOrigins = %v; want %v", got, wantOrigins)
	}

	if !opts.AllowCredentials {
		t.Errorf("AllowCredentials = false; want true")
	}
}

// assertDenyAllWarning verifies the startup deny-all warning fires exactly when
// expected and names the flag operators must set.
func assertDenyAllWarning(t *testing.T, logOutput string, wantWarn bool) {
	t.Helper()

	gotWarn := strings.Contains(logOutput, "all cross-origin requests will be denied")
	if gotWarn != wantWarn {
		t.Errorf("deny-all warning fired = %v; want %v (log: %q)", gotWarn, wantWarn, logOutput)
	}

	if wantWarn && !strings.Contains(logOutput, flagCORSAllowedOrigins) {
		t.Errorf("deny-all warning does not name flag %q: %q", flagCORSAllowedOrigins, logOutput)
	}
}

// the CORS preflight must permit every method that can be proxied to Hasura.
// The previous hardcoded {GET, POST, OPTIONS} silently broke browser
// preflights against Hasura REST endpoints (PUT/PATCH/DELETE) and HEAD
// liveness probes.
func TestGetCorsOptionsAllowsProxiedMethods(t *testing.T) {
	t.Parallel()

	opts, _ := runGetCorsOptions(t, []string{"https://app.example.com"})

	for _, method := range []string{
		"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS",
	} {
		if !slices.Contains(opts.AllowedMethods, method) {
			t.Errorf(
				"AllowedMethods missing %q (got %v); browsers cannot preflight "+
					"this method against the proxy fallback",
				method, opts.AllowedMethods,
			)
		}
	}
}

package cmd_test

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nhost/nhost/services/constellation/cmd"
)

func TestConfigFromEnv(t *testing.T) {
	const (
		defaultUpstream = "http://engine-hasura:8080/"
		override        = "https://other.example.test/prefix?version=2"
		upstreamEnv     = "CONSTELLATION_HASURA_UPSTREAM_URL"
	)

	t.Setenv("CONSTELLATION_ADMIN_SECRET", "standalone")
	t.Setenv("CONSTELLATION_BIND_ADDRESS", "invalid-listener-setting")
	t.Setenv("CONSTELLATION_HTTP_READ_TIMEOUT", "invalid")
	t.Setenv("CONSTELLATION_HTTP_WRITE_TIMEOUT", "invalid")
	t.Setenv("CONSTELLATION_HTTP_IDLE_TIMEOUT", "invalid")
	t.Setenv("CONSTELLATION_JWT_SECRET", "test-placeholder")
	t.Setenv(upstreamEnv, "")

	if err := os.Unsetenv(upstreamEnv); err != nil {
		t.Fatal(err)
	}

	for _, tt := range []struct {
		name         string
		pollInterval string
		want         time.Duration
		upstream     *string
		wantUpstream string
	}{
		{"default", "", time.Second, nil, defaultUpstream},
		{"override", "2s", 2 * time.Second, new(override), override},
		{"disabled", "", time.Second, new(""), ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("CONSTELLATION_SUBSCRIPTION_POLL_INTERVAL", tt.pollInterval)

			if tt.upstream != nil {
				t.Setenv(upstreamEnv, *tt.upstream)
			}

			cfg, consumed, err := cmd.ConfigFromEnv(t.Context(), defaultUpstream)
			if err != nil {
				t.Fatal(err)
			}

			if slices.Contains(consumed, upstreamEnv) != (tt.upstream != nil) ||
				slices.Contains(consumed, "CONSTELLATION_ADMIN_SECRET") {
				t.Error("incorrect set of consumed environment variables")
			}

			if cfg.AdminSecret != "" {
				t.Error("loaded standalone admin secret")
			}

			if cfg.HasuraUpstreamURL != tt.wantUpstream {
				t.Error("unexpected Hasura upstream URL")
			}

			if got := cfg.SubscriptionPollInterval; got != tt.want {
				t.Errorf("subscription poll interval = %s; want %s", got, tt.want)
			}
		})
	}

	t.Run("required JWT secret", func(t *testing.T) {
		t.Setenv("CONSTELLATION_JWT_SECRET", "")

		if err := os.Unsetenv("CONSTELLATION_JWT_SECRET"); err != nil {
			t.Fatal(err)
		}

		_, _, err := cmd.ConfigFromEnv(t.Context(), defaultUpstream)
		if err == nil || !strings.Contains(err.Error(), "Constellation") ||
			!strings.Contains(err.Error(), "--jwt-secret (CONSTELLATION_JWT_SECRET)") {
			t.Fatalf("error = %v; want a Constellation jwt-secret error", err)
		}
	})
}

func TestConfigFromEnvRejectsInvalidUpstream(t *testing.T) {
	const upstreamEnv = "CONSTELLATION_HASURA_UPSTREAM_URL"

	t.Setenv("CONSTELLATION_JWT_SECRET", "test-placeholder")

	for _, tt := range []struct{ name, value string }{
		{"relative", "/private"},
		{"missing host", "http:///private"},
		{"port without host", "https://:8080/private"},
		{"unsupported scheme", "ftp://private"},
		{"parse error", "https://private/%zz"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(upstreamEnv, tt.value)

			_, _, err := cmd.ConfigFromEnv(t.Context(), "http://engine-hasura:8080/")
			if err == nil || !strings.Contains(err.Error(), upstreamEnv) ||
				strings.Contains(err.Error(), "private") {
				t.Fatal("expected a redacted error naming the upstream variable")
			}
		})
	}
}

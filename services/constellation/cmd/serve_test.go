package cmd_test

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/nhost/nhost/services/constellation/cmd"
)

func TestConfigFromEnv(t *testing.T) {
	t.Setenv("CONSTELLATION_ADMIN_SECRET", "test-placeholder")
	t.Setenv("CONSTELLATION_BIND_ADDRESS", "invalid-listener-setting")
	t.Setenv("CONSTELLATION_HTTP_IDLE_TIMEOUT", "")

	for _, tt := range []struct {
		name         string
		pollInterval string
		want         time.Duration
	}{
		{"default", "", time.Second},
		{"override", "2s", 2 * time.Second},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("CONSTELLATION_JWT_SECRET", "test-placeholder")
			t.Setenv("CONSTELLATION_SUBSCRIPTION_POLL_INTERVAL", tt.pollInterval)

			t.Setenv("CONSTELLATION_HTTP_READ_TIMEOUT", "")
			t.Setenv("CONSTELLATION_HTTP_WRITE_TIMEOUT", "")

			cfg, timeouts, err := cmd.ConfigFromEnv(t.Context())
			if err != nil {
				t.Fatal(err)
			}

			if timeouts.Addr != "" || timeouts.ReadTimeout != 30*time.Second ||
				timeouts.WriteTimeout != 5*time.Minute || timeouts.ReadHeaderTimeout != 5*time.Second ||
				timeouts.IdleTimeout != 120*time.Second {
				t.Errorf(
					"unexpected HTTP config: address %q, read %s, write %s, header %s, idle %s",
					timeouts.Addr,
					timeouts.ReadTimeout,
					timeouts.WriteTimeout,
					timeouts.ReadHeaderTimeout,
					timeouts.IdleTimeout,
				)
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

		_, _, err := cmd.ConfigFromEnv(t.Context())
		if err == nil || !strings.Contains(err.Error(), "Constellation") ||
			!strings.Contains(err.Error(), "jwt-secret") {
			t.Fatalf("error = %v; want a Constellation jwt-secret error", err)
		}
	})
}

package cmd_test

import (
	"os"
	"strings"
	"testing"

	"github.com/nhost/nhost/services/auth/go/cmd"
)

func TestConfigFromEnv(t *testing.T) {
	// The engine does not read or parse the standalone logging flags.
	t.Setenv("AUTH_DEBUG", "not-a-boolean")

	t.Setenv("HASURA_GRAPHQL_ADMIN_SECRET", "standalone")
	t.Setenv("HASURA_GRAPHQL_GRAPHQL_URL", "standalone")

	for _, tt := range []struct {
		name      string
		minLength string
		want      int
	}{
		{"default", "", 3},
		{"override", "12", 12},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("AUTH_ENCRYPTION_KEY", "test-placeholder")
			t.Setenv("AUTH_PASSWORD_MIN_LENGTH", tt.minLength)

			cfg, err := cmd.ConfigFromEnv(t.Context())
			if err != nil {
				t.Fatal(err)
			}

			if cfg.Hasura.AdminSecret != "" || cfg.Hasura.GraphQLURL != "" {
				t.Error("loaded standalone Hasura settings")
			}

			if got := cfg.Users.PasswordMinLength; got != tt.want {
				t.Errorf("password minimum length = %d; want %d", got, tt.want)
			}
		})
	}

	t.Run("required encryption key", func(t *testing.T) {
		t.Setenv("AUTH_ENCRYPTION_KEY", "")

		if err := os.Unsetenv("AUTH_ENCRYPTION_KEY"); err != nil {
			t.Fatal(err)
		}

		_, err := cmd.ConfigFromEnv(t.Context())
		if err == nil || !strings.Contains(err.Error(), "Auth") ||
			!strings.Contains(err.Error(), "encryption-key") {
			t.Fatalf("error = %v; want an Auth encryption-key error", err)
		}
	})
}

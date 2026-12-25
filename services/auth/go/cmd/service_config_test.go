package cmd_test

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/nhost/nhost/services/auth/go/cmd"
)

func unsetEnv(t *testing.T, name string) {
	t.Helper()
	t.Setenv(name, "")

	if err := os.Unsetenv(name); err != nil {
		t.Fatal(err)
	}
}

func setAuthEnv(t *testing.T) {
	t.Helper()

	t.Setenv("AUTH_ENCRYPTION_KEY", "test-placeholder")
	t.Setenv("AUTH_DATABASE_URL", "postgres://pool")
	t.Setenv("AUTH_MIGRATIONS_DATABASE_URL", "postgres://migrations")
	t.Setenv("AUTH_JWT_SECRET", "test-signing-key")
	t.Setenv("POSTGRES_CONNECTION", "postgres://standalone")
	t.Setenv("HASURA_GRAPHQL_DATABASE_URL", "postgres://standalone-fallback")
	t.Setenv("POSTGRES_MIGRATIONS_CONNECTION", "postgres://standalone-migrations")
	t.Setenv("HASURA_GRAPHQL_JWT_SECRET", "standalone")
}

func TestConfigFromEnv(t *testing.T) {
	setAuthEnv(t)
	t.Setenv("AUTH_DEBUG", "not-a-boolean") // Standalone logging flags are ignored.
	t.Setenv("HASURA_GRAPHQL_ADMIN_SECRET", "standalone")
	t.Setenv("HASURA_GRAPHQL_GRAPHQL_URL", "standalone")
	t.Setenv("AUTH_MFA_TOTP_ISSUER", "alias")
	unsetEnv(t, "AUTH_TOTP_ISSUER")

	for _, tt := range []struct {
		name      string
		minLength string
		want      int
	}{
		{"default", "", 3},
		{"override", "12", 12},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("AUTH_PASSWORD_MIN_LENGTH", tt.minLength)

			cfg, consumed, err := cmd.ConfigFromEnv()
			if err != nil {
				t.Fatal(err)
			}

			if !slices.Contains(consumed, "AUTH_MFA_TOTP_ISSUER") ||
				slices.Contains(consumed, "AUTH_DEBUG") {
				t.Error("incorrect set of consumed environment variables")
			}

			if cfg.Hasura.AdminSecret != "" || cfg.Hasura.GraphQLURL != "" {
				t.Error("loaded standalone Hasura settings")
			}

			if cfg.Postgres.URL != "postgres://pool" ||
				cfg.Postgres.MigrationsURL != "postgres://migrations" ||
				cfg.Hasura.JWTSecret != "test-signing-key" {
				t.Error("did not load Auth's database URLs and signing key")
			}

			if cfg.TOTP.Issuer != "alias" {
				t.Error("ignored AUTH_MFA_TOTP_ISSUER")
			}

			if got := cfg.Users.PasswordMinLength; got != tt.want {
				t.Errorf("password minimum length = %d; want %d", got, tt.want)
			}
		})
	}
}

func TestConfigFromEnvRequiresAuthSettings(t *testing.T) {
	setAuthEnv(t)

	t.Run("project database URL only", func(t *testing.T) {
		unsetEnv(t, "POSTGRES_CONNECTION")
		unsetEnv(t, "AUTH_DATABASE_URL")

		_, _, err := cmd.ConfigFromEnv()
		if err == nil || !strings.Contains(err.Error(), "AUTH_DATABASE_URL") ||
			strings.Contains(err.Error(), "--") {
			t.Fatal("HASURA_GRAPHQL_DATABASE_URL must not supply Auth's pool connection")
		}
	})

	for _, tt := range []struct {
		name, env string
		empty     bool
	}{
		{"missing encryption key", "AUTH_ENCRYPTION_KEY", false},
		{"missing pool URL", "AUTH_DATABASE_URL", false},
		{"empty pool URL", "AUTH_DATABASE_URL", true},
		{"missing migrations URL", "AUTH_MIGRATIONS_DATABASE_URL", false},
		{"empty migrations URL", "AUTH_MIGRATIONS_DATABASE_URL", true},
		{"missing signing key", "AUTH_JWT_SECRET", false},
		{"empty signing key", "AUTH_JWT_SECRET", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if tt.empty {
				t.Setenv(tt.env, "")
			} else {
				unsetEnv(t, tt.env)
			}

			_, _, err := cmd.ConfigFromEnv()
			if err == nil || !strings.Contains(err.Error(), "Auth") ||
				!strings.Contains(err.Error(), tt.env) || strings.Contains(err.Error(), "--") ||
				strings.Contains(err.Error(), "standalone") {
				t.Fatalf("expected a redacted Auth error naming %s", tt.env)
			}
		})
	}
}

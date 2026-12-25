package cmd_test

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/nhost/nhost/services/storage/cmd"
	"github.com/nhost/nhost/services/storage/image"
	"github.com/urfave/cli/v3"
)

func unsetEnv(t *testing.T, name string) {
	t.Helper()

	t.Setenv(name, "")

	if err := os.Unsetenv(name); err != nil {
		t.Fatal(err)
	}
}

func TestConfigFromEnv(t *testing.T) {
	t.Setenv("DEBUG", "not-a-boolean")
	t.Setenv("STORAGE_DEBUG", "not-a-boolean")
	t.Setenv("HASURA_GRAPHQL_ADMIN_SECRET", "standalone")
	t.Setenv("HASURA_ENDPOINT", "standalone")
	t.Setenv("POSTGRES_MIGRATIONS_SOURCE", "postgres://standalone")
	t.Setenv("STORAGE_MIGRATIONS_DATABASE_URL", "postgres://migrations")
	t.Setenv("IMAGE_TRANSFORMER_MAX_DIMENSION", "not-an-integer")
	unsetEnv(t, "STORAGE_IMAGE_TRANSFORMER_MAX_DIMENSION")
	t.Setenv("PUBLIC_URL", "http://standalone")
	t.Setenv("STORAGE_PUBLIC_URL", "https://storage.example.test")

	for _, tt := range []struct {
		name          string
		maxDimension  string
		wantDimension int
	}{
		{"default", "", image.DefaultMaxImageDimension},
		{"override", "2048", 2048},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if tt.maxDimension != "" {
				t.Setenv("STORAGE_IMAGE_TRANSFORMER_MAX_DIMENSION", tt.maxDimension)
			}

			cfg, consumed, err := cmd.ConfigFromEnv()
			if err != nil {
				t.Fatal(err)
			}

			if !slices.Contains(consumed, "STORAGE_MIGRATIONS_DATABASE_URL") ||
				slices.Contains(consumed, "STORAGE_DEBUG") {
				t.Error("incorrect set of consumed environment variables")
			}

			if cfg.HasuraAdminSecret != "" || cfg.HasuraEndpoint != "" {
				t.Error("loaded standalone Hasura settings")
			}

			if cfg.PostgresMigrationsSource != "postgres://migrations" ||
				cfg.PublicURL != "https://storage.example.test" {
				t.Error("unexpected Storage migration or public URL")
			}

			if got := cfg.ImageTransformerMaxDim; got != tt.wantDimension {
				t.Errorf("image transformer maximum dimension = %d; want %d", got, tt.wantDimension)
			}
		})
	}
}

func TestConfigFromEnvRejectsInvalidSettings(t *testing.T) {
	t.Setenv("POSTGRES_MIGRATIONS_SOURCE", "postgres://private")
	t.Setenv("STORAGE_POSTGRES_MIGRATIONS_SOURCE", "postgres://private")
	t.Setenv("STORAGE_MIGRATIONS_DATABASE_URL", "postgres://private")

	for _, tt := range []struct {
		name, env string
		value     *string
	}{
		{"missing migration URL", "STORAGE_MIGRATIONS_DATABASE_URL", nil},
		{"empty migration URL", "STORAGE_MIGRATIONS_DATABASE_URL", new("")},
		{"invalid dimension", "STORAGE_IMAGE_TRANSFORMER_MAX_DIMENSION", new("private")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if tt.value == nil {
				unsetEnv(t, tt.env)
			} else {
				t.Setenv(tt.env, *tt.value)
			}

			_, _, err := cmd.ConfigFromEnv()
			if err == nil || !strings.Contains(err.Error(), "Storage") ||
				!strings.Contains(err.Error(), tt.env) || strings.Contains(err.Error(), "--") ||
				strings.Contains(err.Error(), "private") {
				t.Fatalf("expected a redacted Storage error naming %s", tt.env)
			}
		})
	}
}

func TestStandaloneIgnoresEngineSettings(t *testing.T) {
	t.Setenv("STORAGE_MIGRATIONS_DATABASE_URL", "postgres://engine")
	t.Setenv("STORAGE_IMAGE_TRANSFORMER_MAX_DIMENSION", "not-an-integer")
	t.Setenv("POSTGRES_MIGRATIONS_SOURCE", "postgres://standalone")
	unsetEnv(t, "IMAGE_TRANSFORMER_MAX_DIMENSION")

	command := cmd.CommandServe()
	command.Action = func(_ context.Context, parsed *cli.Command) error {
		if parsed.String("postgres-migrations-source") != "postgres://standalone" ||
			parsed.Int("image-transformer-max-dimension") != image.DefaultMaxImageDimension {
			t.Error("did not load standalone Storage settings")
		}

		return nil
	}

	if err := command.Run(t.Context(), []string{"serve"}); err != nil {
		t.Fatal(err)
	}
}

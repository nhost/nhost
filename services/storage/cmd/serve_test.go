package cmd_test

import (
	"os"
	"strings"
	"testing"

	"github.com/nhost/nhost/services/storage/cmd"
	"github.com/nhost/nhost/services/storage/image"
)

func TestConfigFromEnv(t *testing.T) {
	t.Setenv("DEBUG", "not-a-boolean") // Standalone logging flags are ignored.

	t.Setenv("HASURA_GRAPHQL_ADMIN_SECRET", "standalone")
	t.Setenv("HASURA_ENDPOINT", "standalone")

	for _, tt := range []struct {
		name         string
		maxDimension string
		want         int
	}{
		{"default", "", image.DefaultMaxImageDimension},
		{"override", "2048", 2048},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("POSTGRES_MIGRATIONS_SOURCE", "test-placeholder")
			t.Setenv("IMAGE_TRANSFORMER_MAX_DIMENSION", tt.maxDimension)

			cfg, err := cmd.ConfigFromEnv(t.Context())
			if err != nil {
				t.Fatal(err)
			}

			if cfg.HasuraAdminSecret != "" || cfg.HasuraEndpoint != "" {
				t.Error("loaded standalone Hasura settings")
			}

			if got := cfg.ImageTransformerMaxDim; got != tt.want {
				t.Errorf("image transformer maximum dimension = %d; want %d", got, tt.want)
			}
		})
	}

	t.Run("required migration source", func(t *testing.T) {
		t.Setenv("POSTGRES_MIGRATIONS_SOURCE", "")

		if err := os.Unsetenv("POSTGRES_MIGRATIONS_SOURCE"); err != nil {
			t.Fatal(err)
		}

		_, err := cmd.ConfigFromEnv(t.Context())
		if err == nil || !strings.Contains(err.Error(), "Storage") ||
			!strings.Contains(err.Error(), "postgres-migrations-source") {
			t.Fatalf("error = %v; want a Storage postgres-migrations-source error", err)
		}
	})
}

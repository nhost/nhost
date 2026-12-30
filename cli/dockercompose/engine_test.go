package dockercompose_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nhost/be/services/mimir/model"
	"github.com/nhost/nhost/cli/dockercompose"
)

func TestValidateEngine(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		legacy        bool
		auth, storage uint
		jwt           string
		signingKey    *string
		hook          bool
		want          string
	}{
		{"legacy", true, 4000, 5000, "", nil, true, ""},
		{"legacy RSA without signing key", true, 0, 0, "RS256", nil, false, ""},
		{"supported", false, 0, 0, "HS256", nil, false, ""},
		{"auth port", false, 4000, 0, "HS256", nil, false, "--auth-port"},
		{"storage port", false, 0, 5000, "HS256", nil, false, "--storage-port"},
		{"missing JWT", false, 0, 0, "", nil, false, "hasura.jwtSecrets"},
		{"incompatible JWT", false, 0, 0, "ES256", nil, false, "hasura.jwtSecrets"},
		{"unknown HS algorithm", false, 0, 0, "HS999", nil, false, "hasura.jwtSecrets"},
		{"RSA without signing key", false, 0, 0, "RS256", nil, false, "signingKey"},
		{"RSA with empty signing key", false, 0, 0, "RS384", new(""), false, "signingKey"},
		{"RSA with signing key", false, 0, 0, "RS256", new("signing"), false, ""},
		{"auth hook", false, 0, 0, "HS256", nil, true, "hasura.authHook"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cfg := new(model.ConfigConfig)

			cfg.Hasura = new(model.ConfigHasura)
			if tt.jwt != "" {
				secret := new(model.ConfigJWTSecret)
				secret.Type = &tt.jwt
				secret.Key = new("test")
				secret.SigningKey = tt.signingKey
				cfg.Hasura.JwtSecrets = []*model.ConfigJWTSecret{secret}
			}

			if tt.hook {
				cfg.Hasura.AuthHook = new(model.ConfigHasuraAuthHook)
			}

			if !tt.legacy {
				cfg.Experimental = &model.ConfigExperimental{
					Engine: &model.ConfigEngine{Version: new("latest")},
				}
			}

			var ports dockercompose.ExposePorts

			ports.Auth, ports.Storage = tt.auth, tt.storage

			err := dockercompose.ValidateEngine(cfg, ports)
			if tt.want == "" {
				if err != nil {
					t.Fatal(err)
				}

				return
			}

			if !errors.Is(err, dockercompose.ErrEngineUnsupported) ||
				!strings.Contains(err.Error(), tt.want) {
				t.Errorf("expected unsupported config mentioning %s, got %v", tt.want, err)
			}
		})
	}
}

func TestPrepareEngineStandalone(t *testing.T) {
	t.Setenv("PATH", t.TempDir())

	err := dockercompose.PrepareEngine(
		t.Context(), new(model.ConfigConfig), "dev", 1337, false, t.TempDir(),
		dockercompose.ExposePorts{Auth: 4000}, "",
	)
	if err != nil {
		t.Fatal(err)
	}
}

func TestEnsureEngineImage(t *testing.T) {
	const (
		inspect = "image inspect nhost/engine:latest\n"
		pull    = "pull nhost/engine:latest\n"
	)

	tests := []struct {
		name, fail, want string
		unavailable      bool
	}{
		{
			"local",
			"",
			inspect,
			false,
		},
		{"pull", "image", inspect + pull, false},
		{"unavailable", "both", inspect + pull, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			log := filepath.Join(root, "commands")
			t.Setenv("PATH", root)
			t.Setenv("DOCKER_LOG", log)
			t.Setenv("FAIL", tt.fail)

			const docker = `#!/bin/sh
printf '%s\n' "$*" >> "$DOCKER_LOG"
[ "$FAIL" != both ] && [ "$FAIL" != "$1" ]
`
			if err := os.WriteFile(
				filepath.Join(root, "docker"),
				[]byte(docker),
				0o700,
			); err != nil {
				t.Fatal(err)
			}

			err := dockercompose.EnsureEngineImage(t.Context(), "nhost/engine:latest")
			if (err != nil) != tt.unavailable ||
				errors.Is(err, dockercompose.ErrEngineImageUnavailable) != tt.unavailable {
				t.Fatalf("unexpected image result: %v", err)
			}

			data, err := os.ReadFile(log)
			if err != nil {
				t.Fatal(err)
			}

			if string(data) != tt.want {
				t.Errorf("got %q, want %q", data, tt.want)
			}
		})
	}
}

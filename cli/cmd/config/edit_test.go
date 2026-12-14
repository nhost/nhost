package config_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/nhost/be/services/mimir/model"
	"github.com/nhost/nhost/cli/clienv"
	"github.com/nhost/nhost/cli/cmd/config"
	"github.com/pelletier/go-toml/v2"
	"github.com/stretchr/testify/assert"
)

func TestEditEngineOverlay(t *testing.T) {
	t.Parallel()

	const (
		unrelated     = `[{"op":"replace","path":"/auth/version","value":"0.54.0"}]`
		switchOverlay = `[{"op":"replace","path":"/experimental","value":{"constellation":{"version":"0.8.1"}}}]`
		auth          = "[auth]\nversion = '0.20.0'\n"
		updated       = "[auth]\nversion = '0.54.0'\n"
	)

	tests := []struct {
		name, base, existing, edit, authVersion, want, patch string
	}{
		{name: "no change", base: engineBlock, want: auth + engineBlock},
		{
			name:        "unrelated",
			base:        engineBlock,
			authVersion: "0.54.0",
			want:        updated + engineBlock,
			patch:       unrelated,
		},
		{
			name:     "keep existing",
			base:     engineBlock,
			existing: unrelated,
			want:     updated + engineBlock,
			patch:    unrelated,
		},
		{
			name: "to constellation",
			base: engineBlock,
			edit: auth + constellationBlock,
			want: auth + constellationBlock,
		},
		{
			name: "to engine",
			base: constellationBlock,
			edit: auth + engineBlock,
			want: auth + engineBlock,
		},
		{
			name:     "restore",
			base:     engineBlock,
			existing: switchOverlay,
			edit:     auth + engineBlock,
			want:     auth + engineBlock,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			paths := projectPaths(t)
			src := paths.NhostToml()
			overlay := paths.Overlay("dev")
			dst := filepath.Join(paths.Root(), "edit.toml")

			mustSucceed(t, os.WriteFile(src, []byte(auth+tt.base), 0o600))

			if tt.existing != "" {
				mustSucceed(t, os.WriteFile(overlay, []byte(tt.existing), 0o600))
			}

			mustSucceed(t, config.CopyConfig[model.ConfigConfig](src, dst, overlay))

			if tt.authVersion != "" {
				var edited model.ConfigConfig
				mustSucceed(t, clienv.UnmarshalFile(dst, &edited, toml.Unmarshal))
				edited.Auth.Version = &tt.authVersion
				mustSucceed(t, clienv.MarshalFile(edited, dst, toml.Marshal))
			} else if tt.edit != "" {
				mustSucceed(t, os.WriteFile(dst, []byte(tt.edit), 0o600))
			}

			mustSucceed(t, config.GenerateJSONPatch(src, dst, overlay))
			b, err := os.ReadFile(overlay)
			mustSucceed(t, err)

			if tt.patch != "" {
				assert.JSONEq(t, tt.patch, string(b))
			} else if auth+tt.base == tt.want {
				var ops []json.RawMessage
				mustSucceed(t, json.Unmarshal(b, &ops))
				assert.Empty(t, ops)
			}

			var base model.ConfigConfig
			mustSucceed(t, clienv.UnmarshalFile(src, &base, toml.Unmarshal))
			effective, err := config.ApplyJSONPatches(base, overlay)
			mustSucceed(t, err)
			got, err := toml.Marshal(effective)
			mustSucceed(t, err)
			assertSameTOML(t, tt.want, got)
		})
	}
}

func TestEditEngineBase(t *testing.T) {
	t.Setenv("NHOST_SUBDOMAIN", "")
	ce, secrets := validationProject(t, engineBlock)
	editor := filepath.Join(ce.Path.Root(), "editor")
	edit := func(change string) {
		t.Helper()

		script := `#!/bin/sh
set -e
sed '` + change + `' "$1" > "$1.tmp"
mv "$1.tmp" "$1"
`
		mustSucceed(t, os.WriteFile(editor, []byte(script), 0o700))

		cmd := config.CommandEdit()
		flags, err := clienv.Flags()
		mustSucceed(t, err)

		cmd.Flags = append(cmd.Flags, flags...)
		mustSucceed(
			t,
			cmd.Run(
				t.Context(),
				[]string{"edit", "--nhost-folder", ce.Path.NhostFolder(), "--editor", editor},
			),
		)
	}
	edit("s/production/staging/")

	cfg, err := config.Validate(ce, "local", secrets)
	mustSucceed(t, err)
	assert.Equal(t, "staging", cfg.Global.Environment[0].Value)
	assert.Equal(t, new("1.2.3"), cfg.GetExperimental().GetEngine().GetVersion())
	edit("s/1[.]2[.]3/-invalid/")

	_, err = config.Validate(ce, "local", secrets)
	assert.ErrorContains(t, err, "failed to validate config")
}

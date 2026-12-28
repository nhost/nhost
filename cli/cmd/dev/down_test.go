package dev_test

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/nhost/nhost/cli/clienv"
	"github.com/nhost/nhost/cli/cmd/dev"
	"github.com/urfave/cli/v3"
)

func TestCommandDown(t *testing.T) {
	dockerDir := t.TempDir()
	t.Setenv("PATH", dockerDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	if err := os.WriteFile(
		filepath.Join(dockerDir, "docker"),
		[]byte("#!/bin/sh\nexit 1\n"),
		0o700,
	); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name       string
		hasCompose bool
		volumes    bool
	}{
		{name: "missing Compose file", hasCompose: false, volumes: false},
		{name: "missing Compose file with volumes", hasCompose: false, volumes: true},
		{name: "Compose failure", hasCompose: true, volumes: false},
	}

	for _, tt := range tests { //nolint:paralleltest // Uses a process-wide PATH override.
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if tt.hasCompose {
				if err := os.WriteFile(
					filepath.Join(dir, "docker-compose.yaml"),
					nil,
					0o600,
				); err != nil {
					t.Fatal(err)
				}
			}

			flags, err := clienv.Flags()
			if err != nil {
				t.Fatal(err)
			}

			app := &cli.Command{
				Name:      "nhost",
				Flags:     flags,
				Commands:  []*cli.Command{dev.CommandDown()},
				Writer:    io.Discard,
				ErrWriter: io.Discard,
			}

			args := []string{"nhost", "--dot-nhost-folder", dir, "down"}
			if tt.volumes {
				args = append(args, "--volumes")
			}

			err = app.Run(t.Context(), args)
			if !tt.hasCompose {
				if err != nil {
					t.Fatalf("down with no Compose file returned %v", err)
				}

				return
			}

			if exitErr, ok := errors.AsType[*exec.ExitError](err); !ok || exitErr.ExitCode() != 1 {
				t.Fatalf("down returned %v, want the Compose exit error", err)
			}
		})
	}
}

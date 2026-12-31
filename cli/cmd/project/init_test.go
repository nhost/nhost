//go:build unix

package project_test

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/nhost/nhost/cli/clienv"
	"github.com/nhost/nhost/cli/cmd/project"
)

func TestInitFilePermissions(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()

	flags, err := clienv.Flags()
	if err != nil {
		t.Fatal(err)
	}

	cmd := project.CommandInit()
	cmd.Flags = append(cmd.Flags, flags...)
	cmd.Writer, cmd.ErrWriter = io.Discard, io.Discard

	if err := cmd.Run(t.Context(), []string{
		"init", "--remote=false", "--root-folder", dir,
		"--nhost-folder", filepath.Join(dir, "nhost"),
		"--dot-nhost-folder", filepath.Join(dir, ".nhost"),
	}); err != nil {
		t.Fatal(err)
	}

	// Account for a restrictive umask without changing it for parallel tests.
	probe := filepath.Join(dir, "probe")
	if err := os.WriteFile(probe, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	info, err := os.Stat(probe)
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		path string
		want os.FileMode
	}{
		{"nhost/emails/bg/elevate-otp/body.html", info.Mode().Perm()},
		{"nhost/emails/bg/elevate-otp/subject.txt", info.Mode().Perm()},
		{"nhost/nhost.toml", 0o600},
		{".secrets", 0o600},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			t.Parallel()

			file, err := os.Stat(filepath.Join(dir, tt.path))
			if err != nil {
				t.Fatal(err)
			}

			if got := file.Mode().Perm(); got != tt.want {
				t.Errorf("mode = %04o, want %04o", got, tt.want)
			}
		})
	}
}

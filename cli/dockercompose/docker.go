package dockercompose

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/creack/pty"
	"golang.org/x/term"
)

type Docker struct{}

func NewDocker() *Docker {
	return &Docker{}
}

// setupInteractiveTerminal configures the terminal for interactive PTY usage:
// raw mode for escape sequences, initial size inheritance, and resize handling.
func setupInteractiveTerminal(ptmx *os.File) func() {
	stdinFd := int(os.Stdin.Fd())

	if !term.IsTerminal(stdinFd) {
		return func() {}
	}

	_ = pty.InheritSize(os.Stdin, ptmx)

	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGWINCH)

	go func() {
		for range ch {
			_ = pty.InheritSize(os.Stdin, ptmx)
		}
	}()

	oldState, err := term.MakeRaw(stdinFd)
	if err != nil {
		signal.Stop(ch)

		return func() {}
	}

	return func() {
		term.Restore(stdinFd, oldState) //nolint:errcheck
		signal.Stop(ch)
	}
}

func (d *Docker) HasuraWrapper( //nolint:funlen
	ctx context.Context,
	subdomain,
	nhostfolder,
	hasuraVersion string,
	hostUser string,
	exrtaArgs ...string,
) error {
	absPath, err := filepath.Abs(nhostfolder)
	if err != nil {
		return fmt.Errorf("failed to get absolute path: %w", err)
	}

	args := []string{
		"run",
		"-v", absPath + ":/app",
		"-e", "HASURA_GRAPHQL_ENABLE_TELEMETRY=false",
		"-w", "/app",
		"-it", "--rm",
		"--entrypoint", "hasura-cli",
	}

	// If set, run hasura-cli as the host user so files written into
	// the bind-mounted nhost folder (metadata export, migration squash,
	// etc.) end up owned by the caller rather than root. HOME=/tmp
	// gives hasura-cli a writable path for its global config since the
	// image's default HOME=/ is only writable by root.
	if hostUser != "" {
		args = append(
			args,
			"--user", hostUser,
			"-e", "HOME=/tmp",
		)
	}

	for _, host := range hostGatewayHosts(subdomain) {
		args = append(args, "--add-host", host)
	}

	args = append(
		args,
		fmt.Sprintf("nhost/graphql-engine:%s.cli-migrations-v3", hasuraVersion),
	)

	cmd := exec.CommandContext( //nolint:gosec
		ctx,
		"docker",
		append(args, exrtaArgs...)...,
	)

	f, err := pty.Start(cmd)
	if err != nil {
		return fmt.Errorf("failed to start pty: %w", err)
	}
	defer f.Close()

	cleanup := setupInteractiveTerminal(f)
	defer cleanup()

	go func() {
		_, _ = io.Copy(f, os.Stdin)
	}()

	_, copyErr := io.Copy(os.Stdout, f)
	if copyErr != nil && !errors.Is(copyErr, syscall.EIO) {
		// Close the PTY before waiting in case the command is still writing.
		_ = f.Close()
	}

	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("hasura-cli failed: %w", err)
	}

	if copyErr != nil && !errors.Is(copyErr, syscall.EIO) {
		return fmt.Errorf("failed to copy pty output: %w", copyErr)
	}

	return nil
}

// EnsureEngineImage prefers a locally built image, including for the latest tag.
func EnsureEngineImage(ctx context.Context, image string) error {
	if err := exec.CommandContext(ctx, "docker", "image", "inspect", image).Run(); err == nil {
		return nil
	}

	pull := exec.CommandContext(ctx, "docker", "pull", image)
	pull.Stdout = os.Stdout

	pull.Stderr = os.Stderr
	if err := pull.Run(); err != nil {
		return fmt.Errorf(
			"%w: build and tag %s locally (docker pull failed: %w)",
			ErrEngineImageUnavailable,
			image,
			err,
		)
	}

	return nil
}

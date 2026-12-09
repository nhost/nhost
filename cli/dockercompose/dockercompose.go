package dockercompose

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"

	"gopkg.in/yaml.v3"
)

type DockerCompose struct {
	workingDir  string
	filepath    string
	projectName string
}

func New(workingDir, filepath, projectName string) *DockerCompose {
	return &DockerCompose{
		workingDir:  workingDir,
		filepath:    filepath,
		projectName: projectName,
	}
}

// WriteComposeFile writes the generated configuration to a private file.
func (dc *DockerCompose) WriteComposeFile(composeFile *ComposeFile) error {
	b, err := yaml.Marshal(composeFile)
	if err != nil {
		return fmt.Errorf("failed to marshal docker-compose file: %w", err)
	}

	f, err := os.CreateTemp(filepath.Dir(dc.filepath), ".docker-compose-*.yaml")
	if err != nil {
		return fmt.Errorf("failed to create temporary docker-compose file: %w", err)
	}

	_, writeErr := f.Write(b)

	err = errors.Join(writeErr, f.Close())
	if err == nil {
		err = os.Rename(f.Name(), dc.filepath)
	}

	if err != nil {
		return fmt.Errorf(
			"failed to write docker-compose file: %w",
			errors.Join(err, os.Remove(f.Name())),
		)
	}

	return nil
}

// Start starts the selected services (all services if none are specified) and
// waits for their health checks, or for them to run if they have no health check.
// A zero waitTimeoutSeconds leaves the wait uncapped by Compose.
func (dc *DockerCompose) Start(
	ctx context.Context,
	waitTimeoutSeconds uint,
	services ...string,
) error {
	args := []string{"up", "-d", "--wait"}
	if waitTimeoutSeconds > 0 {
		args = append(args, "--wait-timeout", strconv.FormatUint(uint64(waitTimeoutSeconds), 10))
	}

	args = append(args, "--remove-orphans")
	args = append(args, services...)

	if err := dc.Wrapper(ctx, args...); err != nil {
		return fmt.Errorf("failed to start docker compose: %w", err)
	}

	return nil
}

// WaitForStorage checks HTTP readiness because Storage images do not always
// have a Docker health check or even a shell. Hasura already includes curl.
func (dc *DockerCompose) WaitForStorage(ctx context.Context) error {
	if err := dc.Wrapper(
		ctx, "exec", "-T", "--interactive=false", "graphql",
		"curl", "--fail", "--silent", "--show-error", "--output", "/dev/null",
		"--retry", "90", "--retry-connrefused", "--retry-delay", "2",
		"--retry-max-time", "180", "--max-time", "5",
		fmt.Sprintf("http://storage:%d/healthz", storagePort),
	); err != nil {
		return fmt.Errorf("failed to wait for Storage readiness: %w", err)
	}

	return nil
}

func (dc *DockerCompose) Stop(ctx context.Context, volumes bool) error {
	cmd := exec.CommandContext( //nolint:gosec
		ctx,
		"docker", "compose",
		"--project-directory", dc.workingDir,
		"-f", dc.filepath,
		"-p", dc.projectName,
		"down",
	)
	if volumes {
		cmd.Args = append(cmd.Args, "--volumes")
	}

	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Run(); err != nil {
		return fmt.Errorf("failed to stop docker compose: %w", err)
	}

	return nil
}

func (dc *DockerCompose) Logs(ctx context.Context, extraArgs ...string) error {
	args := []string{ //nolint:prealloc
		"compose",
		"--project-directory", dc.workingDir,
		"-f", dc.filepath,
		"-p", dc.projectName,
		"logs",
	}
	args = append(args, extraArgs...)

	cmd := exec.CommandContext(
		ctx,
		"docker",
		args...,
	)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Run(); err != nil {
		return fmt.Errorf("failed to show logs from docker compose: %w", err)
	}

	return nil
}

func (dc *DockerCompose) Wrapper(ctx context.Context, extraArgs ...string) error {
	args := []string{ //nolint:prealloc
		"compose",
		"--project-directory", dc.workingDir,
		"-f", dc.filepath,
		"-p", dc.projectName,
	}
	args = append(args, extraArgs...)

	cmd := exec.CommandContext(
		ctx,
		"docker",
		args...,
	)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Run(); err != nil {
		return fmt.Errorf("failed to run docker compose: %w", err)
	}

	return nil
}

func (dc *DockerCompose) hasura(ctx context.Context, args ...string) error {
	// These commands run without a terminal or a prompt. Let Compose propagate
	// the Hasura exit status rather than interpreting PTY EOF as success.
	command := slices.Concat(
		[]string{"exec", "-T", "--interactive=false", "console", "hasura-cli"},
		args,
	)

	return dc.Wrapper(ctx, command...)
}

func (dc *DockerCompose) ApplyMetadata(ctx context.Context, endpoint string) error {
	return dc.hasura(ctx, "metadata", "apply", "--endpoint", endpoint, "--skip-update-check")
}

func (dc *DockerCompose) ExportMetadata(ctx context.Context, endpoint string) error {
	return dc.hasura(ctx, "metadata", "export", "--endpoint", endpoint, "--skip-update-check")
}

func (dc *DockerCompose) ReloadMetadata(ctx context.Context) error {
	return dc.hasura(
		ctx,
		"metadata",
		"reload",
		"--endpoint",
		"http://graphql:8080",
		"--skip-update-check",
	)
}

func (dc *DockerCompose) ApplyMigrations(ctx context.Context, endpoint string) error {
	return dc.hasura(
		ctx,
		"migrate",
		"apply",
		"--endpoint",
		endpoint,
		"--all-databases",
		"--skip-update-check",
	)
}

func (dc *DockerCompose) ApplySeeds(ctx context.Context, endpoint string) error {
	return dc.hasura(
		ctx,
		"seed",
		"apply",
		"--endpoint",
		endpoint,
		"--all-databases",
		"--skip-update-check",
	)
}

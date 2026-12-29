package dockercompose

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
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

func (dc *DockerCompose) WriteComposeFile(composeFile *ComposeFile) error {
	f, err := os.Create(dc.filepath)
	if err != nil {
		return fmt.Errorf("failed to create docker-compose file: %w", err)
	}
	defer f.Close()

	b, err := yaml.Marshal(composeFile)
	if err != nil {
		return fmt.Errorf("failed to marshal docker-compose file: %w", err)
	}

	if _, err := f.Write(b); err != nil {
		return fmt.Errorf("failed to write docker-compose file: %w", err)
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

// RemoveEngineTraefik releases the private aliases before standalone services start.
// Check the project's containers because different projects can share a Compose file.
func (dc *DockerCompose) RemoveEngineTraefik(ctx context.Context) error {
	cmd := exec.CommandContext( //nolint:gosec // The project name is part of a single label filter.
		ctx, "docker", "ps", "--all", "--quiet",
		"--filter", "label=com.docker.compose.project="+dc.projectName,
		"--filter", "label=com.docker.compose.service=traefik",
		"--filter", "label="+engineRoutesLabel+"=true",
	)
	cmd.Stderr = os.Stderr

	ids, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("looking up engine Traefik: %w", err)
	}

	if len(bytes.TrimSpace(ids)) == 0 {
		return nil
	}

	if err := dc.Wrapper(ctx, "rm", "--stop", "--force", "traefik"); err != nil {
		return fmt.Errorf("removing engine Traefik: %w", err)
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

// WaitForEngineRoutes waits for Traefik to load both private routes after the
// engine becomes healthy. Older Hasura images ship curl without retries for 404s.
func (dc *DockerCompose) WaitForEngineRoutes(ctx context.Context) error {
	const probe = `while :; do
    ready=true
    for url in "$@"; do
        curl --fail --silent --output /dev/null --max-time 5 "$url" || ready=false
    done
    [ "$ready" = true ] && exit 0
    sleep 2
done`

	routes := privateEngineRoutes()
	urls := make([]string, len(routes))

	for i, route := range routes {
		addr := net.JoinHostPort(route.host, strconv.FormatUint(uint64(route.port), 10))
		urls[i] = "http://" + addr + "/healthz"
	}

	args := slices.Concat([]string{
		"exec", "-T", "--interactive=false", "graphql",
		"timeout", "180", "sh", "-c", probe, "sh",
	}, urls)
	if err := dc.Wrapper(ctx, args...); err != nil {
		return fmt.Errorf("failed to wait for private Auth and Storage routes: %w", err)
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

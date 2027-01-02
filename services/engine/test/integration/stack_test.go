//go:build integration

// Package integration_test exercises the packaged engine over its real HTTP and ingress listeners.
package integration_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

type stack struct {
	project, admin, jwtKey, version string
	env                             []string
	direct, ingress, private        endpoint
}

func secret() string {
	var b [32]byte
	rand.Read(b[:])

	return hex.EncodeToString(b[:])
}

func newStack(t *testing.T) *stack {
	t.Helper()

	image := os.Getenv("ENGINE_IMAGE")
	if !strings.Contains(filepath.Base(image), ":") || strings.HasPrefix(image, "-") {
		t.Fatal("set ENGINE_IMAGE with an explicit tag or digest")
	}

	s := &stack{project: "engine-it-" + secret()[:16], admin: secret(), jwtKey: secret()}
	password := secret()
	s.env = append(
		os.Environ(),
		"COMPOSE_PROJECT_NAME="+s.project,
		"ENGINE_USER=12345:12345",
		"ADMIN_SECRET="+s.admin,
		"DB_PASSWORD="+password,
		"DATABASE_URL=postgres://postgres:"+password+"@postgres:5432/postgres?sslmode=disable",
		`JWT_SECRET={"type":"HS256","key":"`+s.jwtKey+`"}`,
		"AUTH_KEY="+secret(),
		"S3_USER="+secret()[:16],
		"S3_PASSWORD="+secret(),
	)
	// Run first so Docker can pull a published tag that isn't cached locally.
	output := s.docker(t, nil, "run", "--rm", image, "--version")

	var ok bool

	s.version, ok = strings.CutPrefix(output, "nhost-engine version ")
	if !ok || s.version == "" {
		t.Fatal("unexpected engine --version output")
	}

	id := s.docker(t, nil, "image", "inspect", "--format", "{{.Id}}", image)
	t.Logf("%s: %s %s version %s", s.project, image, id, s.version)
	t.Cleanup(func() { s.compose(t, "down", "-v", "--remove-orphans") })
	t.Cleanup(func() {
		if !t.Failed() {
			return
		}

		for id := range strings.FieldsSeq(s.compose(t, "ps", "-aq")) {
			stdout, stderr := s.logs(t, id)
			t.Logf("%s: stdout %d bytes, stderr %d bytes", id, len(stdout), len(stderr))
		}
	})

	return s
}

func (s *stack) up(t *testing.T) {
	t.Helper()
	s.compose(t, "up", "-d", "--wait", "--wait-timeout", "150")
	s.direct = endpoint{addr: s.compose(t, "port", "engine", "8000")}
	s.ingress = endpoint{
		addr: s.compose(t, "port", "traefik", "80"),
		hosts: map[string]string{
			"auth":    "auth.localhost",
			"storage": "storage.localhost",
			"graphql": "graphql.localhost",
		},
	}
	s.private = endpoint{
		addr: s.direct.addr,
		hosts: map[string]string{
			"auth":    "hasura-auth-service:4000",
			"storage": "hasura-storage-service:5000",
		},
	}
}

func (s *stack) compose(t *testing.T, args ...string) string {
	t.Helper()

	return s.composeInput(t, nil, args...)
}

func (s *stack) composeInput(t *testing.T, stdin io.Reader, args ...string) string {
	t.Helper()

	return s.docker(t, stdin, append([]string{"compose"}, args...)...)
}

func (s *stack) sql(t *testing.T, query string, args ...string) string {
	t.Helper()

	command := []string{
		"exec",
		"-T",
		"postgres",
		"psql",
		"-U",
		"postgres",
		"-qAt",
		"-v",
		"ON_ERROR_STOP=1",
	}

	return s.composeInput(t, strings.NewReader(query), slices.Concat(command, args)...)
}

func (s *stack) docker(t *testing.T, stdin io.Reader, args ...string) string {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()

	command := args
	if args[0] == "compose" {
		command = append([]string{"compose", "-p", s.project, "-f", "compose.yaml"}, args[1:]...)
	}

	cmd := exec.CommandContext(ctx, "docker", command...)
	cmd.Env = s.env
	cmd.Stdin = stdin

	out, err := cmd.Output()
	if err != nil {
		t.Fatal(s.dockerFailure(args, err))
	}

	return strings.TrimSpace(string(out))
}

func (s *stack) dockerFailure(args []string, err error) string {
	operation, target := args[0], "engine"
	switch operation {
	case "compose":
		operation += " " + args[1]

		var services []string
		for _, name := range []string{"engine", "traefik", "postgres", "hasura", "minio", "auth", "storage", "constellation"} {
			if slices.Contains(args[2:], name) {
				services = append(services, name)
			}
		}

		target = "stack"
		if len(services) != 0 {
			target = strings.Join(services, ", ")
		}
	case "image":
		operation = "image inspect"
	}

	message := fmt.Sprintf("docker %s (%s): %v", operation, target, err)

	exit, ok := errors.AsType[*exec.ExitError](err)
	if !ok {
		return message
	}

	// Attached processes can echo container output or SQL data. Compose run also takes -e overrides.
	switch operation {
	case "compose up", "compose down", "compose stop", "compose port", "compose ps",
		"image inspect", "inspect", "wait", "kill", "rm":
	default:
		return message
	}

	// Redact before taking the tail: Compose progress precedes the failure reason.
	text := string(exit.Stderr)
	if s.jwtKey != "" {
		text = strings.ReplaceAll(text, s.jwtKey, "[redacted]")
	}

	// Stack credentials are appended after the inherited environment. Mask them first.
	for _, entry := range slices.Backward(s.env) {
		_, value, _ := strings.Cut(entry, "=")
		if len(value) >= 4 { // Skip common short values such as 0 and 1.
			text = strings.ReplaceAll(text, value, "[redacted]")
		}
	}

	text = strings.TrimSpace(text)
	if text == "" {
		return message
	}

	return message + "\n" + text[max(0, len(text)-4096):]
}

func TestDockerFailure(t *testing.T) {
	t.Parallel()

	s := &stack{
		jwtKey: "synthetic-key",
		env: []string{
			"ADMIN_SECRET=synthetic-admin",
			"DB_PASSWORD=synthetic-db",
			"S3_USER=synthetic-user",
		},
	}
	cmd := exec.CommandContext(t.Context(), "sh", "-c", "echo private-stdout; exit 7")
	_, err := cmd.Output()

	exit, ok := errors.AsType[*exec.ExitError](err)
	if !ok {
		t.Fatalf("expected exit error, got %v", err)
	}

	exit.Stderr = []byte("  unhealthy: synthetic-admin synthetic-db synthetic-key synthetic-user  ")

	tests := []struct {
		name string
		args []string
		want string
	}{
		{
			"compose",
			[]string{"compose", "up", "--wait", "engine"},
			"docker compose up (engine): exit status 7\nunhealthy: [redacted] [redacted] [redacted] [redacted]",
		},
		{
			"override",
			[]string{"compose", "run", "-e", "PRIVATE=synthetic-override", "engine"},
			"docker compose run (engine): exit status 7",
		},
		{
			"sql",
			[]string{"compose", "exec", "-T", "postgres", "psql"},
			"docker compose exec (postgres): exit status 7",
		},
		{
			"attached",
			[]string{"run", "--rm", "private-image"},
			"docker run (engine): exit status 7",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, s.dockerFailure(tt.args, err))
		})
	}

	long := *exit
	long.Stderr = []byte(strings.Repeat("x", 5000) + "synthetic-db" + strings.Repeat("y", 4090))
	message := s.dockerFailure([]string{"wait", "private-id"}, &long)
	header, excerpt, _ := strings.Cut(message, "\n")
	assert.Equal(t, "docker wait (engine): exit status 7", header)
	assert.Len(t, excerpt, 4096)
	assert.NotContains(t, excerpt, "-db")
}

func (s *stack) logs(t *testing.T, id string) ([]byte, []byte) {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, "docker", "logs", id)

	var stdout, stderr bytes.Buffer

	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	check(t, cmd.Run())

	return stdout.Bytes(), stderr.Bytes()
}

func check(t *testing.T, err error) {
	t.Helper()

	if err != nil {
		t.Fatal(err)
	}
}

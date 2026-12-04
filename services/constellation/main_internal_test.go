//go:build unix

package main

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

const runStandalone = "NHOST_TEST_RUN_CONSTELLATION_MAIN"

func TestMain(m *testing.M) {
	if os.Getenv(runStandalone) == "1" {
		main()

		return
	}

	os.Exit(m.Run())
}

func TestStandaloneSIGTERM(t *testing.T) {
	t.Parallel()

	metadata := filepath.Join(t.TempDir(), "metadata.toml")
	if err := os.WriteFile(metadata, []byte("databases = []\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	var config net.ListenConfig

	listener, err := config.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	address := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}

	// Leave time for both startup and shutdown, and kill the subprocess on failure.
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()

	process := exec.CommandContext(ctx, executable, "serve",
		"--bind-address", address,
		"--metadata-path", metadata,
		"--admin-secret", "test-admin-secret",
		"--jwt-secret", `{"type":"HS256","key":"test-jwt-secret-32-bytes-long-1234"}`,
		"--hasura-upstream-url", "",
	)
	process.Env = standaloneEnv()
	process.WaitDelay = time.Second

	var output bytes.Buffer

	process.Stdout, process.Stderr = &output, &output
	if err := process.Start(); err != nil {
		t.Fatal(err)
	}

	var waitErr error

	done := make(chan struct{})
	go func() {
		defer close(done)

		waitErr = process.Wait()
	}()

	t.Cleanup(func() {
		<-done

		if t.Failed() {
			t.Logf("subprocess exit: %v\n%s", waitErr, &output)
		}
	})

	waitForStandalone(ctx, t, done, "http://"+address+"/healthz")

	if err := process.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}

	select {
	case <-done:
		if waitErr != nil {
			t.Errorf("expected successful exit after SIGTERM: %v", waitErr)
		}
	case <-ctx.Done():
		t.Errorf("waiting for exit after SIGTERM: %v", ctx.Err())
	}
}

func TestMetadataExportSIGTERM(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	// The .toml suffix makes FromDetect read the FIFO itself.
	from := filepath.Join(dir, "input.toml")
	to := filepath.Join(dir, "output.toml")

	if err := syscall.Mkfifo(from, 0o600); err != nil {
		t.Fatal(err)
	}

	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()

	process := exec.CommandContext(
		ctx,
		executable,
		"metadata",
		"export",
		"--from",
		from,
		"--to",
		to,
	)
	process.Env = standaloneEnv()
	process.WaitDelay = time.Second

	var output bytes.Buffer

	process.Stdout, process.Stderr = &output, &output
	if err := process.Start(); err != nil {
		t.Fatal(err)
	}

	var waitErr error

	done := make(chan struct{})
	go func() {
		defer close(done)

		waitErr = process.Wait()
	}()

	t.Cleanup(func() {
		<-done

		if t.Failed() {
			t.Logf("subprocess exit: %v\n%s", waitErr, &output)
		}
	})

	waitForFIFOReader(ctx, t, done, from)

	if err := process.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}

	select {
	case <-done:
		status, ok := process.ProcessState.Sys().(syscall.WaitStatus)
		if !ok || !status.Signaled() || status.Signal() != syscall.SIGTERM {
			t.Errorf("expected metadata export to be terminated by SIGTERM: %v", waitErr)
		}
	case <-ctx.Done():
		t.Fatalf("waiting for metadata export to terminate after SIGTERM: %v", ctx.Err())
	}

	if _, err := os.Stat(to); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("expected no metadata export output file, stat returned: %v", err)
	}
}

func waitForFIFOReader(ctx context.Context, t *testing.T, done <-chan struct{}, path string) {
	t.Helper()

	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()

	for {
		// A nonblocking writer open succeeds only once the child has opened the FIFO
		// for reading. Keep the writer open without sending data, so the read cannot
		// finish before the signal.
		fd, err := syscall.Open(path, syscall.O_WRONLY|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
		if err == nil {
			t.Cleanup(func() {
				if err := syscall.Close(fd); err != nil {
					t.Error(err)
				}
			})

			return
		}

		if !errors.Is(err, syscall.ENXIO) {
			t.Fatalf("opening metadata FIFO writer: %v", err)
		}

		select {
		case <-done:
			t.Fatal("metadata export exited before opening the FIFO")
		case <-ctx.Done():
			t.Fatalf("waiting for metadata export to open the FIFO: %v", ctx.Err())
		case <-ticker.C:
		}
	}
}

func standaloneEnv() []string {
	var env []string
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(entry, "CONSTELLATION_") &&
			!strings.HasPrefix(entry, runStandalone+"=") {
			env = append(env, entry)
		}
	}

	return append(env, runStandalone+"=1")
}

func waitForStandalone(ctx context.Context, t *testing.T, done <-chan struct{}, url string) {
	t.Helper()

	client := &http.Client{Timeout: time.Second}
	defer client.CloseIdleConnections()

	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()

	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			t.Fatal(err)
		}

		if resp, err := client.Do(req); err == nil {
			if err := resp.Body.Close(); err != nil {
				t.Fatal(err)
			}

			if resp.StatusCode == http.StatusOK {
				return
			}
		}

		select {
		case <-done:
			t.Fatal("standalone exited before readiness")
		case <-ctx.Done():
			t.Fatalf("waiting for standalone readiness: %v", ctx.Err())
		case <-ticker.C:
		}
	}
}

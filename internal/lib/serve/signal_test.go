//go:build unix

package serve_test

import (
	"bufio"
	"context"
	"errors"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/nhost/nhost/internal/lib/serve"
)

func TestSignalContextCancellation(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		cancelParent bool
	}{
		{"parent", true},
		{"cleanup", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			parent, cancel := context.WithCancel(t.Context())
			defer cancel()

			ctx, stop := serve.SignalContext(parent)
			defer stop()

			if ctx.Err() != nil {
				t.Fatal("context already canceled")
			}

			if tt.cancelParent {
				cancel()
			} else {
				stop()
			}

			select {
			case <-ctx.Done():
				if !errors.Is(ctx.Err(), context.Canceled) {
					t.Fatalf("expected cancellation, got %v", ctx.Err())
				}
			case <-time.After(time.Second):
				t.Fatal("context not canceled")
			}
		})
	}
}

//nolint:paralleltest,tparallel // Forked children inherit other tests' listening sockets until exec.
func TestSignalContextDuringDrain(t *testing.T) {
	const child = "NHOST_TEST_SIGNAL_CONTEXT_CHILD"
	if os.Getenv(child) == "1" {
		ctx, stop := serve.SignalContext(t.Context())
		t.Cleanup(stop)

		if _, err := os.Stdout.WriteString("ready\n"); err != nil {
			t.Fatal(err)
		}

		<-ctx.Done()

		if _, err := os.Stdout.WriteString("draining\n"); err != nil {
			t.Fatal(err)
		}

		<-time.After(30 * time.Second)
		t.Fatal("drain deadline expired")
	}

	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		sig  syscall.Signal
	}{
		{"SIGINT", syscall.SIGINT},
		{"SIGTERM", syscall.SIGTERM},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()

			cmd := exec.CommandContext(ctx, executable, "-test.run=^TestSignalContextDuringDrain$")

			cmd.Env = append(os.Environ(), child+"=1")
			cmd.Stderr = os.Stderr

			stdout, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}

			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}

			wait := sync.OnceValue(cmd.Wait)
			t.Cleanup(func() {
				if err := wait(); t.Failed() {
					t.Logf("child exit: %v", err)
				}
			})

			output := bufio.NewScanner(stdout)
			for _, marker := range []string{"ready", "draining"} {
				if !output.Scan() || output.Text() != marker {
					t.Fatalf(
						"expected %q, got %q (scan error: %v)",
						marker,
						output.Text(),
						output.Err(),
					)
				}

				if err := cmd.Process.Signal(tt.sig); err != nil {
					t.Fatal(err)
				}
			}

			assertSignalExit(t, cmd.Process, wait, tt.sig)
		})
	}
}

func assertSignalExit(t *testing.T, process *os.Process, wait func() error, sig syscall.Signal) {
	t.Helper()

	exit := make(chan error, 1)
	go func() { exit <- wait() }()

	// The draining marker observes cancellation, not completion of the asynchronous
	// signal handler restoration. Retry only while the child is still running.
	retry := time.NewTicker(20 * time.Millisecond)
	defer retry.Stop()

	deadline := time.After(3 * time.Second)
	for {
		select {
		case err := <-exit:
			exitErr, ok := errors.AsType[*exec.ExitError](err)
			if !ok {
				t.Fatalf("expected signal exit, got %v", err)
			}

			status, ok := exitErr.Sys().(syscall.WaitStatus)
			if !ok || !status.Signaled() || status.Signal() != sig {
				t.Fatalf("expected termination by %v, got %v", sig, err)
			}

			return
		case <-retry.C:
			if err := process.Signal(sig); err != nil && !errors.Is(err, os.ErrProcessDone) {
				t.Fatal(err)
			}
		case <-deadline:
			t.Fatalf("child still draining after repeated %v", sig)
		}
	}
}

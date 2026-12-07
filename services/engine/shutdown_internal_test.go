package main

import (
	"bufio"
	"context"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/nhost/nhost/internal/lib/serve"
)

const subprocessBudget = 200 * time.Millisecond

func TestEngineShutdownExit(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		blocked string
		drained string
		pending string
	}{
		{"handler", "storage", "auth"},
		{"close", "auth", "storage"},
	} {
		t.Run(tt.blocked, func(t *testing.T) {
			t.Parallel()

			output := shutdownEngineChild(t, tt.blocked)
			assertEngineDeadline(t, output, "drain", tt.pending)

			if interrupted := strings.Contains(
				output,
				`"msg":"interrupted remaining HTTP requests"`,
			); interrupted != (tt.blocked == "handler") {
				t.Errorf("incorrect HTTP interruption log for blocked %s:\n%s", tt.blocked, output)
			}

			if !strings.Contains(
				output,
				`"msg":"fixture closed","listener":"`+tt.drained+`"`,
			) {
				t.Errorf("independent service did not close:\n%s", output)
			}

			if tt.blocked == "handler" &&
				strings.Contains(output, `"msg":"fixture closed","listener":"auth"`) {
				t.Errorf("closed Auth while its handler was still running:\n%s", output)
			}

			if tt.blocked == "close" &&
				!strings.Contains(output, `"msg":"fixture close blocked"`) {
				t.Errorf("blocking close hook never started:\n%s", output)
			}
		})
	}
}

func TestEngineShutdownDuringBuild(t *testing.T) {
	t.Parallel()

	output := shutdownEngineChild(t, "build")
	assertEngineDeadline(t, output, "build", "storage")
}

func assertEngineDeadline(t *testing.T, output, stage, pending string) {
	t.Helper()

	for line := range strings.SplitSeq(strings.TrimSpace(output), "\n") {
		var event struct {
			Message        string   `json:"msg"`
			Level          string   `json:"level"`
			Stage          string   `json:"stage"`
			Pending        []string `json:"pending"`
			TimeoutNS      int64    `json:"timeout"`
			InvokingExpire bool     `json:"invoking_expire"`
		}
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatalf("decoding shutdown log: %v", err)
		}

		if event.Message == "shutdown deadline exceeded" {
			if event.Level != "ERROR" || event.Stage != stage ||
				!slices.Equal(
					event.Pending,
					[]string{pending},
				) || event.TimeoutNS != subprocessBudget.Nanoseconds() ||
				!event.InvokingExpire {
				t.Errorf("deadline log = %s; want error at %s with stage %q, pending %q and expiry",
					line, subprocessBudget, stage, pending)
			}

			return
		}
	}

	t.Errorf("missing shutdown deadline log:\n%s", output)
}

func shutdownEngineChild(t *testing.T, blocked string) string {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	child := exec.CommandContext(ctx, binary, "-test.run=^TestEngineShutdownChild$")

	child.Env = append(
		os.Environ(),
		"ENGINE_TEST_BLOCKED="+blocked,
		"ENGINE_DEBUG=false",
	)

	stdout, err := child.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}

	if err := child.Start(); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if child.ProcessState == nil {
			cancel()

			var exit *exec.ExitError
			if err := child.Wait(); !errors.As(err, &exit) {
				t.Error(err)
			}
		}
	})

	logs := bufio.NewScanner(stdout)

	if blocked == "build" {
		awaitEngineLog(t, logs, "fixture build blocked")
	} else {
		address := awaitEngineLog(t, logs, "starting server")
		if blocked == "handler" {
			startBlockedRequest(ctx, t, address)
		}
	}

	start := time.Now()

	if err := child.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}

	var output strings.Builder
	for logs.Scan() {
		output.WriteString(logs.Text() + "\n")
	}

	if err := logs.Err(); err != nil {
		t.Error(err)
	}

	var exit *exec.ExitError
	if err := child.Wait(); !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Fatalf("engine exit = %v; want status 1\n%s", err, output.String())
	}

	if elapsed := time.Since(start); elapsed > subprocessBudget+2*time.Second {
		t.Errorf("exit after %v exceeded the shutdown budget plus slack", elapsed)
	}

	return output.String()
}

func awaitEngineLog(t *testing.T, logs *bufio.Scanner, message string) string {
	t.Helper()

	for logs.Scan() {
		var event struct {
			Message string `json:"msg"`
			Address string `json:"address"`
		}
		if err := json.Unmarshal(logs.Bytes(), &event); err != nil {
			t.Fatalf("decoding startup log: %v", err)
		}

		if event.Message == message {
			return event.Address
		}
	}

	t.Fatalf("missing log %q: %v", message, logs.Err())

	return ""
}

func startBlockedRequest(ctx context.Context, t *testing.T, addr string) {
	t.Helper()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+"/auth/", nil)
	if err != nil {
		t.Fatal(err)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}

	if err := resp.Body.Close(); err != nil {
		t.Fatal(err)
	}

	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("handler status = %d; want %d", resp.StatusCode, http.StatusNoContent)
	}
}

func TestEngineShutdownChild(t *testing.T) { //nolint:paralleltest // The subprocess uses t.Setenv.
	blocked := os.Getenv("ENGINE_TEST_BLOCKED")
	if blocked == "" {
		t.Skip("subprocess entry point")
	}

	setEngineConfigEnv(t)

	start := func(ctx context.Context, server *http.Server, opts serve.Options, definitions ...serve.Definition) error {
		definitions[0].Build = shutdownFixture("auth", blocked == "handler", false).Build
		definitions[1].Build = shutdownFixture("storage", false, blocked == "close").Build
		definitions[2].Build = shutdownFixture("constellation", false, false).Build

		if blocked == "build" {
			definitions[1].Build = func(_ context.Context, logger *slog.Logger) (*serve.Service, error) {
				logger.Info("fixture build blocked")

				select {}
			}
		}

		return serve.Run(ctx, server, opts, definitions...)
	}
	command := engineCommand(commandServe(start))
	runMain([]string{
		"nhost-engine", "serve", "--bind", "127.0.0.1:0",
		"--shutdown-timeout", subprocessBudget.String(), "--shutdown-cleanup-reserve", "50ms",
	}, command)
	t.Fatal("engine returned without exiting")
}

func shutdownFixture(name string, blockHandler, blockClose bool) serve.Definition {
	return serve.Definition{
		Name: name,
		Build: func(_ context.Context, logger *slog.Logger) (*serve.Service, error) {
			return &serve.Service{
				Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.WriteHeader(http.StatusNoContent)

					if blockHandler {
						if err := http.NewResponseController(w).Flush(); err != nil {
							logger.ErrorContext(
								r.Context(),
								"flushing fixture response",
								"error",
								err,
							)

							return
						}

						select {}
					}
				}),
				Background: nil,
				Close: func(ctx context.Context) error {
					if blockClose {
						logger.InfoContext(ctx, "fixture close blocked")

						select {}
					}

					logger.InfoContext(ctx, "fixture closed", "listener", name)

					return nil
				},
			}, nil
		},
	}
}

package main

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/nhost/nhost/internal/lib/serve"
)

type logEvent struct {
	Message string         `json:"msg"`
	Level   string         `json:"level"`
	Service string         `json:"service"`
	Source  map[string]any `json:"source"`
}

func logEvents(t *testing.T, output string) []logEvent {
	t.Helper()

	var events []logEvent
	for line := range strings.SplitSeq(strings.TrimSuffix(output, "\n"), "\n") {
		var event logEvent
		// JSON v2 rejects duplicate object names, including a second service tag.
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatalf("invalid JSON log: %v", err)
		}

		if event.Message == "" || event.Level == "" {
			t.Fatalf("incomplete log: %s", line)
		}

		events = append(events, event)
	}

	return events
}

func TestEngineLogs(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestEngineLoggingChild$")

	child.Env = append(os.Environ(), "ENGINE_LOG_CHILD=1")
	output, err := child.Output()

	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Fatalf("engine exit: %v", err)
	}

	seen := map[string]int{}
	for _, event := range logEvents(t, string(output)) {
		switch event.Message {
		case "build", "request", "cleanup":
			seen[event.Service+":"+event.Message]++
		case "http warning":
			if event.Level != "WARN" {
				t.Errorf("HTTP level = %s", event.Level)
			}
		}

		if event.Message == "nhost-engine failed" && event.Source == nil {
			t.Errorf("missing debug source on %q", event.Message)
		}

		seen[event.Message]++
	}

	for _, service := range []string{"auth", "storage", "constellation"} {
		for _, stage := range []string{"build", "request", "cleanup"} {
			if seen[service+":"+stage] != 1 {
				t.Errorf("expected one %s event for %s, got %v", stage, service, seen)
			}
		}
	}

	for _, msg := range []string{"default logger", "standard logger", "http warning", "server stopped", "nhost-engine failed"} {
		if seen[msg] != 1 {
			t.Errorf("expected one %q event, got %v", msg, seen)
		}
	}
}

//nolint:paralleltest // Subprocess sets the environment and process logger.
func TestEngineLoggingChild(t *testing.T) {
	if os.Getenv("ENGINE_LOG_CHILD") == "" {
		t.Skip("subprocess entry point")
	}

	setEngineConfigEnv(t)
	runMain(
		[]string{"nhost-engine", "serve", "--debug", "--bind", "127.0.0.1:0"},
		startLoggingFixture,
	)
	t.Fatal("expected terminal error")
}

func startLoggingFixture(
	ctx context.Context,
	server *http.Server,
	opts serve.Options,
	defs ...serve.Definition,
) error {
	slog.DebugContext(ctx, "default logger")
	log.Print("standard logger")
	server.ErrorLog.Print("http warning")

	defs = defs[:3] // Only embedded services have service-specific loggers.

	// The first worker sees the installed mux. Returning initiates a clean drain.
	requests := func(ctx context.Context) error {
		for _, route := range defs {
			req := httptest.NewRequestWithContext(ctx, http.MethodGet, route.Patterns[0], nil)
			server.Handler.ServeHTTP(httptest.NewRecorder(), req)
		}

		return ctx.Err()
	}
	for i, def := range defs {
		var worker func(context.Context) error
		if i == 0 {
			worker = requests
		}

		def.Timeouts = nil
		def.Build = func(ctx context.Context, logger *slog.Logger) (*serve.Service, error) {
			logger.InfoContext(ctx, "build")

			return &serve.Service{
				Handler: http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
					logger.InfoContext(r.Context(), "request")
				}),
				Background: worker,
				Close: func(ctx context.Context) error {
					logger.InfoContext(ctx, "cleanup")
					return nil
				},
			}, nil
		}
		defs[i] = engineRoute(def.Patterns[0], def, nil)
	}

	if err := serve.Run(ctx, server, opts, defs...); err != nil {
		return fmt.Errorf("running logging fixture: %w", err)
	}

	return context.DeadlineExceeded
}

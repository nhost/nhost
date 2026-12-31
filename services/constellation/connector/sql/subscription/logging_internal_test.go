package subscription

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
	"time"

	oapimw "github.com/nhost/nhost/internal/lib/oapi/middleware"
)

func TestManagerLogging(t *testing.T) { //nolint:paralleltest // Replaces the process logger.
	var fallback, managed bytes.Buffer

	previous := slog.Default()
	defer slog.SetDefault(previous)

	slog.SetDefault(slog.New(slog.NewJSONHandler(&fallback, nil)))
	manager := slog.New(slog.NewJSONHandler(&managed, nil))
	request := manager.With("request", "test")

	ctx := t.Context()
	if subscriptionLogger(ctx, manager) != manager ||
		subscriptionLogger(oapimw.LoggerToContext(ctx, request), manager) != request {
		t.Fatal("expected request logger when available, otherwise manager logger")
	}

	live := newCohortManager(nil, nil, time.Second, manager)
	stream := newStreamCohortManager(nil, nil, time.Second, manager)

	live.stopPolling(ctx)
	stream.stopPolling(ctx)

	for _, msg := range []string{"shutting down cohort manager", "shutting down stream cohort manager"} {
		if !strings.Contains(managed.String(), msg) {
			t.Errorf("missing %q in manager log: %s", msg, &managed)
		}
	}

	if fallback.Len() != 0 {
		t.Errorf("unexpected default log: %s", &fallback)
	}
}

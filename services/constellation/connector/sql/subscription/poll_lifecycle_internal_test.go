package subscription

import (
	"context"
	"log/slog"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/vektah/gqlparser/v2/ast"

	"github.com/nhost/nhost/services/constellation/connector/sql/graphql/queries/core"
	sub "github.com/nhost/nhost/services/constellation/subscription"
)

type splitPollExecutor struct {
	QueryExecutor

	started   chan struct{}
	cancelled chan struct{}
	release   chan struct{}
}

func (e splitPollExecutor) ExecuteMultiplexedQueryWithCursor(
	ctx context.Context,
	_ core.SQLOperation,
	_ []string,
	_ map[string][]any,
	_ map[string]any,
	_ *slog.Logger,
) ([]MultiplexedResult, error) {
	close(e.started)

	select {
	case <-ctx.Done():
		close(e.cancelled)
		<-e.release
	case <-e.release:
	}

	return nil, nil
}

type lifecyclePollBuilder struct{ QueryBuilder }

func (lifecyclePollBuilder) BuildQuery(
	_ *ast.OperationDefinition,
	_ ast.FragmentDefinitionList,
	_ map[string]any,
	_ string,
	_ map[string]any,
) ([]core.SQLOperation, error) {
	return []core.SQLOperation{{SQL: "SELECT 1"}}, nil
}

func TestShutdownJoinsRemovedSplitCohortPoll(t *testing.T) {
	t.Parallel()

	logger := slog.New(slog.DiscardHandler)
	executor := splitPollExecutor{
		QueryExecutor: nil, started: make(chan struct{}),
		cancelled: make(chan struct{}), release: make(chan struct{}),
	}

	release := sync.OnceFunc(func() { close(executor.release) })
	defer release()

	h := NewHandler(executor, lifecyclePollBuilder{QueryBuilder: nil}, time.Minute, logger)
	m := h.streamCohortMgr
	key, src := newStreamCohortForTest(map[string]any{"id": 5})
	pending := newStreamCohortSubscription("split", nil, nil, map[string]any{"id": 7})
	m.cohorts[key.String()] = src
	src.startPolling()
	src.addSubscription(pending)
	src.endPolling()
	m.processNewSubscribers(t.Context(), src, logger)

	select {
	case <-executor.started:
	case <-time.After(2 * time.Second):
		t.Fatal("split cohort did not start polling")
	}

	h.Stop(t.Context(), pending.id)

	done := make(chan struct{})
	go func() {
		h.Shutdown(t.Context())
		close(done)
	}()

	select {
	case <-executor.cancelled:
	case <-done:
		t.Fatal("Shutdown returned before cancelling the removed split poll")
	case <-time.After(2 * time.Second):
		t.Fatal("removed split poll was not cancelled")
	}

	select {
	case <-done:
		t.Fatal("Shutdown returned while the split poll was still executing")
	case <-time.After(30 * time.Millisecond):
	}

	release()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Shutdown did not join the released split poll")
	}
}

type cancelledPollExecutor struct {
	started chan struct{}
}

func (e cancelledPollExecutor) ExecuteMultiplexedQuery(
	ctx context.Context,
	_ core.SQLOperation,
	_ []string,
	_ map[string][]any,
	_ *slog.Logger,
) ([]MultiplexedResult, error) {
	return e.waitForCancellation(ctx)
}

func (e cancelledPollExecutor) ExecuteMultiplexedQueryWithCursor(
	ctx context.Context,
	_ core.SQLOperation,
	_ []string,
	_ map[string][]any,
	_ map[string]any,
	_ *slog.Logger,
) ([]MultiplexedResult, error) {
	return e.waitForCancellation(ctx)
}

func (e cancelledPollExecutor) waitForCancellation(
	ctx context.Context,
) ([]MultiplexedResult, error) {
	e.started <- struct{}{}

	<-ctx.Done()

	return nil, ctx.Err() //nolint:wrapcheck // Exercise the raw cancellation error from the executor.
}

func TestShutdownDoesNotBroadcastPollCancellation(t *testing.T) {
	t.Parallel()

	const cohortCount = 300

	logger := slog.New(slog.DiscardHandler)
	executor := cancelledPollExecutor{started: make(chan struct{}, 2*cohortCount)}

	h := NewHandler(executor, lifecyclePollBuilder{QueryBuilder: nil}, time.Minute, logger)
	defer h.Shutdown(t.Context())

	liveUpdates := make([]<-chan sub.Update, 0, cohortCount)
	streamUpdates := make([]<-chan sub.Update, 0, cohortCount)

	for i := range cohortCount {
		id := strconv.Itoa(i)
		req := sub.Request{
			ID:               id,
			QueryString:      id,
			Operation:        nil,
			Fragments:        nil,
			OperationName:    "",
			Role:             "user",
			Variables:        nil,
			SessionVariables: nil,
		}

		live, err := h.cohortMgr.addSubscription(t.Context(), req, logger)
		if err != nil {
			t.Fatalf("adding live subscription %s: %v", id, err)
		}

		stream, err := h.streamCohortMgr.addSubscription(
			t.Context(), req, map[string]any{"id": 0}, []string{"id"}, logger,
		)
		if err != nil {
			t.Fatalf("adding stream subscription %s: %v", id, err)
		}

		liveUpdates = append(liveUpdates, live)
		streamUpdates = append(streamUpdates, stream)
	}

	// Every poll must reach the executor before shutdown cancels the managers.
	deadline := time.After(2 * time.Second)
	for i := range 2 * cohortCount {
		select {
		case <-executor.started:
		case <-deadline:
			t.Fatalf("only %d polls started before the deadline", i)
		}
	}

	h.Shutdown(t.Context())

	for _, group := range []struct {
		name     string
		channels []<-chan sub.Update
	}{
		{name: "live", channels: liveUpdates},
		{name: "stream", channels: streamUpdates},
	} {
		var (
			failures int
			firstErr error
		)
		for _, updates := range group.channels {
			for update := range updates {
				if update.Error != nil {
					failures++

					if firstErr == nil {
						firstErr = update.Error
					}
				}
			}
		}

		if failures > 0 {
			t.Errorf(
				"shutdown delivered %d %s poll errors; first: %v",
				failures,
				group.name,
				firstErr,
			)
		}
	}
}

package controller

import (
	"bytes"
	"context"
	"log/slog"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nhost/nhost/services/constellation/connector"
	connectormock "github.com/nhost/nhost/services/constellation/connector/mock"
	"github.com/nhost/nhost/services/constellation/metadata"
	metadatamock "github.com/nhost/nhost/services/constellation/metadata/mock"
	"github.com/nhost/nhost/services/constellation/subscription"
	subscriptionmock "github.com/nhost/nhost/services/constellation/subscription/mock"
	"go.uber.org/mock/gomock"
)

// --- controllerState tests ------------------------------------------------

func TestControllerState_Shutdown(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)

	h1 := subscriptionmock.NewMockHandler(ctrl)
	h1.EXPECT().Shutdown(gomock.Any())

	h2 := subscriptionmock.NewMockHandler(ctrl)
	h2.EXPECT().Shutdown(gomock.Any())

	state := &controllerState{
		subHandlers: map[string]subscription.Handler{
			"db1": h1,
			"db2": h2,
		},
		done: make(chan struct{}),
	}

	state.shutdown(context.Background())
}

func TestControllerState_Shutdown_NilHandler(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)

	h := subscriptionmock.NewMockHandler(ctrl)
	h.EXPECT().Shutdown(gomock.Any())

	state := &controllerState{
		subHandlers: map[string]subscription.Handler{
			"db1": nil,
			"db2": h,
		},
		done: make(chan struct{}),
	}

	// Should not panic on nil handler.
	state.shutdown(context.Background())
}

func TestControllerState_CloseConnectors(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)

	conn1 := connectormock.NewMockConnector(ctrl)
	conn1.EXPECT().Close()

	conn2 := connectormock.NewMockConnector(ctrl)
	conn2.EXPECT().Close()

	state := &controllerState{
		connectors: map[string]connector.Connector{
			"db1": conn1,
			"db2": conn2,
		},
		done: make(chan struct{}),
	}

	state.shutdown(t.Context())
}

// --- swapState tests ------------------------------------------------------

func TestSwapState(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)

	oldHandler := subscriptionmock.NewMockHandler(ctrl)
	shutdownDone := make(chan struct{})
	oldHandler.EXPECT().Shutdown(gomock.Any()).Do(func(_ context.Context) {
		close(shutdownDone)
	})

	closed := make(chan struct{})
	oldConn := connectormock.NewMockConnector(ctrl)
	oldConn.EXPECT().Close().Do(func() { close(closed) })

	oldState := &controllerState{
		subHandlers: map[string]subscription.Handler{"db": oldHandler},
		connectors:  map[string]connector.Connector{"db": oldConn},
		done:        make(chan struct{}),
	}

	newState := &controllerState{
		done: make(chan struct{}),
	}

	c := &Controller{
		logger: slog.Default(),
	}
	c.state.Store(oldState)

	c.swapState(t.Context(), newState, slog.Default())

	if c.state.Load() != newState {
		t.Error("state should have been swapped")
	}

	// Wait for background goroutine to call Shutdown.
	select {
	case <-shutdownDone:
	case <-time.After(2 * time.Second):
		t.Fatal("old handler Shutdown was not called in time")
	}

	// Connector teardown follows subscription shutdown in the background.
	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Fatal("old connector Close was not called in time")
	}
}

func TestSwapState_WaitsForInflightRequestBeforeClosingConnectors(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)

	closed := make(chan struct{})
	oldConn := connectormock.NewMockConnector(ctrl)
	oldConn.EXPECT().Close().Do(func() { close(closed) })

	oldState := &controllerState{
		connectors: map[string]connector.Connector{"db": oldConn},
		done:       make(chan struct{}),
	}

	c := &Controller{logger: slog.Default()}
	c.state.Store(oldState)

	state, release := c.acquireState()
	if state != oldState {
		t.Fatal("acquireState did not return the current state")
	}

	c.swapState(t.Context(), &controllerState{done: make(chan struct{})}, slog.Default())

	select {
	case <-closed:
		t.Fatal("old connectors were closed while a request still held the state")
	case <-time.After(100 * time.Millisecond):
	}

	release()

	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Fatal("old connectors were not closed after the request released the state")
	}
}

func TestSwapState_RetirementTimeoutWarnsWithoutClosingConnectors(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		const warning = "retired controller snapshot is still shutting down"

		var logs bytes.Buffer

		logger := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelWarn}))
		ctrl := gomock.NewController(t)

		closed := make(chan struct{})
		conn := connectormock.NewMockConnector(ctrl)
		conn.EXPECT().Close().Do(func() { close(closed) }).Times(1)

		c := &Controller{logger: logger}
		c.state.Store(&controllerState{
			connectors: map[string]connector.Connector{"db": conn},
			done:       make(chan struct{}),
		})

		_, release := c.acquireState()

		release = sync.OnceFunc(release)
		defer release()

		c.swapState(t.Context(), &controllerState{done: make(chan struct{})}, logger)

		time.Sleep(retirementWarningAfter + time.Second)
		synctest.Wait()

		if got := strings.Count(logs.String(), warning); got != 1 {
			t.Errorf("warnings after retirement timeout = %d, want 1; logs: %q", got, logs.String())
		}

		time.Sleep(retirementWarningAfter)
		synctest.Wait()

		if got := strings.Count(logs.String(), warning); got != 1 {
			t.Errorf("warnings after another timeout = %d, want 1; logs: %q", got, logs.String())
		}

		select {
		case <-closed:
			t.Fatal("retired connector closed while a request still held the state")
		default:
		}

		release()
		synctest.Wait()

		select {
		case <-closed:
		default:
			t.Fatal("retired connector did not close after the request released the state")
		}
	})
}

func TestSwapState_ParentCancellationDoesNotInterruptDrain(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name             string
		cancelBeforeSwap bool
	}{
		{name: "cancelled before swap", cancelBeforeSwap: true},
		{name: "cancelled during drain", cancelBeforeSwap: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctrl := gomock.NewController(t)

			shutdownContext := make(chan context.Context, 1)
			oldHandler := subscriptionmock.NewMockHandler(ctrl)
			oldHandler.EXPECT().Shutdown(gomock.Any()).Do(func(ctx context.Context) {
				shutdownContext <- ctx
			})

			closed := make(chan struct{})
			oldConn := connectormock.NewMockConnector(ctrl)
			oldConn.EXPECT().Close().Do(func() { close(closed) })

			oldState := &controllerState{
				subHandlers: map[string]subscription.Handler{"db": oldHandler},
				connectors:  map[string]connector.Connector{"db": oldConn},
				done:        make(chan struct{}),
			}

			c := &Controller{logger: slog.Default()}
			c.state.Store(oldState)

			_, release := c.acquireState()

			release = sync.OnceFunc(release)
			defer release()

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			if tt.cancelBeforeSwap {
				cancel()
			}

			c.swapState(ctx, &controllerState{done: make(chan struct{})}, slog.Default())

			var subscriptionCtx context.Context

			select {
			case subscriptionCtx = <-shutdownContext:
			case <-time.After(2 * time.Second):
				t.Fatal("old subscription handler shutdown did not start")
			}

			select {
			case <-closed:
				t.Fatal("old connectors were closed while a request still held the state")
			case <-time.After(100 * time.Millisecond):
			}

			cancel()

			select {
			case <-subscriptionCtx.Done():
			case <-time.After(2 * time.Second):
				t.Fatal("parent cancellation did not reach subscription shutdown")
			}

			select {
			case <-closed:
				t.Fatal(
					"parent cancellation closed old connectors while a request still held the state",
				)
			case <-time.After(100 * time.Millisecond):
			}

			release()

			select {
			case <-closed:
			case <-time.After(2 * time.Second):
				t.Fatal("old connectors were not closed after the request released the state")
			}
		})
	}
}

func TestClose_SealsBeforeWaitingForHolders(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)

	closed := make(chan struct{})
	conn := connectormock.NewMockConnector(ctrl)
	conn.EXPECT().Close().Do(func() { close(closed) })

	state := &controllerState{
		connectors: map[string]connector.Connector{"db": conn},
		done:       make(chan struct{}),
	}

	c := &Controller{logger: slog.Default()}
	c.state.Store(state)

	_, release := c.acquireState()

	release = sync.OnceFunc(release)
	defer release()

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	go c.Close(ctx)

	select {
	case <-state.done:
	case <-time.After(2 * time.Second):
		t.Fatal("Close did not signal current state")
	}

	if acquired, releaseNew := c.acquireState(); acquired != nil {
		releaseNew()
		t.Error("Close admitted a new holder while waiting for the original holder")
	}

	select {
	case <-closed:
		t.Fatal("connectors were closed on shutdown while a request still held the state")
	case <-time.After(100 * time.Millisecond):
	}

	release()

	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Fatal("connectors were not closed on shutdown after the request released the state")
	}
}

func TestAcquireState_ConcurrentReloadsNeverExposeClosedConnectors(t *testing.T) {
	t.Parallel()

	const (
		reloads  = 50
		requests = 8
	)

	ctrl := gomock.NewController(t)
	logger := slog.New(slog.DiscardHandler)

	states := make([]*controllerState, reloads+1)
	closed := make(map[*controllerState]*atomic.Bool, reloads+1)

	for i := range states {
		flag := &atomic.Bool{}
		conn := connectormock.NewMockConnector(ctrl)
		conn.EXPECT().Close().Do(func() { flag.Store(true) }).MaxTimes(1)

		states[i] = &controllerState{
			connectors: map[string]connector.Connector{"db": conn},
			done:       make(chan struct{}),
		}
		closed[states[i]] = flag
	}

	c := &Controller{logger: logger}
	c.state.Store(states[0])

	stop := make(chan struct{})

	var wg sync.WaitGroup

	for range requests {
		wg.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
				}

				state, release := c.acquireState()
				if closed[state].Load() {
					t.Error("request acquired a state whose connectors were closed")
				}

				runtime.Gosched()

				if closed[state].Load() {
					t.Error("connectors were closed while a request held the state")
				}

				release()
			}
		})
	}

	for _, state := range states[1:] {
		c.swapState(t.Context(), state, logger)
		runtime.Gosched()
	}

	close(stop)
	wg.Wait()

	deadline := time.Now().Add(5 * time.Second)

	for _, state := range states[:reloads] {
		for !closed[state].Load() {
			if time.Now().After(deadline) {
				t.Fatal("old state connectors were not closed after all requests finished")
			}

			time.Sleep(time.Millisecond)
		}
	}
}

// --- Run tests ------------------------------------------------------------

func TestRun_ClosesCurrentStateAfterWatchExits(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		cancelWatch bool
	}{
		{name: "context cancellation", cancelWatch: true},
		{name: "watch channel closes", cancelWatch: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				testRunClosesCurrentState(t, tt.cancelWatch)
			})
		})
	}
}

func TestRun_ClosesCurrentStateAfterWatchPanic(t *testing.T) {
	t.Parallel()

	mocks := gomock.NewController(t)
	conn := connectormock.NewMockConnector(mocks)
	conn.EXPECT().Close().Times(1)

	panicValue := new(int)
	source := metadatamock.NewMockSource(mocks)
	source.EXPECT().
		Watch(gomock.Any()).
		DoAndReturn(func(context.Context) <-chan metadata.Update { panic(panicValue) })

	logger := slog.New(slog.DiscardHandler)
	ctrl := &Controller{source: source, logger: logger}
	ctrl.state.Store(&controllerState{
		connectors: map[string]connector.Connector{"db": conn},
		done:       make(chan struct{}),
	})

	defer func() {
		if got := recover(); got != panicValue {
			t.Errorf("Run panic = %v, want %v", got, panicValue)
		}
	}()

	ctrl.Run(t.Context(), logger)
}

func testRunClosesCurrentState(t *testing.T, cancelWatch bool) {
	t.Helper()

	mocks := gomock.NewController(t)
	shutdown := make(chan context.Context, 1)
	handler := subscriptionmock.NewMockHandler(mocks)
	handler.EXPECT().Shutdown(gomock.Any()).Do(func(ctx context.Context) {
		shutdown <- ctx
	})

	closed := make(chan struct{})
	conn := connectormock.NewMockConnector(mocks)
	conn.EXPECT().Close().Do(func() { close(closed) }).Times(1)

	state := &controllerState{
		subHandlers: map[string]subscription.Handler{"db": handler},
		connectors:  map[string]connector.Connector{"db": conn},
		done:        make(chan struct{}),
	}

	updates := make(chan metadata.Update)
	source := metadatamock.NewMockSource(mocks)
	source.EXPECT().
		Watch(gomock.Any()).
		DoAndReturn(func(ctx context.Context) <-chan metadata.Update {
			if cancelWatch {
				context.AfterFunc(ctx, func() { close(updates) })
			}

			return updates
		})

	logger := slog.New(slog.DiscardHandler)
	c := &Controller{source: source, logger: logger}
	c.state.Store(state)
	_, release := c.acquireState()

	release = sync.OnceFunc(release)
	defer release()

	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	done := make(chan struct{})
	go func() {
		c.Run(ctx, logger)
		close(done)
	}()

	synctest.Wait()

	if cancelWatch {
		cancel()
	} else {
		close(updates)
	}

	synctest.Wait()

	select {
	case <-done:
		t.Fatal("Run returned while a request still held the current state")
	case <-closed:
		t.Fatal("Run closed the connector while a request still held the current state")
	default:
	}

	select {
	case shutdownCtx := <-shutdown:
		if _, ok := shutdownCtx.Deadline(); ok || shutdownCtx.Err() != nil {
			t.Error(
				"current state shutdown inherited the watch deadline or cancellation",
			)
		}
	default:
		t.Fatal("Run did not start current state shutdown after the watch exited")
	}

	release()
	synctest.Wait()

	select {
	case <-done:
	default:
		t.Fatal("Run did not return after the request released the current state")
	}

	select {
	case <-closed:
	default:
		t.Fatal("Run returned without closing the current connector")
	}

	c.Close(ctx) // The mocks expect shutdown and connector close only once.
}

// TestRun_SuccessfulReloadSwapsStateAndClosesOldConnectors exercises the
// happy-path metadata-reload branch of Run end-to-end: a successful update
// drains through the Watch channel, buildState produces a fresh state, the
// pointer is swapped, the old state's done channel is closed, and the old
// connectors are closed in the background. The error branch is covered by
// TestRun_ReloadErrorKeepsCurrentState in controller_test.go; the swap
// mechanics on their own are covered by TestSwapState. This test bridges
// them by going through Run itself.
func TestRun_SuccessfulReloadSwapsStateAndClosesOldConnectors(t *testing.T) {
	t.Parallel()

	gomockCtrl := gomock.NewController(t)

	// Old state: one subscription handler + one connector we expect to be
	// shut down + closed when the reload swap happens.
	oldHandler := subscriptionmock.NewMockHandler(gomockCtrl)
	oldShutdown := make(chan struct{})
	oldHandler.EXPECT().Shutdown(gomock.Any()).Do(func(_ context.Context) {
		close(oldShutdown)
	})

	oldConn := connectormock.NewMockConnector(gomockCtrl)
	oldClose := make(chan struct{})
	oldConn.EXPECT().Close().Do(func() {
		close(oldClose)
	})

	oldState := &controllerState{
		validatedSchemas:           nil,
		connectors:                 map[string]connector.Connector{"db": oldConn},
		fieldToConnector:           nil,
		metadata:                   nil,
		remoteRelationshipResolver: nil,
		queryPlanner:               nil,
		subHandlers:                map[string]subscription.Handler{"db": oldHandler},
		queryCache:                 nil,
		done:                       make(chan struct{}),
	}

	// Source: deliver one successful update with empty metadata, then block.
	// Empty metadata builds a no-op state — buildState succeeds with no
	// connectors and no subscription handlers, which is all we need to
	// observe the swap.
	updates := make(chan metadata.Update, 1)
	updates <- metadata.Update{
		Metadata: &metadata.Metadata{Databases: nil, RemoteSchemas: nil},
		Err:      nil,
	}

	source := metadatamock.NewMockSource(gomockCtrl)
	source.EXPECT().Watch(gomock.Any()).Return(updates)

	c := &Controller{
		adminSecret:     "",
		jwtAuth:         nil,
		pollingInterval: 0,
		logger:          slog.Default(),
		source:          source,
	}
	c.state.Store(oldState)

	ctx, cancel := context.WithCancel(context.Background())

	done := make(chan struct{})
	go func() {
		c.Run(ctx, slog.Default())
		close(done)
	}()

	// Wait for the background goroutine to invoke Shutdown and Close on the
	// old state's mocks. swapState runs them asynchronously after Swap, so a
	// bounded wait is the safe assertion.
	select {
	case <-oldShutdown:
	case <-time.After(2 * time.Second):
		t.Fatal("old state Shutdown was not invoked after successful reload")
	}

	select {
	case <-oldClose:
	case <-time.After(2 * time.Second):
		t.Fatal("old connector Close was not invoked after successful reload")
	}

	// The state pointer must reference a different state object.
	if c.state.Load() == oldState {
		t.Fatal("controller state was not swapped after successful reload")
	}

	// The old state's done channel must be closed (signals snapshotted
	// WebSocket connections to drop).
	select {
	case <-oldState.done:
	default:
		t.Fatal("old state done channel was not closed on reload")
	}

	cancel()
	// Close the update channel so the Run goroutine's range loop terminates;
	// cancelling the context alone doesn't stop the mock Watch channel.
	close(updates)

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not return after context cancel")
	}
}

func TestRun_WaitsForRetiredConnectors(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		mocks := gomock.NewController(t)
		oldClosing := make(chan struct{})
		releaseOld := make(chan struct{})

		release := sync.OnceFunc(func() { close(releaseOld) })
		defer release()

		oldConn := connectormock.NewMockConnector(mocks)
		oldConn.EXPECT().Close().Do(func() {
			close(oldClosing)
			<-releaseOld
		})

		currentClosed := make(chan struct{})
		currentConn := connectormock.NewMockConnector(mocks)
		currentConn.EXPECT().Close().Do(func() { close(currentClosed) })

		updates := make(chan metadata.Update)
		src := metadatamock.NewMockSource(mocks)
		src.EXPECT().Watch(gomock.Any()).Return(updates)

		logger := slog.New(slog.DiscardHandler)
		c := &Controller{logger: logger, source: src}
		c.state.Store(&controllerState{
			connectors: map[string]connector.Connector{"old": oldConn}, done: make(chan struct{}),
		})
		c.swapState(t.Context(), &controllerState{
			connectors: map[string]connector.Connector{
				"current": currentConn,
			},
			done: make(chan struct{}),
		}, logger)

		done := make(chan struct{})
		go func() {
			c.Run(t.Context(), logger)
			close(done)
		}()

		synctest.Wait()

		select {
		case <-oldClosing:
		default:
			t.Fatal("retired connector did not begin closing")
		}

		close(updates)
		synctest.Wait()

		select {
		case <-currentClosed:
			t.Fatal("Run closed the current connector during retirement")
		default:
		}

		select {
		case <-done:
			t.Fatal("Run returned while the retired connector was closing")
		default:
		}

		release()
		synctest.Wait()

		select {
		case <-done:
		default:
			t.Fatal("Run did not return after the retired connector closed")
		}

		select {
		case <-currentClosed:
		default:
			t.Fatal("Run returned without closing the current connector")
		}
	})
}

package postgres

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/nhost/nhost/services/constellation/connector/sql/graphql/queries/core"
	"github.com/nhost/nhost/services/constellation/metadata"
)

var errFakeDial = errors.New("dial refused")

// fakeClock is a settable clock for cool-down tests.
type fakeClock struct {
	now time.Time
}

func (c *fakeClock) Now() time.Time { return c.now }

func pgError(code string) error {
	return fmt.Errorf("running query: %w", &pgconn.PgError{Code: code}) //nolint:exhaustruct
}

func TestClassifyReplicaError(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		err  error
		want replicaFailure
	}{
		{
			name: "transaction could not begin",
			err:  fmt.Errorf("%w: %w", errBeginTransaction, errFakeBegin),
			want: failureDown,
		},
		{
			name: "network error",
			err:  &net.OpError{Op: "read", Net: "tcp", Err: errFakeDial}, //nolint:exhaustruct
			want: failureDown,
		},
		{
			name: "connection closed mid-query",
			err:  fmt.Errorf("reading rows: %w", io.ErrUnexpectedEOF),
			want: failureDown,
		},
		{
			name: "recovery conflict",
			err:  pgError("40001"),
			want: failureRetry,
		},
		{
			name: "connection exception class",
			err:  pgError("08006"),
			want: failureDown,
		},
		{
			name: "replica shutting down",
			err:  pgError("57P01"),
			want: failureDown,
		},
		{
			name: "replica still starting",
			err:  pgError("57P03"),
			want: failureDown,
		},
		{
			name: "too many connections",
			err:  pgError("53300"),
			want: failureDown,
		},
		{
			name: "statement timeout is the query's own failure",
			err:  pgError("57014"),
			want: failureFinal,
		},
		{
			name: "query error",
			err:  pgError("22012"),
			want: failureFinal,
		},
		{
			name: "plain error",
			err:  errFakeQuery,
			want: failureFinal,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := classifyReplicaError(tt.err); got != tt.want {
				t.Errorf("classifyReplicaError = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestReplicaClaim(t *testing.T) {
	t.Parallel()

	start := time.Unix(1_000, 0)
	r := newReplica(0)

	if !r.claim(start) {
		t.Fatal("healthy replica was not claimed")
	}

	r.markDown(start)

	if r.claim(start.Add(replicaCooldown - time.Second)) {
		t.Error("replica claimed during its cool-down")
	}

	expired := start.Add(replicaCooldown)
	if !r.claim(expired) {
		t.Error("first caller after the cool-down did not get to probe the replica")
	}

	if r.claim(expired) {
		t.Error("a second caller claimed the replica while the first one probes it")
	}

	r.markUp()

	if !r.claim(expired) {
		t.Error("replica that answered the probe was not claimed")
	}
}

func TestReplicaAttemptContext(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		timeout      time.Duration
		callerBudget time.Duration
		wantDeadline bool
		wantAtMost   time.Duration
	}{
		{
			name:         "no timeout leaves the attempt unbounded",
			timeout:      0,
			callerBudget: time.Minute,
			wantDeadline: true,
			wantAtMost:   time.Minute,
		},
		{
			name:         "no timeout and no caller deadline",
			timeout:      0,
			callerBudget: 0,
			wantDeadline: false,
			wantAtMost:   0,
		},
		{
			name:         "timeout shorter than half the caller budget",
			timeout:      time.Second,
			callerBudget: time.Minute,
			wantDeadline: true,
			wantAtMost:   time.Second,
		},
		{
			name:         "half the caller budget is shorter than the timeout",
			timeout:      time.Minute,
			callerBudget: 10 * time.Second,
			wantDeadline: true,
			wantAtMost:   5 * time.Second,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			parent := t.Context()

			if tt.callerBudget > 0 {
				var cancel context.CancelFunc

				parent, cancel = context.WithTimeout(parent, tt.callerBudget)
				defer cancel()
			}

			ctx, cancel := replicaAttemptContext(parent, tt.timeout)
			defer cancel()

			deadline, ok := ctx.Deadline()
			if ok != tt.wantDeadline {
				t.Fatalf("has deadline = %v, want %v", ok, tt.wantDeadline)
			}

			if ok && time.Until(deadline) > tt.wantAtMost {
				t.Errorf("deadline in %s, want at most %s", time.Until(deadline), tt.wantAtMost)
			}
		})
	}
}

func TestExecuteReadOperations_WithoutTimeoutWaitsForReplica(t *testing.T) {
	t.Parallel()

	primary := &fakePool{}
	replica := &fakePool{hang: true}

	client := NewClient(primary)
	client.replicas = replicasOf(0, replica)

	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()

	_, err := client.ExecuteReadOperations(
		ctx,
		[]core.SQLOperation{{Name: "users", SQL: "SELECT 1"}},
		slog.New(slog.DiscardHandler),
	)
	if err == nil {
		t.Fatal("want the caller's deadline to end the replica query")
	}

	if primary.begins != 0 {
		t.Errorf("primary used %d times, want the slow query left on the replica", primary.begins)
	}
}

func TestExecuteReadOperations_ReplicaFailures(t *testing.T) {
	t.Parallel()

	oneQuery := []core.SQLOperation{{Name: "users", SQL: "SELECT 1"}}

	tests := []struct {
		name string
		// replica fails the first call with beginErr or queryErr.
		beginErr error
		queryErr error
		// advance moves the clock between the first and second call.
		advance         time.Duration
		wantFirstErr    error
		wantPrimary     int
		wantReplicaUses int
	}{
		{
			name:            "recovery conflict retries on the primary and keeps the replica",
			beginErr:        nil,
			queryErr:        pgError("40001"),
			advance:         0,
			wantFirstErr:    nil,
			wantPrimary:     1,
			wantReplicaUses: 2,
		},
		{
			name:            "unreachable replica is left out during its cool-down",
			beginErr:        errFakeBegin,
			queryErr:        nil,
			advance:         time.Second,
			wantFirstErr:    nil,
			wantPrimary:     2,
			wantReplicaUses: 1,
		},
		{
			name:            "unreachable replica is probed again after its cool-down",
			beginErr:        errFakeBegin,
			queryErr:        nil,
			advance:         replicaCooldown,
			wantFirstErr:    nil,
			wantPrimary:     1,
			wantReplicaUses: 2,
		},
		{
			name:            "query error is returned without using the primary",
			beginErr:        nil,
			queryErr:        pgError("22012"),
			advance:         0,
			wantFirstErr:    &pgconn.PgError{Code: "22012"}, //nolint:exhaustruct
			wantPrimary:     0,
			wantReplicaUses: 2,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			clock := &fakeClock{now: time.Unix(1_000, 0)}
			primary := &fakePool{}
			replica := &onceFailingPool{beginErr: tt.beginErr, queryErr: tt.queryErr}

			client := NewClient(primary)
			client.replicas = replicasOf(0, replica)
			client.replicas.now = clock.Now

			logger := slog.New(slog.DiscardHandler)

			_, err := client.ExecuteReadOperations(t.Context(), oneQuery, logger)
			if tt.wantFirstErr == nil && err != nil {
				t.Fatalf("first call: %v", err)
			}

			if tt.wantFirstErr != nil {
				if _, ok := errors.AsType[*pgconn.PgError](err); !ok {
					t.Fatalf("first call error = %v, want %v", err, tt.wantFirstErr)
				}
			}

			clock.now = clock.now.Add(tt.advance)

			if _, err := client.ExecuteReadOperations(t.Context(), oneQuery, logger); err != nil {
				t.Fatalf("second call: %v", err)
			}

			if primary.begins != tt.wantPrimary || replica.begins != tt.wantReplicaUses {
				t.Errorf(
					"primary used %d times, replica %d times; want %d and %d",
					primary.begins, replica.begins, tt.wantPrimary, tt.wantReplicaUses,
				)
			}
		})
	}
}

// onceFailingPool fails its first transaction with beginErr or queryErr and
// succeeds afterwards.
type onceFailingPool struct {
	stubQuerier

	beginErr error
	queryErr error
	begins   int
}

func (p *onceFailingPool) BeginTx(context.Context) (Tx, error) { //nolint:ireturn,nolintlint
	p.begins++

	if p.begins > 1 {
		return &fakeTx{stubQuerier: stubQuerier{}, queryErr: nil, hang: false}, nil
	}

	if p.beginErr != nil {
		return nil, p.beginErr
	}

	return &fakeTx{stubQuerier: stubQuerier{}, queryErr: p.queryErr, hang: false}, nil
}

func (p *onceFailingPool) Close() {}

func TestExecuteReadOperations_AllReplicasDownUsesPrimary(t *testing.T) {
	t.Parallel()

	primary := &fakePool{}
	replica := &fakePool{}

	client := NewClient(primary)
	client.replicas = replicasOf(0, replica)
	client.replicas.replicas[0].markDown(time.Now())

	if _, err := client.ExecuteReadOperations(
		t.Context(),
		[]core.SQLOperation{{Name: "users", SQL: "SELECT 1"}},
		slog.New(slog.DiscardHandler),
	); err != nil {
		t.Fatalf("ExecuteReadOperations: %v", err)
	}

	if primary.begins != 1 || replica.begins != 0 {
		t.Errorf(
			"primary used %d times, replica %d times; want 1 and 0",
			primary.begins, replica.begins,
		)
	}
}

func TestExecuteMultiplexedOperation_ReplicaSelection(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		tracksReplay bool
		pollErr      error
		wantPrimary  int
		wantReplica  int
		wantDown     bool
	}{
		{
			name:         "replica without a replay position is not polled",
			tracksReplay: false,
			pollErr:      nil,
			wantPrimary:  1,
			wantReplica:  0,
			wantDown:     false,
		},
		{
			name:         "lost connection leaves the replica out",
			tracksReplay: true,
			pollErr:      fmt.Errorf("reading rows: %w", io.ErrUnexpectedEOF),
			wantPrimary:  1,
			wantReplica:  1,
			wantDown:     true,
		},
		{
			name:         "query error falls back without leaving the replica out",
			tracksReplay: true,
			pollErr:      errFakeQuery,
			wantPrimary:  1,
			wantReplica:  1,
			wantDown:     false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			primary := &fakePollPool{positions: []*int64{new(int64(10))}}
			replica := &fakePollPool{
				positions: []*int64{new(int64(10)), new(int64(10))},
				pollErr:   tt.pollErr,
			}

			client := NewClient(primary)
			client.replicas = replicasOf(0, replica)
			client.replicas.replicas[0].conn.Store(
				&replicaConn{pool: replica, tracksReplay: tt.tracksReplay},
			)

			if _, err := client.ExecuteMultiplexedOperation(
				t.Context(), "SELECT 1", nil, slog.New(slog.DiscardHandler),
			); err != nil {
				t.Fatalf("ExecuteMultiplexedOperation: %v", err)
			}

			if primary.polls != tt.wantPrimary || replica.polls != tt.wantReplica {
				t.Errorf(
					"primary polled %d times, replica %d times; want %d and %d",
					primary.polls, replica.polls, tt.wantPrimary, tt.wantReplica,
				)
			}

			if down := client.replicas.replicas[0].downUntil.Load() != 0; down != tt.wantDown {
				t.Errorf("replica left out = %v, want %v", down, tt.wantDown)
			}
		})
	}
}

func TestReplicaSetOpen_ReconnectsInBackground(t *testing.T) {
	t.Parallel()

	pool := &fakePool{}

	var dials atomic.Int32

	set := newReplicaSet("default", 0, slog.New(slog.DiscardHandler))
	set.reconnectMinDelay = time.Millisecond
	set.dial = func(context.Context, string) (*replicaConn, error) {
		if dials.Add(1) < 3 {
			return nil, errFakeDial
		}

		return &replicaConn{pool: pool, tracksReplay: true}, nil
	}

	inc := metadata.NewInconsistencies()
	set.open(t.Context(), []string{"postgres://replica"}, inc)

	if got := len(inc.Snapshot()); got != 1 {
		t.Errorf("got %d inconsistencies, want the startup failure recorded", got)
	}

	if r, _ := set.pick(false); r != nil {
		t.Fatal("unconnected replica was picked")
	}

	deadline := time.Now().Add(5 * time.Second)
	for set.replicas[0].conn.Load() == nil {
		if time.Now().After(deadline) {
			t.Fatal("replica never reconnected")
		}

		time.Sleep(time.Millisecond)
	}

	if r, _ := set.pick(false); r == nil {
		t.Error("reconnected replica was not picked")
	}

	set.close()

	if pool.closed != 1 {
		t.Errorf("reconnected pool closed %d times, want 1", pool.closed)
	}
}

func TestReplicaSetClose_StopsReconnecting(t *testing.T) {
	t.Parallel()

	set := newReplicaSet("default", 0, slog.New(slog.DiscardHandler))
	set.reconnectMinDelay = time.Millisecond
	set.dial = func(context.Context, string) (*replicaConn, error) {
		return nil, errFakeDial
	}

	set.open(t.Context(), []string{"postgres://replica"}, metadata.NewInconsistencies())

	done := make(chan struct{})

	go func() {
		set.close()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("close did not stop the reconnect loop")
	}
}

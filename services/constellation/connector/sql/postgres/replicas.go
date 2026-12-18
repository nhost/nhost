package postgres

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/nhost/nhost/services/constellation/metadata"
)

const (
	replicaConnectTimeout = 5 * time.Second
	// replicaPollTimeout bounds a subscription poll on a replica. Polls are
	// short, so a poll that takes longer means the replica stopped answering.
	replicaPollTimeout = 10 * time.Second
	// replicaAttemptShareDivisor leaves a bounded replica attempt at most half
	// of the caller's remaining time, keeping the rest for the primary.
	replicaAttemptShareDivisor = 2
	// replicaCooldown is how long a replica that failed at the connection
	// level is left out before a single request probes it again.
	replicaCooldown          = 30 * time.Second
	replicaReconnectMinDelay = time.Second
	replicaReconnectMaxDelay = time.Minute

	replayTrackingSQL = "SELECT pg_last_wal_replay_lsn() IS NOT NULL"
)

// SQLSTATE codes that mean a replica, not the query, failed. Recovery
// conflicts cancel a standby query that the primary's changes invalidated, so
// the same query can succeed on the primary.
const (
	sqlStateRecoveryConflict = "40001"
	sqlStateAdminShutdown    = "57P01"
	sqlStateCrashShutdown    = "57P02"
	sqlStateCannotConnectNow = "57P03"
	sqlStateTooManyConns     = "53300"
	sqlStateClassConnection  = "08"
)

// ReplicaConfig configures the read replicas of a PostgreSQL source.
type ReplicaConfig struct {
	// URLs holds one entry per metadata read replica, in metadata order. An
	// empty entry marks a replica that was already skipped and recorded.
	URLs []string
	// QueryTimeout bounds one query attempt on a replica; when it expires the
	// operations run again on the primary. Zero leaves queries unbounded, so a
	// slow query finishes on the replica.
	QueryTimeout time.Duration
}

// replicaConn is an open replica pool and what the server supports.
type replicaConn struct {
	pool Pool
	// tracksReplay reports whether the server reports its WAL replay
	// position, which subscription polls need to avoid going back in time.
	tracksReplay bool
}

// replica is one configured read replica. conn is nil until the replica has
// been reached.
type replica struct {
	index int
	conn  atomic.Pointer[replicaConn]
	// downUntil is the Unix time in nanoseconds until which the replica is
	// left out after a connection failure; zero while it is healthy.
	downUntil atomic.Int64
}

func newReplica(index int) *replica {
	return &replica{
		index:     index,
		conn:      atomic.Pointer[replicaConn]{},
		downUntil: atomic.Int64{},
	}
}

// claim reports whether the replica may serve a request at now. When a
// cool-down has expired only one caller claims the replica, to probe it; the
// cool-down restarts for everyone else until that probe succeeds.
func (r *replica) claim(now time.Time) bool {
	until := r.downUntil.Load()
	if until == 0 {
		return true
	}

	if now.UnixNano() < until {
		return false
	}

	return r.downUntil.CompareAndSwap(until, now.Add(replicaCooldown).UnixNano())
}

func (r *replica) markDown(now time.Time) {
	r.downUntil.Store(now.Add(replicaCooldown).UnixNano())
}

func (r *replica) markUp() {
	if r.downUntil.Load() != 0 {
		r.downUntil.Store(0)
	}
}

// replicaSet holds the read replicas of one source and spreads reads across
// them in turn. A nil *replicaSet has no replicas.
type replicaSet struct {
	source            string
	replicas          []*replica
	next              atomic.Uint64
	queryTimeout      time.Duration
	now               func() time.Time
	logger            *slog.Logger
	reconnectMinDelay time.Duration
	// dial opens a replica; it is openReplica outside tests.
	dial       func(ctx context.Context, connStr string) (*replicaConn, error)
	cancel     context.CancelFunc
	reconnects sync.WaitGroup
}

func newReplicaSet(source string, queryTimeout time.Duration, logger *slog.Logger) *replicaSet {
	return &replicaSet{
		source:            source,
		replicas:          nil,
		next:              atomic.Uint64{},
		queryTimeout:      queryTimeout,
		now:               time.Now,
		logger:            logger,
		reconnectMinDelay: replicaReconnectMinDelay,
		dial:              openReplica,
		cancel:            nil,
		reconnects:        sync.WaitGroup{},
	}
}

// openReplicas opens every configured replica of source. Returns nil when
// none is configured.
func openReplicas(
	ctx context.Context,
	cfg ReplicaConfig,
	source string,
	inconsistencies *metadata.Inconsistencies,
	logger *slog.Logger,
) *replicaSet {
	if len(cfg.URLs) == 0 {
		return nil
	}

	set := newReplicaSet(source, cfg.QueryTimeout, logger)
	set.open(ctx, cfg.URLs, inconsistencies)

	return set
}

// open connects to every non-empty replica URL. A replica that cannot be
// reached is recorded as an inconsistency and retried in the background until
// it answers or the set is closed; one with an invalid connection string is
// left out.
func (s *replicaSet) open(
	ctx context.Context, urls []string, inconsistencies *metadata.Inconsistencies,
) {
	reconnectCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	s.cancel = cancel

	for i, connStr := range urls {
		if connStr == "" {
			continue
		}

		conn, err := s.dial(ctx, connStr)
		if err != nil {
			inconsistencies.RecordReadReplica(ctx, s.logger, s.source, i, replicaFailureReason(err))

			if _, ok := errors.AsType[*pgconn.ParseConfigError](err); ok {
				continue
			}

			r := newReplica(i)
			s.replicas = append(s.replicas, r)
			s.reconnect(reconnectCtx, r, connStr)

			continue
		}

		r := newReplica(i)
		s.connected(ctx, r, conn)
		s.replicas = append(s.replicas, r)
	}
}

// connected starts serving reads from r through conn.
func (s *replicaSet) connected(ctx context.Context, r *replica, conn *replicaConn) {
	if !conn.tracksReplay {
		s.logger.WarnContext(
			ctx,
			"read replica does not report a WAL replay position; "+
				"subscriptions will not poll it",
			slog.String("source", s.source),
			slog.Int("replica", r.index),
		)
	}

	r.conn.Store(conn)
}

// reconnect retries opening r with exponential backoff until it succeeds or
// ctx is canceled.
func (s *replicaSet) reconnect(ctx context.Context, r *replica, connStr string) {
	s.reconnects.Go(func() {
		delay := s.reconnectMinDelay

		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(delay):
			}

			conn, err := s.dial(ctx, connStr)
			if err == nil {
				s.connected(ctx, r, conn)
				s.logger.InfoContext(
					ctx, "read replica connected",
					slog.String("source", s.source),
					slog.Int("replica", r.index),
				)

				return
			}

			s.logger.DebugContext(
				ctx, "read replica still unavailable",
				slog.String("source", s.source),
				slog.Int("replica", r.index),
				slog.String("error", replicaFailureReason(err)),
			)

			delay = min(delay*2, replicaReconnectMaxDelay) //nolint:mnd // doubling backoff
		}
	})
}

// configured reports whether the set has at least one replica, connected or
// not.
func (s *replicaSet) configured() bool {
	return s != nil && len(s.replicas) > 0
}

// pick returns the next replica in turn that is connected and not cooling
// down, and for a subscription poll also reports its replay position. Returns
// nil when there is none.
func (s *replicaSet) pick(forPoll bool) (*replica, *replicaConn) {
	if !s.configured() {
		return nil, nil
	}

	count := uint64(len(s.replicas))
	start := s.next.Add(1) - 1
	now := s.now()

	for i := range count {
		r := s.replicas[(start+i)%count]

		conn := r.conn.Load()
		if conn == nil || (forPoll && !conn.tracksReplay) {
			continue
		}

		if r.claim(now) {
			return r, conn
		}
	}

	return nil, nil
}

// close stops reconnecting and closes every open replica pool.
func (s *replicaSet) close() {
	if s == nil {
		return
	}

	if s.cancel != nil {
		s.cancel()
	}

	s.reconnects.Wait()

	for _, r := range s.replicas {
		if conn := r.conn.Load(); conn != nil {
			conn.pool.Close()
		}
	}
}

// replicaFailureReason describes why a replica could not be opened without
// the connection string, which pgx copies into parse errors and can carry a
// password.
func replicaFailureReason(err error) string {
	if _, ok := errors.AsType[*pgconn.ParseConfigError](err); ok {
		return "invalid read replica connection string"
	}

	return err.Error()
}

// openReplica opens a pool against a read-only replica within
// replicaConnectTimeout. Unlike [Open] it runs no init SQL, which would fail
// on a standby; instead it checks that the replica answers a query, which also
// tells whether it reports its replay position. Every later connection attempt
// to the replica is bounded by the same timeout.
func openReplica(ctx context.Context, connStr string) (*replicaConn, error) {
	config, err := newPoolConfig(connStr)
	if err != nil {
		return nil, fmt.Errorf("opening read replica: %w", err)
	}

	if config.ConnConfig.ConnectTimeout == 0 ||
		config.ConnConfig.ConnectTimeout > replicaConnectTimeout {
		config.ConnConfig.ConnectTimeout = replicaConnectTimeout
	}

	connectCtx, cancel := context.WithTimeout(ctx, replicaConnectTimeout)
	defer cancel()

	pgxPool, err := pgxpool.NewWithConfig(connectCtx, config)
	if err != nil {
		return nil, fmt.Errorf("opening read replica: %w", err)
	}

	pool := &poolAdapter{Pool: pgxPool}

	var tracksReplay bool
	if err := pool.QueryRow(connectCtx, replayTrackingSQL).Scan(&tracksReplay); err != nil {
		pool.Close()
		return nil, fmt.Errorf("connecting to read replica: %w", err)
	}

	return &replicaConn{pool: pool, tracksReplay: tracksReplay}, nil
}

// replicaAttemptContext bounds one attempt on a read replica to timeout or
// half of the caller's remaining time, whichever is shorter, so a replica that
// stops responding leaves time to retry on the primary. A zero timeout leaves
// the attempt unbounded.
func replicaAttemptContext(
	ctx context.Context, timeout time.Duration,
) (context.Context, context.CancelFunc) {
	if timeout <= 0 {
		return context.WithCancel(ctx)
	}

	if deadline, ok := ctx.Deadline(); ok {
		if share := time.Until(deadline) / replicaAttemptShareDivisor; share < timeout {
			timeout = share
		}
	}

	return context.WithTimeout(ctx, timeout)
}

// replicaFailure says what a failed replica attempt means for the request.
type replicaFailure int

const (
	// failureFinal is a failure of the query itself, returned to the caller.
	failureFinal replicaFailure = iota
	// failureRetry is a failure of this attempt; the primary runs the query.
	failureRetry
	// failureDown means the replica is unavailable; the primary runs the
	// query and the replica is left out for replicaCooldown.
	failureDown
)

// classifyReplicaError tells whether err comes from the replica rather than
// from the query, so the query can run again on the primary.
func classifyReplicaError(err error) replicaFailure {
	if errors.Is(err, errBeginTransaction) || isConnectionError(err) {
		return failureDown
	}

	pgErr, ok := errors.AsType[*pgconn.PgError](err)
	if !ok {
		return failureFinal
	}

	switch {
	case pgErr.Code == sqlStateRecoveryConflict:
		return failureRetry
	case strings.HasPrefix(pgErr.Code, sqlStateClassConnection),
		pgErr.Code == sqlStateAdminShutdown,
		pgErr.Code == sqlStateCrashShutdown,
		pgErr.Code == sqlStateCannotConnectNow,
		pgErr.Code == sqlStateTooManyConns:
		return failureDown
	default:
		return failureFinal
	}
}

// isConnectionError reports whether err means the connection to the server
// failed or was lost.
func isConnectionError(err error) bool {
	if _, ok := errors.AsType[*pgconn.ConnectError](err); ok {
		return true
	}

	if _, ok := errors.AsType[net.Error](err); ok {
		return true
	}

	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
}

package sql_test

import (
	"context"
	"errors"
	"log/slog"
	"net/url"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nhost/nhost/services/auth/go/migrations"
	"github.com/nhost/nhost/services/auth/go/sql"
)

const (
	throttleTimeout = 30 * time.Second
	throttleKey     = "totp"
	otherKey        = "other"
	// throttleStep and throttleWindow allow throttleBurst attempts at once, then
	// one more per step.
	throttleStep   = 180
	throttleWindow = 900
	throttleBurst  = throttleWindow / throttleStep
	// throttleSlack is how many seconds the test itself may take between
	// statements that compare against the database clock.
	throttleSlack = 10
)

// openThrottleDatabase creates a migrated database for the test and returns a
// pool connected to it, dropping the database when the test ends.
func openThrottleDatabase(t *testing.T) *pgxpool.Pool {
	t.Helper()

	dsn := os.Getenv("AUTH_MIGRATION_TEST_DSN")
	if dsn == "" {
		if os.Getenv("AUTH_MIGRATION_TEST_DATABASE_REQUIRED") == "1" {
			t.Fatal("AUTH_MIGRATION_TEST_DSN must identify a PostgreSQL test database")
		}

		t.Skip("AUTH_MIGRATION_TEST_DSN is not set")
	}

	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal("invalid PostgreSQL test DSN")
	}

	server := openThrottlePool(t, config)
	database := "auth_throttle_test_" + uuid.NewString()
	quotedDatabase := pgx.Identifier{database}.Sanitize()

	execThrottleSQL(t, server, "CREATE DATABASE "+quotedDatabase)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(
			context.WithoutCancel(t.Context()), throttleTimeout,
		)
		defer cancel()

		if _, err := server.Exec(
			ctx, "DROP DATABASE "+quotedDatabase+" WITH (FORCE)",
		); err != nil {
			t.Errorf("dropping throttle test database: %v", err)
		}
	})

	config = config.Copy()
	config.ConnConfig.Database = database
	config.MaxConns = 24
	pool := openThrottlePool(t, config)
	execThrottleSQL(t, pool, "CREATE SCHEMA auth")

	migrationURL, err := url.Parse(dsn)
	if err != nil || (migrationURL.Scheme != "postgres" && migrationURL.Scheme != "postgresql") {
		t.Fatal("expected PostgreSQL URL")
	}

	migrationURL.Path = "/" + database
	migrationURL.RawPath = ""

	if err := migrations.ApplyPostgresMigration(
		t.Context(),
		migrationURL.String(),
		slog.New(slog.DiscardHandler),
	); err != nil {
		t.Fatalf("migrating throttle test database: %v", err)
	}

	return pool
}

func openThrottlePool(t *testing.T, config *pgxpool.Config) *pgxpool.Pool {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), throttleTimeout)
	defer cancel()

	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(pool.Close)

	if err := pool.Ping(ctx); err != nil {
		t.Fatal(err)
	}

	return pool
}

func execThrottleSQL(t *testing.T, pool *pgxpool.Pool, statement string, args ...any) {
	t.Helper()

	if _, err := pool.Exec(t.Context(), statement, args...); err != nil {
		t.Fatalf("executing throttle fixture SQL: %v", err)
	}
}

func throttleUser(t *testing.T, pool *pgxpool.Pool) uuid.UUID {
	t.Helper()

	id := uuid.New()
	execThrottleSQL(t, pool, "INSERT INTO auth.users (id, locale) VALUES ($1, 'en')", id)

	return id
}

// consumeThrottle returns how many seconds the attempt was refused for, or 0
// when it was granted.
func consumeThrottle(
	ctx context.Context, db sql.DBTX, user uuid.UUID, key string,
) (int32, error) {
	//nolint:wrapcheck // the callers report the error as it is.
	return sql.New(db).ConsumeThrottle(ctx, sql.ConsumeThrottleParams{
		StepSeconds:   throttleStep,
		WindowSeconds: throttleWindow,
		UserID:        user,
		Key:           key,
	})
}

func assertConsume(
	t *testing.T, pool *pgxpool.Pool, user uuid.UUID, key string, want bool,
) {
	t.Helper()

	wait, err := consumeThrottle(t.Context(), pool, user, key)
	if err != nil || (wait == 0) != want {
		t.Fatalf("%s attempt = (%d, %v), want granted = %t", key, wait, err, want)
	}
}

// assertRefused expects an attempt on throttleKey to be refused for about want
// seconds: never longer, since a client waiting that long must get an attempt.
func assertRefused(t *testing.T, pool *pgxpool.Pool, user uuid.UUID, want int32) {
	t.Helper()

	wait, err := consumeThrottle(t.Context(), pool, user, throttleKey)
	if err != nil || wait < 1 || wait <= want-throttleSlack || wait > want {
		t.Fatalf("%s attempt = (%d, %v), want refused for about %d", throttleKey, wait, err, want)
	}
}

// assertBurst expects the full budget: throttleBurst attempts, then a denial.
func assertBurst(t *testing.T, pool *pgxpool.Pool, user uuid.UUID) {
	t.Helper()

	for range throttleBurst {
		assertConsume(t, pool, user, throttleKey, true)
	}

	assertConsume(t, pool, user, throttleKey, false)
}

// storedThrottle returns the stored time for key as text, or "" without one.
func storedThrottle(t *testing.T, pool *pgxpool.Pool, user uuid.UUID, key string) string {
	t.Helper()

	var stored string
	if err := pool.QueryRow(
		t.Context(),
		`SELECT coalesce(
			(SELECT resets_at::text FROM auth.user_throttles WHERE user_id = $1 AND key = $2),
			''
		)`,
		user,
		key,
	).Scan(&stored); err != nil {
		t.Fatal(err)
	}

	return stored
}

// setSecondsAhead stores, for throttleKey, a time the given number of seconds
// after the database clock, so tests move through time without waiting.
func setSecondsAhead(t *testing.T, pool *pgxpool.Pool, user uuid.UUID, seconds float64) {
	t.Helper()

	execThrottleSQL(
		t,
		pool,
		`UPDATE auth.user_throttles
		SET resets_at = now() + make_interval(secs => $3::float8)
		WHERE user_id = $1 AND key = $2`,
		user,
		throttleKey,
		seconds,
	)
}

// assertSecondsAhead checks how far the stored time for throttleKey is ahead
// of the database clock.
func assertSecondsAhead(t *testing.T, pool *pgxpool.Pool, user uuid.UUID, want float64) {
	t.Helper()

	var got float64
	if err := pool.QueryRow(
		t.Context(),
		`SELECT extract(epoch FROM resets_at - now())::float8
		FROM auth.user_throttles WHERE user_id = $1 AND key = $2`,
		user,
		throttleKey,
	).Scan(&got); err != nil {
		t.Fatal(err)
	}

	if got > want || got < want-throttleSlack {
		t.Fatalf("%s is %.1f seconds ahead, want about %.0f", throttleKey, got, want)
	}
}

func TestConsumeThrottle(t *testing.T) {
	t.Parallel()

	pool := openThrottleDatabase(t)
	user := throttleUser(t, pool)
	other := throttleUser(t, pool)

	// A burst of window/step attempts, each moving the time a step later.
	assertBurst(t, pool, user)
	assertSecondsAhead(t, pool, user, throttleWindow)

	// A denied attempt leaves the row unchanged, and one attempt is a step away.
	exhausted := storedThrottle(t, pool, user, throttleKey)
	assertRefused(t, pool, user, throttleStep)

	if got := storedThrottle(t, pool, user, throttleKey); got != exhausted {
		t.Fatalf("denied attempt changed %s to %s, want %s", throttleKey, got, exhausted)
	}

	// Other users and other keys of the same user are independent.
	assertConsume(t, pool, other, throttleKey, true)
	assertConsume(t, pool, user, otherKey, true)

	if got := storedThrottle(t, pool, user, throttleKey); got != exhausted {
		t.Fatalf("attempt on %q changed %q to %s", otherKey, throttleKey, got)
	}

	// Each step gives back one attempt, and a refusal says how long is left.
	setSecondsAhead(t, pool, user, throttleWindow-throttleStep+throttleSlack)
	assertRefused(t, pool, user, throttleSlack)
	setSecondsAhead(t, pool, user, throttleWindow-throttleStep-throttleSlack)
	assertConsume(t, pool, user, throttleKey, true)
	assertRefused(t, pool, user, throttleStep-throttleSlack)

	// A time already past means the full budget is back.
	setSecondsAhead(t, pool, user, -3600)
	assertBurst(t, pool, user)

	// Clearing gives back the full budget for that key only.
	if err := sql.New(pool).ClearThrottle(t.Context(), sql.ClearThrottleParams{
		UserID: user,
		Key:    throttleKey,
	}); err != nil {
		t.Fatal(err)
	}

	if storedThrottle(t, pool, user, throttleKey) != "" ||
		storedThrottle(t, pool, user, otherKey) == "" {
		t.Fatalf("clearing %q must remove only that key", throttleKey)
	}

	assertBurst(t, pool, user)

	// An unknown user is never granted an attempt: the foreign key rejects it.
	if wait, err := consumeThrottle(t.Context(), pool, uuid.New(), throttleKey); err == nil {
		t.Fatalf("unknown user attempt = (%d, nil), want an error", wait)
	}

	// Deleting the user removes their throttles.
	execThrottleSQL(t, pool, "DELETE FROM auth.users WHERE id = $1", user)

	var left int
	if err := pool.QueryRow(
		t.Context(), "SELECT count(*) FROM auth.user_throttles WHERE user_id = $1", user,
	).Scan(&left); err != nil {
		t.Fatal(err)
	}

	if left != 0 {
		t.Fatalf("deleted user still has %d throttles", left)
	}
}

func TestConsumeThrottleConcurrent(t *testing.T) {
	t.Parallel()

	const workers = 20

	pool := openThrottleDatabase(t)
	user := throttleUser(t, pool)

	var (
		wg      sync.WaitGroup
		granted atomic.Int32
	)

	start := make(chan struct{})
	errs := make(chan error, workers)

	for range workers {
		wg.Go(func() {
			<-start

			wait, err := consumeThrottle(t.Context(), pool, user, throttleKey)
			if err != nil {
				errs <- err
			} else if wait == 0 {
				granted.Add(1)
			}
		})
	}

	close(start)
	wg.Wait()
	close(errs)

	for err := range errs {
		t.Fatal(err)
	}

	if got := granted.Load(); got != throttleBurst {
		t.Fatalf("concurrent grants = %d, want %d", got, throttleBurst)
	}

	assertSecondsAhead(t, pool, user, throttleWindow)
}

// throttleExecer is the part of a pool or a transaction that storeThrottle uses.
type throttleExecer interface {
	Exec(ctx context.Context, statement string, args ...any) (pgconn.CommandTag, error)
}

// storeThrottle stores, for throttleKey, a time the given number of seconds
// after the database clock, or removes the row when secondsAhead is nil.
func storeThrottle(t *testing.T, db throttleExecer, user uuid.UUID, secondsAhead *float64) {
	t.Helper()

	var err error
	if secondsAhead == nil {
		_, err = db.Exec(
			t.Context(),
			"DELETE FROM auth.user_throttles WHERE user_id = $1 AND key = $2",
			user,
			throttleKey,
		)
	} else {
		_, err = db.Exec(
			t.Context(),
			`INSERT INTO auth.user_throttles (user_id, key, resets_at)
			VALUES ($1, $2, now() + make_interval(secs => $3::float8))
			ON CONFLICT (user_id, key) DO UPDATE SET resets_at = EXCLUDED.resets_at`,
			user,
			throttleKey,
			*secondsAhead,
		)
	}

	if err != nil {
		t.Fatalf("storing throttle fixture: %v", err)
	}
}

type throttleAttempt struct {
	wait int32
	err  error
}

// awaitQueued returns once the backend with the given process ID waits for a
// lock, and fails the test if its attempt returns before that.
func awaitQueued(
	t *testing.T, pool *pgxpool.Pool, pid uint32, attempt <-chan throttleAttempt,
) {
	t.Helper()

	const pollInterval = 10 * time.Millisecond

	deadline := time.Now().Add(throttleTimeout)

	for time.Now().Before(deadline) {
		var queued bool
		if err := pool.QueryRow(
			t.Context(),
			`SELECT coalesce(
				(SELECT wait_event_type = 'Lock' FROM pg_stat_activity WHERE pid = $1),
				false
			)`,
			int64(pid),
		).Scan(&queued); err != nil {
			t.Fatal(err)
		}

		if queued {
			return
		}

		select {
		case got := <-attempt:
			t.Fatalf(
				"attempt = (%d, %v) without waiting for the open transaction",
				got.wait,
				got.err,
			)
		case <-time.After(pollInterval):
		}
	}

	t.Fatal("attempt never waited for the open transaction")
}

// TestConsumeThrottleQueued covers an attempt that waits for a transaction
// holding the user's row, and so decides on a row its own snapshot doesn't show.
func TestConsumeThrottleQueued(t *testing.T) {
	t.Parallel()

	// spent leaves no attempt for another left seconds.
	const left = 60

	const holdSeconds = 1

	spent := float64(throttleWindow - throttleStep + left)

	cases := []struct {
		name string
		// before and during are how many seconds ahead the stored time is before
		// the open transaction and as that transaction leaves it; nil is no row.
		before, during *float64
		hold           time.Duration
		// The attempt must return a wait within these bounds; 0 is granted.
		wantMin, wantMax int32
	}{
		{
			name:    "refusal deducts time spent waiting for the lock",
			before:  new(float64(throttleStep)),
			during:  &spent,
			hold:    holdSeconds * time.Second,
			wantMin: left - holdSeconds - throttleSlack,
			wantMax: left - holdSeconds,
		},
		{
			name:    "row first inserted meanwhile refuses for a full step",
			before:  nil,
			during:  &spent,
			wantMin: throttleStep,
			wantMax: throttleStep,
		},
		{
			name:    "budget given back meanwhile grants",
			before:  new(float64(throttleWindow)),
			during:  nil,
			wantMin: 0,
			wantMax: 0,
		},
	}

	pool := openThrottleDatabase(t)

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			user := throttleUser(t, pool)
			storeThrottle(t, pool, user, tc.before)

			conn, err := pool.Acquire(t.Context())
			if err != nil {
				t.Fatal(err)
			}

			t.Cleanup(conn.Release)

			open, err := pool.Begin(t.Context())
			if err != nil {
				t.Fatal(err)
			}

			// Runs before the release above, so a failed test doesn't leave the
			// attempt waiting on a connection that is being released.
			t.Cleanup(func() {
				if err := open.Rollback(
					context.WithoutCancel(t.Context()),
				); err != nil && !errors.Is(err, pgx.ErrTxClosed) {
					t.Errorf("rolling back the open transaction: %v", err)
				}
			})

			storeThrottle(t, open, user, tc.during)

			attempt := make(chan throttleAttempt, 1)

			go func() {
				wait, err := consumeThrottle(t.Context(), conn, user, throttleKey)
				attempt <- throttleAttempt{wait: wait, err: err}
			}()

			awaitQueued(t, pool, conn.Conn().PgConn().PID(), attempt)
			// Start the delay only once the attempt has fixed its now() value.
			// A full second makes the difference visible even after rounding up.
			time.Sleep(tc.hold)

			if err := open.Commit(t.Context()); err != nil {
				t.Fatal(err)
			}

			got := <-attempt
			if got.err != nil || got.wait < tc.wantMin || got.wait > tc.wantMax {
				t.Fatalf(
					"queued attempt = (%d, %v), want a wait from %d to %d",
					got.wait, got.err, tc.wantMin, tc.wantMax,
				)
			}
		})
	}
}

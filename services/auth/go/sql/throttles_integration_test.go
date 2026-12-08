package sql_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"maps"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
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

type throttleResult struct {
	granted bool
	err     error
}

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

func consumeThrottle(
	ctx context.Context, db sql.DBTX, user uuid.UUID, key string,
) (bool, error) {
	rows, err := sql.New(db).ConsumeThrottle(ctx, sql.ConsumeThrottleParams{
		ID:            user,
		Key:           key,
		StepSeconds:   throttleStep,
		WindowSeconds: throttleWindow,
	})

	return rows == 1, err //nolint:wrapcheck
}

func assertConsume(
	t *testing.T, pool *pgxpool.Pool, user uuid.UUID, key string, want bool,
) {
	t.Helper()

	got, err := consumeThrottle(t.Context(), pool, user, key)
	if err != nil || got != want {
		t.Fatalf("%s attempt = (%t, %v), want (%t, nil)", key, got, err, want)
	}
}

func assertConsumeBurst(t *testing.T, pool *pgxpool.Pool, user uuid.UUID, key string) {
	t.Helper()

	for range throttleBurst {
		assertConsume(t, pool, user, key, true)
	}

	assertConsume(t, pool, user, key, false)
}

func clearThrottle(t *testing.T, pool *pgxpool.Pool, user uuid.UUID, key string) {
	t.Helper()

	if err := sql.New(pool).ClearThrottle(t.Context(), sql.ClearThrottleParams{
		ID:  user,
		Key: key,
	}); err != nil {
		t.Fatal(err)
	}
}

// throttlesOf returns the user's raw throttles column.
func throttlesOf(t *testing.T, pool *pgxpool.Pool, user uuid.UUID) map[string]string {
	t.Helper()

	var raw []byte
	if err := pool.QueryRow(
		t.Context(), "SELECT throttles FROM auth.users WHERE id = $1", user,
	).Scan(&raw); err != nil {
		t.Fatal(err)
	}

	throttles := map[string]string{}
	if err := json.Unmarshal(raw, &throttles); err != nil {
		t.Fatalf("decoding throttles %s: %v", raw, err)
	}

	return throttles
}

// secondsAhead returns how far the stored time for throttleKey is ahead of the
// database clock.
func secondsAhead(t *testing.T, pool *pgxpool.Pool, user uuid.UUID) float64 {
	t.Helper()

	var ahead float64
	if err := pool.QueryRow(
		t.Context(),
		`SELECT extract(epoch FROM (throttles ->> $2::text)::timestamptz - now())::float8
		FROM auth.users WHERE id = $1`,
		user,
		throttleKey,
	).Scan(&ahead); err != nil {
		t.Fatal(err)
	}

	return ahead
}

// setSecondsAhead stores, for throttleKey, a time the given number of seconds
// after the database clock, so tests move through time without waiting.
func setSecondsAhead(t *testing.T, pool *pgxpool.Pool, user uuid.UUID, seconds float64) {
	t.Helper()

	execThrottleSQL(
		t,
		pool,
		`UPDATE auth.users
		SET throttles = jsonb_set(
			throttles, ARRAY[$2::text], to_jsonb(now() + make_interval(secs => $3::float8))
		)
		WHERE id = $1`,
		user,
		throttleKey,
		seconds,
	)
}

func assertSecondsAhead(t *testing.T, pool *pgxpool.Pool, user uuid.UUID, want float64) {
	t.Helper()

	if got := secondsAhead(t, pool, user); got > want || got < want-throttleSlack {
		t.Fatalf("%s is %.1f seconds ahead, want about %.0f", throttleKey, got, want)
	}
}

func TestConsumeThrottle(t *testing.T) {
	t.Parallel()

	pool := openThrottleDatabase(t)
	user := throttleUser(t, pool)
	other := throttleUser(t, pool)

	if got := throttlesOf(t, pool, user); len(got) != 0 {
		t.Fatalf("new user throttles = %v, want none", got)
	}

	// A burst of window/step attempts, each moving the time a step later.
	assertConsumeBurst(t, pool, user, throttleKey)
	assertSecondsAhead(t, pool, user, throttleWindow)

	exhausted := throttlesOf(t, pool, user)
	assertConsume(t, pool, user, throttleKey, false)

	if got := throttlesOf(t, pool, user); !maps.Equal(got, exhausted) {
		t.Fatalf("denied attempt changed throttles to %v, want %v", got, exhausted)
	}

	// Other users and other keys of the same user are unaffected.
	assertConsume(t, pool, other, throttleKey, true)
	assertConsume(t, pool, user, otherKey, true)

	if got := throttlesOf(t, pool, user)[throttleKey]; got != exhausted[throttleKey] {
		t.Fatalf("attempt on %q changed %q to %s", otherKey, throttleKey, got)
	}

	// Just short of a step after exhaustion, the next attempt is still denied.
	setSecondsAhead(t, pool, user, throttleWindow-throttleStep+throttleSlack)
	assertConsume(t, pool, user, throttleKey, false)

	// Each step frees exactly one attempt.
	setSecondsAhead(t, pool, user, throttleWindow-throttleStep-throttleSlack)
	assertConsume(t, pool, user, throttleKey, true)
	assertSecondsAhead(t, pool, user, throttleWindow-throttleSlack)
	assertConsume(t, pool, user, throttleKey, false)

	// A time already past means the full budget is back.
	setSecondsAhead(t, pool, user, -3600)
	assertConsume(t, pool, user, throttleKey, true)
	assertSecondsAhead(t, pool, user, throttleStep)

	for range throttleBurst - 1 {
		assertConsume(t, pool, user, throttleKey, true)
	}

	assertConsume(t, pool, user, throttleKey, false)

	// Clearing gives back the full budget for that key only.
	clearThrottle(t, pool, user, throttleKey)

	if got := throttlesOf(t, pool, user); len(got) != 1 || got[otherKey] == "" {
		t.Fatalf("throttles after clearing %q = %v, want only %q", throttleKey, got, otherKey)
	}

	assertConsumeBurst(t, pool, user, throttleKey)

	// Clearing a missing key or an unknown user is a no-op.
	clearThrottle(t, pool, other, otherKey)
	clearThrottle(t, pool, uuid.New(), throttleKey)

	if got := throttlesOf(t, pool, other); len(got) != 1 || got[throttleKey] == "" {
		t.Fatalf("other user throttles = %v, want only %q", got, throttleKey)
	}

	granted, err := consumeThrottle(t.Context(), pool, uuid.New(), throttleKey)
	if err != nil || granted {
		t.Fatalf("unknown user attempt = (%t, %v), want (false, nil)", granted, err)
	}
}

func TestConsumeThrottleFailsClosedOnCorruptState(t *testing.T) {
	t.Parallel()

	pool := openThrottleDatabase(t)
	user := throttleUser(t, pool)

	execThrottleSQL(
		t,
		pool,
		`UPDATE auth.users SET throttles = '{"totp": "not a time"}' WHERE id = $1`,
		user,
	)

	granted, err := consumeThrottle(t.Context(), pool, user, throttleKey)
	if err == nil || granted {
		t.Fatalf("attempt on corrupt state = (%t, %v), want an error", granted, err)
	}
}

func TestConsumeThrottleConcurrent(t *testing.T) {
	t.Parallel()

	const workers = 20

	pool := openThrottleDatabase(t)
	user := throttleUser(t, pool)

	ctx, cancel := context.WithTimeout(t.Context(), throttleTimeout)
	defer cancel()

	ready := make(chan error, workers)
	start := make(chan struct{})
	results := make(chan throttleResult, workers)

	for range workers {
		go func() {
			conn, err := pool.Acquire(ctx)
			ready <- err

			if err != nil {
				return
			}

			defer conn.Release()

			select {
			case <-ctx.Done():
				return
			case <-start:
			}

			granted, err := consumeThrottle(ctx, conn, user, throttleKey)
			results <- throttleResult{granted, err}
		}()
	}

	waitForThrottleWorkers(ctx, t, ready, workers)
	close(start)

	granted := 0

	for range workers {
		select {
		case res := <-results:
			if res.err != nil {
				t.Fatal(res.err)
			}

			if res.granted {
				granted++
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}

	if granted != throttleBurst {
		t.Fatalf("concurrent grants = %d, want %d", granted, throttleBurst)
	}

	assertSecondsAhead(t, pool, user, throttleWindow)
}

func waitForThrottleWorkers(
	ctx context.Context, t *testing.T, ready <-chan error, workers int,
) {
	t.Helper()

	for range workers {
		select {
		case err := <-ready:
			if err != nil {
				t.Fatal(err)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
}

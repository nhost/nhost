package sql_test

import (
	"context"
	"log/slog"
	"net/url"
	"os"
	"sync"
	"sync/atomic"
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
	ctx context.Context, pool *pgxpool.Pool, user uuid.UUID, key string,
) (bool, error) {
	rows, err := sql.New(pool).ConsumeThrottle(ctx, sql.ConsumeThrottleParams{
		UserID:        user,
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

	// A denied attempt leaves the row unchanged.
	exhausted := storedThrottle(t, pool, user, throttleKey)
	assertConsume(t, pool, user, throttleKey, false)

	if got := storedThrottle(t, pool, user, throttleKey); got != exhausted {
		t.Fatalf("denied attempt changed %s to %s, want %s", throttleKey, got, exhausted)
	}

	// Other users and other keys of the same user are independent.
	assertConsume(t, pool, other, throttleKey, true)
	assertConsume(t, pool, user, otherKey, true)

	if got := storedThrottle(t, pool, user, throttleKey); got != exhausted {
		t.Fatalf("attempt on %q changed %q to %s", otherKey, throttleKey, got)
	}

	// Each step gives back one attempt.
	setSecondsAhead(t, pool, user, throttleWindow-throttleStep+throttleSlack)
	assertConsume(t, pool, user, throttleKey, false)
	setSecondsAhead(t, pool, user, throttleWindow-throttleStep-throttleSlack)
	assertConsume(t, pool, user, throttleKey, true)
	assertConsume(t, pool, user, throttleKey, false)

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
	granted, err := consumeThrottle(t.Context(), pool, uuid.New(), throttleKey)
	if err == nil || granted {
		t.Fatalf("unknown user attempt = (%t, %v), want (false, error)", granted, err)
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

			ok, err := consumeThrottle(t.Context(), pool, user, throttleKey)
			if err != nil {
				errs <- err
			} else if ok {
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

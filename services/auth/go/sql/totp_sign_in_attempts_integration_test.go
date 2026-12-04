package sql_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nhost/nhost/services/auth/go/migrations"
	"github.com/nhost/nhost/services/auth/go/sql"
)

const admissionTimeout = 30 * time.Second

type admissionResult struct {
	granted bool
	err     error
}

type admissionFixture struct {
	admin  *pgxpool.Pool
	config *pgxpool.Config
	role   string
}

func openAdmissionFixture(t *testing.T) admissionFixture {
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

	server := openAdmissionPool(t, config)
	database := "auth_attempt_test_" + uuid.NewString()
	role := pgx.Identifier{database + "_role"}.Sanitize()
	quotedDatabase := pgx.Identifier{database}.Sanitize()

	execAdmissionSQL(t, server, "CREATE ROLE "+role+" NOLOGIN")
	t.Cleanup(func() { cleanupAdmissionSQL(t, server, "DROP ROLE "+role) })
	execAdmissionSQL(t, server, "CREATE DATABASE "+quotedDatabase)
	t.Cleanup(
		func() { cleanupAdmissionSQL(t, server, "DROP DATABASE "+quotedDatabase+" WITH (FORCE)") },
	)

	config = config.Copy()
	config.ConnConfig.Database = database
	admin := openAdmissionPool(t, config)
	execAdmissionSQL(t, admin, "CREATE SCHEMA auth")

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
		t.Fatalf("migrating admission database: %v", err)
	}

	t.Cleanup(func() { cleanupAdmissionSQL(t, admin, "DROP OWNED BY "+role) })
	execAdmissionSQL(t, admin, "GRANT USAGE ON SCHEMA auth TO "+role)
	execAdmissionSQL(
		t,
		admin,
		"GRANT SELECT, INSERT, UPDATE ON auth.totp_sign_in_attempts TO "+role,
	)
	execAdmissionSQL(
		t,
		admin,
		"GRANT EXECUTE ON FUNCTION auth.reserve_totp_sign_in_attempt(uuid), auth.prune_totp_sign_in_attempts(timestamptz[], timestamptz) TO "+role,
	)

	return admissionFixture{admin: admin, config: config, role: role}
}

func openAdmissionPool(t *testing.T, config *pgxpool.Config) *pgxpool.Pool {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), admissionTimeout)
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

func (f admissionFixture) runtimePool(t *testing.T) *pgxpool.Pool {
	t.Helper()

	config := f.config.Copy()
	config.MaxConns = 24
	config.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		_, err := conn.Exec(ctx, "SET ROLE "+f.role)
		if err != nil {
			return fmt.Errorf("setting runtime role: %w", err)
		}

		return nil
	}

	return openAdmissionPool(t, config)
}

func cleanupAdmissionSQL(t *testing.T, pool *pgxpool.Pool, statement string) {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), admissionTimeout)
	defer cancel()

	if _, err := pool.Exec(ctx, statement); err != nil {
		t.Errorf("cleaning up admission fixture: %v", err)
	}
}

func execAdmissionSQL(t *testing.T, pool *pgxpool.Pool, statement string, args ...any) {
	t.Helper()

	if _, err := pool.Exec(t.Context(), statement, args...); err != nil {
		t.Fatalf("executing admission fixture SQL: %v", err)
	}
}

func admissionUser(t *testing.T, pool *pgxpool.Pool) uuid.UUID {
	t.Helper()

	id := uuid.New()
	execAdmissionSQL(t, pool, "INSERT INTO auth.users (id, locale) VALUES ($1, 'en')", id)

	return id
}

func reserveAttempt(t *testing.T, pool *pgxpool.Pool, user uuid.UUID, want bool) {
	t.Helper()

	got, err := sql.New(pool).ReserveTOTPSignInAttempt(t.Context(), user)
	if err != nil || got != want {
		t.Fatalf("reservation = (%t, %v), want (%t, nil)", got, err, want)
	}
}

func admissionTimes(t *testing.T, pool *pgxpool.Pool, user uuid.UUID) []time.Time {
	t.Helper()

	var times []time.Time
	if err := pool.QueryRow(t.Context(), "SELECT attempted_at FROM auth.totp_sign_in_attempts WHERE user_id = $1", user).
		Scan(&times); err != nil {
		t.Fatal(err)
	}

	return times
}

func TestTOTPAdmissionPersistenceAndExpiry(t *testing.T) {
	t.Parallel()
	f := openAdmissionFixture(t)
	pool := f.runtimePool(t)

	var restricted bool
	if err := pool.QueryRow(t.Context(), `SELECT NOT rolsuper AND NOT rolcanlogin AND NOT has_table_privilege(current_user, 'auth.users', 'SELECT') FROM pg_roles WHERE rolname = current_user`).
		Scan(&restricted); err != nil ||
		!restricted {
		t.Fatalf("runtime role not restricted: %t, %v", restricted, err)
	}

	user := admissionUser(t, f.admin)

	other := admissionUser(t, f.admin)
	for range 5 {
		reserveAttempt(t, pool, user, true)
	}

	before := admissionTimes(t, pool, user)
	if len(before) != 5 {
		t.Fatalf("stored %d timestamps, want 5", len(before))
	}

	reserveAttempt(t, pool, user, false)
	secondPool := f.runtimePool(t)
	reserveAttempt(t, secondPool, user, false)
	secondPool.Close()
	pool.Close()
	pool = f.runtimePool(t)
	reserveAttempt(t, pool, user, false)

	if diff := cmp.Diff(before, admissionTimes(t, pool, user)); diff != "" {
		t.Fatalf("denial changed timestamps (-want +got): %s", diff)
	}

	reserveAttempt(t, pool, other, true)
	// Expire one entry; the other four must continue to consume capacity.
	execAdmissionSQL(
		t,
		f.admin,
		`UPDATE auth.totp_sign_in_attempts SET attempted_at[1] = clock_timestamp() - interval '6 minutes' WHERE user_id = $1`,
		user,
	)
	reserveAttempt(t, pool, user, true)
	reserveAttempt(t, pool, user, false)

	after := admissionTimes(t, pool, user)
	if len(after) != 5 {
		t.Fatalf("partial recovery stored %d timestamps", len(after))
	}

	if diff := cmp.Diff(before[1:], after[:4]); diff != "" {
		t.Fatalf("partial recovery changed surviving timestamps: %s", diff)
	}

	execAdmissionSQL(
		t,
		f.admin,
		`UPDATE auth.totp_sign_in_attempts SET attempted_at = ARRAY(SELECT ts - interval '6 minutes' FROM unnest(attempted_at) ts) WHERE user_id = $1`,
		user,
	)

	for range 5 {
		reserveAttempt(t, pool, user, true)
	}

	reserveAttempt(t, pool, user, false)
	execAdmissionSQL(t, f.admin, "DELETE FROM auth.users WHERE id = $1", user)

	var count int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM auth.totp_sign_in_attempts WHERE user_id = $1", user).
		Scan(&count); err != nil ||
		count != 0 {
		t.Fatalf("cascade count = %d, error = %v", count, err)
	}
}

func TestTOTPPruningCutoff(t *testing.T) {
	t.Parallel()
	f := openAdmissionFixture(t)
	pool := f.runtimePool(t)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	cutoff := now.Add(-5 * time.Minute)
	newer := cutoff.Add(time.Microsecond)

	var got []time.Time
	if err := pool.QueryRow(t.Context(), "SELECT auth.prune_totp_sign_in_attempts($1, $2)", []time.Time{cutoff.Add(-time.Microsecond), cutoff, newer, now}, now).
		Scan(&got); err != nil {
		t.Fatal(err)
	}

	if diff := cmp.Diff([]time.Time{newer, now}, got); diff != "" {
		t.Fatalf("pruning mismatch: %s", diff)
	}
}

func TestTOTPAdmissionConcurrent(t *testing.T) {
	t.Parallel()
	f := openAdmissionFixture(t)

	pool := f.runtimePool(t)
	for _, existing := range []bool{false, true} {
		user := admissionUser(t, f.admin)
		if existing {
			execAdmissionSQL(
				t,
				f.admin,
				"INSERT INTO auth.totp_sign_in_attempts (user_id) VALUES ($1)",
				user,
			)
		}

		assertConcurrentAdmissions(t, pool, user)
	}
}

func assertConcurrentAdmissions(t *testing.T, pool *pgxpool.Pool, user uuid.UUID) {
	t.Helper()

	const workers = 20

	ctx, cancel := context.WithTimeout(t.Context(), admissionTimeout)
	defer cancel()

	ready := make(chan error, workers)
	start := make(chan struct{})

	results := make(chan admissionResult, workers)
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

			granted, err := sql.New(conn).ReserveTOTPSignInAttempt(ctx, user)
			results <- admissionResult{granted, err}
		}()
	}

	waitForAdmissionWorkers(ctx, t, ready, workers)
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

	if granted != 5 || len(admissionTimes(t, pool, user)) != 5 {
		t.Fatalf("concurrent grants = %d, want 5", granted)
	}
}

func waitForAdmissionWorkers(ctx context.Context, t *testing.T, ready <-chan error, workers int) {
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

func TestTOTPAdmissionSamplesAfterLock(t *testing.T) {
	t.Parallel()
	f := openAdmissionFixture(t)
	pool := f.runtimePool(t)
	user := admissionUser(t, f.admin)
	execAdmissionSQL(
		t,
		f.admin,
		"INSERT INTO auth.totp_sign_in_attempts (user_id) VALUES ($1)",
		user,
	)

	ctx, cancel := context.WithTimeout(t.Context(), admissionTimeout)
	defer cancel()

	tx, err := f.admin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}

	defer func() {
		if err := tx.Rollback(
			context.WithoutCancel(ctx),
		); err != nil &&
			!errors.Is(err, pgx.ErrTxClosed) {
			t.Error(err)
		}
	}()

	var holder int32
	if err := tx.QueryRow(ctx, "SELECT pg_backend_pid() FROM auth.totp_sign_in_attempts WHERE user_id = $1 FOR UPDATE", user).
		Scan(&holder); err != nil {
		t.Fatal(err)
	}

	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}

	pid := conn.Conn().PgConn().PID()

	result := make(chan admissionResult, 1)
	go func() {
		defer conn.Release()

		granted, err := sql.New(conn).ReserveTOTPSignInAttempt(ctx, user)
		result <- admissionResult{granted, err}
	}()

	waitForAdmissionLock(ctx, t, f.admin, pid, holder)

	var beforeCommit time.Time
	if err := tx.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&beforeCommit); err != nil {
		t.Fatal(err)
	}

	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	select {
	case res := <-result:
		if res.err != nil || !res.granted {
			t.Fatalf("reservation after lock = (%t, %v)", res.granted, res.err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}

	times := admissionTimes(t, pool, user)
	if len(times) != 1 || times[0].Before(beforeCommit) {
		t.Fatal("admission timestamp predates lock release")
	}
}

func waitForAdmissionLock(
	ctx context.Context,
	t *testing.T,
	pool *pgxpool.Pool,
	pid uint32,
	holder int32,
) {
	t.Helper()

	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()

	for {
		var blocked bool
		if err := pool.QueryRow(ctx, "SELECT $1 = ANY(pg_blocking_pids($2))", holder, int32(pid)).
			Scan(&blocked); err != nil {
			t.Fatal(err)
		}

		if blocked {
			return
		}

		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-ticker.C:
		}
	}
}

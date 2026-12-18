package sql_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nhost/nhost/services/auth/go/sql"
	"github.com/nhost/nhost/services/auth/go/sql/mock"
	"go.uber.org/mock/gomock"
)

func entraAccount(t *testing.T, pool *pgxpool.Pool) sql.AutoLinkEntraIDParams {
	t.Helper()

	arg := sql.AutoLinkEntraIDParams{
		UserID:         uuid.New(),
		Email:          uuid.NewString() + "@example.com",
		ProviderUserID: uuid.NewString(),
	}
	execTestSQL(t, pool, `INSERT INTO auth.users (id, locale, email, email_verified)
		VALUES ($1, 'en', $2, true)`, arg.UserID, arg.Email)

	return arg
}

func assertEntraSubjects(t *testing.T, pool *pgxpool.Pool, userID uuid.UUID, want ...string) {
	t.Helper()

	var (
		got          []string
		storedTokens int
	)
	if err := pool.QueryRow(t.Context(), `SELECT array_agg(provider_user_id),
		count(*) FILTER (WHERE access_token <> 'unset' OR refresh_token IS NOT NULL)
		FROM auth.user_providers WHERE user_id = $1 AND provider_id = 'entraid'`, userID,
	).Scan(&got, &storedTokens); err != nil {
		t.Fatal(err)
	}

	slices.Sort(got)
	slices.Sort(want)

	if !slices.Equal(got, want) || storedTokens != 0 {
		t.Fatalf(
			"Entra subjects = %v, want %v; rows with stored tokens = %d",
			got,
			want,
			storedTokens,
		)
	}
}

func queuedAutoLink(
	t *testing.T, pool *pgxpool.Pool, arg sql.AutoLinkEntraIDParams,
) <-chan queuedResult[sql.AuthUser] {
	t.Helper()

	return awaitQueued(t, pool, func(ctx context.Context, db sql.DBTX) queuedResult[sql.AuthUser] {
		user, err := sql.New(db).AutoLinkEntraID(ctx, arg)
		return queuedResult[sql.AuthUser]{value: user, err: err}
	})
}

func queueSecondLink(
	t *testing.T, pool *pgxpool.Pool, arg sql.AutoLinkEntraIDParams, connect bool,
) <-chan queuedResult[uuid.UUID] {
	t.Helper()

	return awaitQueued(t, pool, func(ctx context.Context, db sql.DBTX) queuedResult[uuid.UUID] {
		if connect {
			link, err := sql.New(db).ConnectEntraID(ctx, sql.ConnectEntraIDParams{
				UserID:         arg.UserID,
				ProviderUserID: arg.ProviderUserID,
			})

			return queuedResult[uuid.UUID]{value: link.UserID, err: err}
		}

		user, err := sql.New(db).AutoLinkEntraID(ctx, arg)

		return queuedResult[uuid.UUID]{value: user.ID, err: err}
	})
}

func assertEntraSubjectConflict(t *testing.T, err error) {
	t.Helper()

	pgErr, ok := errors.AsType[*pgconn.PgError](err)
	if !ok || pgErr.Code != "23505" ||
		pgErr.ConstraintName != "user_providers_provider_id_provider_user_id_key" {
		t.Fatalf("duplicate connect = %v, want subject uniqueness conflict", err)
	}
}

func TestAutoLinkEntraIDFirst(t *testing.T) {
	t.Parallel()

	pool := openTestDatabase(t)
	tests := []struct {
		name                 string
		connect, sameSubject bool
	}{
		{name: "second automatic link refused"},
		{name: "same automatic subject refused", sameSubject: true},
		{name: "authenticated connect adds a subject", connect: true},
		{
			name:        "same subject connect cannot claim the index first",
			connect:     true,
			sameSubject: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			arg := entraAccount(t, pool)

			other := arg
			if !tt.sameSubject {
				other.ProviderUserID = uuid.NewString()
			}

			// Queue both behind a third transaction so the first automatic link
			// gets the parent lock first, with both statements already started.
			hold := beginTestTx(t, pool)
			execTestSQL(t, hold, "SELECT id FROM auth.users WHERE id = $1 FOR UPDATE", arg.UserID)
			first := queuedAutoLink(t, pool, arg)
			second := queueSecondLink(t, pool, other, tt.connect)

			if err := hold.Commit(t.Context()); err != nil {
				t.Fatal(err)
			}

			if got := <-first; got.err != nil || got.value.ID != arg.UserID {
				t.Fatalf("first automatic link = (%s, %v)", got.value.ID, got.err)
			}

			got := <-second
			want := []string{arg.ProviderUserID}

			switch {
			case !tt.connect:
				if !errors.Is(got.err, sql.ErrEntraIDAlreadyLinked) || got.value != uuid.Nil {
					t.Fatalf(
						"second automatic link = (%s, %v), want no user and conflict",
						got.value,
						got.err,
					)
				}
			case tt.sameSubject:
				assertEntraSubjectConflict(t, got.err)
			default:
				if got.err != nil || got.value != arg.UserID {
					t.Fatalf("distinct connect = (%s, %v)", got.value, got.err)
				}

				want = append(want, other.ProviderUserID)
			}

			assertEntraSubjects(t, pool, arg.UserID, want...)
		})
	}
}

func TestAutoLinkEntraIDAfterConnect(t *testing.T) {
	t.Parallel()

	pool := openTestDatabase(t)
	tests := []struct {
		name                  string
		rollback, sameSubject bool
	}{
		{name: "committed connect blocks automatic link"},
		{name: "same subject already connected", sameSubject: true},
		{name: "rolled back connect leaves first link available", rollback: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			arg := entraAccount(t, pool)

			subject := uuid.NewString()
			if tt.sameSubject {
				subject = arg.ProviderUserID
			}

			tx := beginTestTx(t, pool)

			link, err := sql.New(tx).ConnectEntraID(t.Context(), sql.ConnectEntraIDParams{
				UserID:         arg.UserID,
				ProviderUserID: subject,
			})
			if err != nil || link.UserID != arg.UserID || link.ProviderUserID != subject ||
				link.ProviderID != "entraid" {
				t.Fatalf("unexpected connect result for %s: %v", link.UserID, err)
			}

			attempt := queuedAutoLink(t, pool, arg)
			if tt.rollback {
				if err := tx.Rollback(t.Context()); err != nil {
					t.Fatal(err)
				}

				if got := <-attempt; got.err != nil || got.value.ID != arg.UserID {
					t.Fatalf("automatic link after rollback = (%s, %v)", got.value.ID, got.err)
				}

				assertEntraSubjects(t, pool, arg.UserID, arg.ProviderUserID)

				return
			}

			if err := tx.Commit(t.Context()); err != nil {
				t.Fatal(err)
			}

			if got := <-attempt; !errors.Is(got.err, sql.ErrEntraIDAlreadyLinked) ||
				got.value.ID != uuid.Nil {
				t.Fatalf(
					"automatic link after commit = (%s, %v), want no user and conflict",
					got.value.ID,
					got.err,
				)
			}

			assertEntraSubjects(t, pool, arg.UserID, subject)
		})
	}
}

func TestAutoLinkEntraIDRechecksUser(t *testing.T) {
	t.Parallel()

	pool := openTestDatabase(t)
	tests := []struct {
		name, change string
		eligible     bool
	}{
		{
			name:   "email changed",
			change: "UPDATE auth.users SET email = 'changed@example.com' WHERE id = $1",
		},
		{
			name:   "verification revoked",
			change: "UPDATE auth.users SET email_verified = false WHERE id = $1",
		},
		{name: "disabled", change: "UPDATE auth.users SET disabled = true WHERE id = $1"},
		{name: "anonymous", change: "UPDATE auth.users SET is_anonymous = true WHERE id = $1"},
		{name: "deleted", change: "DELETE FROM auth.users WHERE id = $1"},
		{
			name:     "current user returned",
			change:   "UPDATE auth.users SET display_name = 'updated' WHERE id = $1",
			eligible: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			arg := entraAccount(t, pool)
			tx := beginTestTx(t, pool)
			execTestSQL(t, tx, tt.change, arg.UserID)
			attempt := queuedAutoLink(t, pool, arg)

			if err := tx.Commit(t.Context()); err != nil {
				t.Fatal(err)
			}

			got := <-attempt
			if tt.eligible {
				if got.err != nil || got.value.ID != arg.UserID ||
					got.value.DisplayName != "updated" {
					t.Fatalf(
						"expected the updated user, got ID %s, error %v",
						got.value.ID,
						got.err,
					)
				}

				assertEntraSubjects(t, pool, arg.UserID, arg.ProviderUserID)

				return
			}

			if !errors.Is(got.err, pgx.ErrNoRows) || got.value.ID != uuid.Nil {
				t.Fatalf(
					"ineligible target = (%s, %v), want no user and ErrNoRows",
					got.value.ID,
					got.err,
				)
			}

			assertEntraSubjects(t, pool, arg.UserID)
		})
	}
}

func TestAutoLinkEntraIDOwnership(t *testing.T) {
	t.Parallel()

	pool := openTestDatabase(t)
	q := sql.New(pool)
	arg := entraAccount(t, pool)
	other := entraAccount(t, pool)

	wrongAccount := arg
	wrongAccount.UserID = other.UserID

	if _, err := q.AutoLinkEntraID(t.Context(), wrongAccount); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("mismatched ID and email = %v, want ErrNoRows", err)
	}

	if _, err := q.AutoLinkEntraID(t.Context(), other); err != nil {
		t.Fatal(err)
	}

	taken := arg
	taken.ProviderUserID = other.ProviderUserID

	_, err := q.AutoLinkEntraID(t.Context(), taken)
	if !errors.Is(err, sql.ErrEntraIDAlreadyLinked) {
		t.Fatalf("subject owned by another user = %v, want conflict", err)
	}

	if _, err := q.InsertUserProvider(t.Context(), sql.InsertUserProviderParams{
		UserID:         arg.UserID,
		ProviderID:     "azuread",
		ProviderUserID: arg.ProviderUserID,
	}); err != nil {
		t.Fatal(err)
	}

	// The database compares email as citext; the returned account keeps its stored spelling.
	upper := arg
	upper.Email = strings.ToUpper(arg.Email)

	user, err := q.AutoLinkEntraID(t.Context(), upper)
	if err != nil || user.ID != arg.UserID || !user.EmailVerified ||
		user.Email != sql.Text(arg.Email) {
		t.Fatalf("expected the verified account, got ID %s, error %v", user.ID, err)
	}

	assertEntraSubjects(t, pool, arg.UserID, arg.ProviderUserID)
	assertEntraSubjects(t, pool, other.UserID, other.ProviderUserID)
}

func TestAutoLinkEntraIDTransaction(t *testing.T) {
	t.Parallel()

	pool := openTestDatabase(t)
	arg := entraAccount(t, pool)

	q := sql.New(struct{ sql.DBTX }{pool})
	if user, err := q.AutoLinkEntraID(t.Context(), arg); err == nil || user.ID != uuid.Nil {
		t.Fatalf("automatic link without BeginTx = (%s, %v), want failure", user.ID, err)
	}

	// A NUL byte cannot be inserted into a PostgreSQL text column. This is a
	// statement error, not an already-linked refusal.
	invalid := arg
	invalid.ProviderUserID = "\x00"

	failed, insertErr := sql.New(pool).AutoLinkEntraID(t.Context(), invalid)

	pgErr, ok := errors.AsType[*pgconn.PgError](insertErr)
	if !ok || pgErr.Code != "22021" || failed.ID != uuid.Nil {
		t.Fatalf("failed insert = (%s, %v), want no user and encoding error", failed.ID, insertErr)
	}

	// Make pgx report a commit that turned into a rollback, after the insert succeeded.
	beginner := mock.NewMockTxBeginner(gomock.NewController(t))
	beginner.EXPECT().BeginTx(gomock.Any(), pgx.TxOptions{IsoLevel: pgx.ReadCommitted}).
		DoAndReturn(func(ctx context.Context, opts pgx.TxOptions) (pgx.Tx, error) {
			opts.CommitQuery = "ROLLBACK"
			return pool.BeginTx(ctx, opts)
		})
	q = sql.New(struct {
		sql.DBTX
		sql.TxBeginner
	}{pool, beginner})

	user, err := q.AutoLinkEntraID(t.Context(), arg)
	if !errors.Is(err, pgx.ErrTxCommitRollback) || user.ID != uuid.Nil {
		t.Fatalf("failed commit = (%s, %v), want no user and commit error", user.ID, err)
	}

	assertEntraSubjects(t, pool, arg.UserID)
}

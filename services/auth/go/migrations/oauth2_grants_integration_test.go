//nolint:testpackage // Reuses the embedded migration bundle and isolated PostgreSQL harness.
package migrations

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nhost/nhost/internal/lib/pgmigrate"
	authsql "github.com/nhost/nhost/services/auth/go/sql"
)

func migrateOAuth2TestDatabase(t *testing.T, database *sql.DB, version uint) {
	t.Helper()

	if err := pgmigrate.Migrate(t.Context(), slog.New(slog.DiscardHandler), database,
		authMigrationBundleThrough(t, version), postgresMigrationPath, schemaName); err != nil {
		t.Fatalf("migrating to %d: %v", version, err)
	}
}

func oauth2TestQueries(t *testing.T, database *sql.DB) *authsql.Queries {
	t.Helper()

	var name string
	if err := database.QueryRowContext(t.Context(), "SELECT current_database()").
		Scan(&name); err != nil {
		t.Fatal(err)
	}

	pool, err := pgxpool.New(t.Context(), authMigrationDSNWithDatabase(t,
		os.Getenv(authMigrationTestEnvironmentPrefix+"DSN"), name))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(pool.Close)

	return authsql.New(pool)
}

func seedOAuth2GrantTest(t *testing.T, database *sql.DB) (uuid.UUID, uuid.UUID) {
	t.Helper()

	userID, requestID := uuid.New(), uuid.New()
	if _, err := database.ExecContext(
		t.Context(),
		"INSERT INTO auth.users(id, locale) VALUES ($1, 'en')",
		userID,
	); err != nil {
		t.Fatal(err)
	}

	executeAuthMigrationSQL(
		t,
		database,
		"INSERT INTO auth.oauth2_clients(client_id) VALUES ('grant-test-client')",
	)

	if _, err := database.ExecContext(t.Context(), `INSERT INTO auth.oauth2_auth_requests
        (id, client_id, redirect_uri, response_type, expires_at)
        VALUES ($1, 'grant-test-client', 'https://example.com/callback', 'code', now() + interval '10 minutes')`, requestID); err != nil {
		t.Fatal(err)
	}

	return userID, requestID
}

func completeOAuth2TestLogin(
	ctx context.Context,
	queries *authsql.Queries,
	userID, requestID uuid.UUID,
) (authsql.CompleteOAuth2LoginAndInsertCodeRow, error) {
	result, err := queries.CompleteOAuth2LoginAndInsertCode(
		ctx,
		authsql.CompleteOAuth2LoginAndInsertCodeParams{
			ID: authsql.UUID(
				requestID,
			),
			UserID:  authsql.UUID(userID),
			GrantID: authsql.UUID(uuid.New()),
			CodeHash: authsql.Text(
				uuid.NewString(),
			),
			ExpiresAt: authsql.TimestampTz(time.Now().Add(time.Minute)),
		},
	)
	if err != nil {
		return result, fmt.Errorf("completing test consent: %w", err)
	}

	return result, nil
}

func exchangeOAuth2TestCode(
	t *testing.T,
	queries *authsql.Queries,
	userID uuid.UUID,
	codeHash string,
) authsql.AuthOauth2RefreshToken {
	t.Helper()

	token, err := queries.ConsumeOAuth2CodeAndInsertRefreshToken(
		t.Context(),
		authsql.ConsumeOAuth2CodeAndInsertRefreshTokenParams{
			CodeHash:  codeHash,
			TokenHash: uuid.NewString(),
			ClientID:  "grant-test-client",
			UserID:    userID,
			Scopes:    []string{"openid"},
			ExpiresAt: authsql.TimestampTz(time.Now().Add(time.Hour)),
		},
	)
	if err != nil {
		t.Fatalf("exchanging code: %v", err)
	}

	return token
}

func assertOAuth2TestCount(t *testing.T, database *sql.DB, statement string, want int) {
	t.Helper()

	var got int
	if err := database.QueryRowContext(t.Context(), statement).Scan(&got); err != nil {
		t.Fatal(err)
	}

	if got != want {
		t.Fatalf("%s = %d, want %d", statement, got, want)
	}
}

func cleanupOAuth2TestRecords(t *testing.T, queries *authsql.Queries) {
	t.Helper()

	for _, cleanup := range []func(context.Context) error{
		queries.DeleteExpiredOAuth2AuthRequests,
		queries.DeleteExpiredOAuth2AuthorizationCodes,
		queries.DeleteExpiredOAuth2RefreshTokens,
		queries.DeleteOrphanedOAuth2Grants,
	} {
		if err := cleanup(t.Context()); err != nil {
			t.Fatalf("cleaning up expired records: %v", err)
		}
	}
}

func TestOAuth2GrantConcurrentCompletion(t *testing.T) {
	t.Parallel()
	database := openAuthMigrationTestDatabase(t)
	executeAuthMigrationSQL(t, database, "CREATE SCHEMA auth")
	migrateOAuth2TestDatabase(t, database, 28)
	queries := oauth2TestQueries(t, database)
	userID, requestID := seedOAuth2GrantTest(t, database)

	const completions = 12

	results := make(chan error, completions)

	var workers sync.WaitGroup

	start := make(chan struct{})
	for range completions {
		workers.Go(func() {
			<-start

			_, err := completeOAuth2TestLogin(t.Context(), queries, userID, requestID)
			results <- err
		})
	}

	close(start)
	workers.Wait()
	close(results)

	successes := 0
	for err := range results {
		if err == nil {
			successes++
		} else if !errors.Is(err, pgx.ErrNoRows) {
			t.Fatalf("completing login: %v", err)
		}
	}

	if successes != 1 {
		t.Fatalf("successful completions = %d, want 1", successes)
	}

	assertOAuth2TestCount(t, database, "SELECT count(*) FROM auth.oauth2_grants", 1)
	assertOAuth2TestCount(t, database, "SELECT count(*) FROM auth.oauth2_authorization_codes", 1)
	assertOAuth2TestCount(t, database, `SELECT count(*) FROM auth.oauth2_auth_requests ar
        JOIN auth.oauth2_grants g ON g.id = ar.grant_id WHERE ar.done AND ar.user_id = g.user_id AND ar.client_id = g.client_id`, 1)
}

func TestOAuth2GrantLifecycle(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		run  func(*testing.T, *sql.DB, *authsql.Queries, uuid.UUID, authsql.CompleteOAuth2LoginAndInsertCodeRow)
	}{
		{
			name: "abandoned consent",
			run: func(t *testing.T, db *sql.DB, q *authsql.Queries, _ uuid.UUID, _ authsql.CompleteOAuth2LoginAndInsertCodeRow) {
				t.Helper()
				executeAuthMigrationSQL(
					t,
					db,
					"UPDATE auth.oauth2_auth_requests SET expires_at = now() - interval '1 second'",
				)
				cleanupOAuth2TestRecords(t, q)
				assertOAuth2TestCount(
					t,
					db,
					"SELECT count(*) FROM auth.oauth2_authorization_codes",
					0,
				)
				assertOAuth2TestCount(t, db, "SELECT count(*) FROM auth.oauth2_grants", 0)
			},
		},
		{
			name: "pending consent survives cleanup",
			run:  testPendingOAuth2Grant,
		},
		{
			name: "active refresh outlives request then expires",
			run:  testActiveOAuth2Grant,
		},
		{
			name: "client deletion",
			run: func(t *testing.T, db *sql.DB, q *authsql.Queries, userID uuid.UUID, code authsql.CompleteOAuth2LoginAndInsertCodeRow) {
				t.Helper()
				exchangeOAuth2TestCode(t, q, userID, code.CodeHash)
				executeAuthMigrationSQL(t, db, "DELETE FROM auth.oauth2_clients")
			},
		},
		{
			name: "user deletion",
			run: func(t *testing.T, db *sql.DB, q *authsql.Queries, userID uuid.UUID, code authsql.CompleteOAuth2LoginAndInsertCodeRow) {
				t.Helper()
				exchangeOAuth2TestCode(t, q, userID, code.CodeHash)
				executeAuthMigrationSQL(t, db, "DELETE FROM auth.users")
			},
		},
		{
			name: "password change also revokes legacy tokens",
			run: func(t *testing.T, db *sql.DB, q *authsql.Queries, userID uuid.UUID, code authsql.CompleteOAuth2LoginAndInsertCodeRow) {
				t.Helper()
				exchangeOAuth2TestCode(t, q, userID, code.CodeHash)

				if _, err := db.ExecContext(
					t.Context(),
					`INSERT INTO auth.oauth2_refresh_tokens(token_hash, client_id, user_id, expires_at)
                VALUES ('legacy', 'grant-test-client', $1, now() + interval '1 hour')`,
					userID,
				); err != nil {
					t.Fatal(err)
				}

				if _, err := q.UpdateUserChangePassword(
					t.Context(),
					authsql.UpdateUserChangePasswordParams{
						ID: userID, PasswordHash: authsql.Text("new-password-hash"),
					},
				); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "revoke is client-bound and supports legacy",
			run: func(t *testing.T, db *sql.DB, q *authsql.Queries, userID uuid.UUID, code authsql.CompleteOAuth2LoginAndInsertCodeRow) {
				t.Helper()

				token := exchangeOAuth2TestCode(t, q, userID, code.CodeHash)
				if err := q.DeleteOAuth2RefreshTokenByHashAndClientID(
					t.Context(),
					authsql.DeleteOAuth2RefreshTokenByHashAndClientIDParams{
						TokenHash: token.TokenHash, ClientID: "another-client",
					},
				); err != nil {
					t.Fatal(err)
				}

				assertOAuth2TestCount(t, db, "SELECT count(*) FROM auth.oauth2_grants", 1)

				revoke := authsql.DeleteOAuth2RefreshTokenByHashAndClientIDParams{
					TokenHash: token.TokenHash, ClientID: token.ClientID,
				}
				if err := q.DeleteOAuth2RefreshTokenByHashAndClientID(
					t.Context(),
					revoke,
				); err != nil {
					t.Fatal(err)
				}

				assertOAuth2TestCount(t, db, "SELECT count(*) FROM public.grant_items", 0)

				if err := q.DeleteOAuth2RefreshTokenByHashAndClientID(
					t.Context(),
					revoke,
				); err != nil {
					t.Fatalf("revoking an already-revoked token: %v", err)
				}

				if _, err := db.ExecContext(
					t.Context(),
					`INSERT INTO auth.oauth2_refresh_tokens(token_hash, client_id, user_id, expires_at)
                VALUES ('legacy', 'grant-test-client', $1, now() + interval '1 hour')`,
					userID,
				); err != nil {
					t.Fatal(err)
				}

				if err := q.DeleteOAuth2RefreshTokenByHashAndClientID(
					t.Context(),
					authsql.DeleteOAuth2RefreshTokenByHashAndClientIDParams{
						TokenHash: "legacy", ClientID: token.ClientID,
					},
				); err != nil {
					t.Fatal(err)
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			database := openAuthMigrationTestDatabase(t)
			executeAuthMigrationSQL(t, database, "CREATE SCHEMA auth")
			migrateOAuth2TestDatabase(t, database, 28)
			queries := oauth2TestQueries(t, database)
			userID, requestID := seedOAuth2GrantTest(t, database)

			code, err := completeOAuth2TestLogin(t.Context(), queries, userID, requestID)
			if err != nil {
				t.Fatal(err)
			}

			executeAuthMigrationSQL(t, database, `
				CREATE TABLE public.grant_items (
					grant_id uuid NOT NULL REFERENCES auth.oauth2_grants(id) ON DELETE CASCADE
				);
				INSERT INTO public.grant_items (grant_id) SELECT id FROM auth.oauth2_grants;`)
			assertOAuth2TestCount(t, database, "SELECT count(*) FROM public.grant_items", 1)

			tt.run(t, database, queries, userID, code)
			assertOAuth2TestCount(t, database, "SELECT count(*) FROM public.grant_items", 0)
			assertOAuth2TestCount(t, database, "SELECT count(*) FROM auth.oauth2_grants", 0)
			assertOAuth2TestCount(t, database, "SELECT count(*) FROM auth.oauth2_auth_requests", 0)
			assertOAuth2TestCount(t, database, "SELECT count(*) FROM auth.oauth2_refresh_tokens", 0)
			assertOAuth2TestCount(
				t,
				database,
				"SELECT count(*) FROM auth.oauth2_authorization_codes",
				0,
			)
		})
	}
}

func TestOAuth2GrantFollowsUserIDChange(t *testing.T) {
	t.Parallel()
	database := openAuthMigrationTestDatabase(t)
	executeAuthMigrationSQL(t, database, "CREATE SCHEMA auth")
	migrateOAuth2TestDatabase(t, database, 28)
	queries := oauth2TestQueries(t, database)
	userID, requestID := seedOAuth2GrantTest(t, database)

	code, err := completeOAuth2TestLogin(t.Context(), queries, userID, requestID)
	if err != nil {
		t.Fatal(err)
	}

	exchangeOAuth2TestCode(t, queries, userID, code.CodeHash)

	newUserID := uuid.New()
	if _, err := database.ExecContext(
		t.Context(), "UPDATE auth.users SET id = $1 WHERE id = $2", newUserID, userID,
	); err != nil {
		t.Fatalf("changing the user ID: %v", err)
	}

	for _, statement := range []string{
		"SELECT count(*) FROM auth.oauth2_grants WHERE user_id = $1",
		"SELECT count(*) FROM auth.oauth2_auth_requests WHERE user_id = $1",
		"SELECT count(*) FROM auth.oauth2_refresh_tokens WHERE user_id = $1",
	} {
		var count int
		if err := database.QueryRowContext(t.Context(), statement, newUserID).
			Scan(&count); err != nil {
			t.Fatal(err)
		}

		if count != 1 {
			t.Errorf("%s = %d, want 1", statement, count)
		}
	}
}

// A NULL grant_id marks a legacy row, so deleting a grant must delete the rows
// linked to it, never unlink them. This runs every migration, so a later
// migration that changes a delete rule fails here.
func TestOAuth2GrantForeignKeysCascadeOnDelete(t *testing.T) {
	t.Parallel()
	database := openAuthMigrationTestDatabase(t)
	executeAuthMigrationSQL(t, database, "CREATE SCHEMA auth")

	if err := pgmigrate.Migrate(t.Context(), slog.New(slog.DiscardHandler), database,
		postgresMigrations, postgresMigrationPath, schemaName); err != nil {
		t.Fatalf("migrating: %v", err)
	}

	rows, err := database.QueryContext(t.Context(), `
		SELECT conrelid::regclass::text, conname, confdeltype
		FROM pg_constraint
		WHERE contype = 'f' AND confrelid = 'auth.oauth2_grants'::regclass
		ORDER BY 1, 2`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()

	found := 0
	for rows.Next() {
		var table, name, onDelete string
		if err := rows.Scan(&table, &name, &onDelete); err != nil {
			t.Fatal(err)
		}

		found++

		// c = CASCADE; n = SET NULL, a = NO ACTION, r = RESTRICT, d = SET DEFAULT.
		if onDelete != "c" {
			t.Errorf("%s.%s deletes with %q, want CASCADE", table, name, onDelete)
		}
	}

	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}

	if found < 2 {
		t.Fatalf("found %d foreign keys to auth.oauth2_grants, want at least 2", found)
	}
}

func TestOAuth2OrphanGrantAndStagedSMSUser(t *testing.T) {
	t.Parallel()
	database := openAuthMigrationTestDatabase(t)
	executeAuthMigrationSQL(t, database, "CREATE SCHEMA auth")
	migrateOAuth2TestDatabase(t, database, 28)
	q := oauth2TestQueries(t, database)
	userID, _ := seedOAuth2GrantTest(t, database)
	executeAuthMigrationSQL(t, database, `DELETE FROM auth.oauth2_auth_requests;
        UPDATE auth.users SET new_phone_number = '+15555550123', otp_method_last_used = 'sms';
        INSERT INTO auth.oauth2_grants(id, client_id, user_id)
        SELECT gen_random_uuid(), 'grant-test-client', id FROM auth.users;`)

	_, err := q.UpdateStagedSMSUser(t.Context(), authsql.UpdateStagedSMSUserParams{
		PhoneNumber: authsql.Text("+15555550123"), Disabled: false, DisplayName: "retry",
		Otp: "123456", OtpHashExpiresAt: authsql.TimestampTz(time.Now().Add(time.Minute)),
		Locale: "en", DefaultRole: "user", Metadata: nil, Roles: []string{"user"},
	})
	if !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("staging a user with a grant: %v", err)
	}

	if err := q.DeleteOrphanedOAuth2Grants(t.Context()); err != nil {
		t.Fatal(err)
	}

	assertOAuth2TestCount(t, database, "SELECT count(*) FROM auth.oauth2_grants", 0)

	if _, err := q.GetUser(t.Context(), userID); err != nil {
		t.Fatal(err)
	}
}

func TestOAuth2GrantMigrationRoundTrip(t *testing.T) {
	t.Parallel()
	database := openAuthMigrationTestDatabase(t)
	executeAuthMigrationSQL(t, database, "CREATE SCHEMA auth")
	migrateOAuth2TestDatabase(t, database, 27)

	userID, requestID := seedOAuth2GrantTest(t, database)
	if _, err := database.ExecContext(
		t.Context(),
		`UPDATE auth.oauth2_auth_requests SET user_id = $1, done = true WHERE id = $2`,
		userID,
		requestID,
	); err != nil {
		t.Fatal(err)
	}

	executeAuthMigrationSQL(
		t,
		database,
		`INSERT INTO auth.oauth2_authorization_codes(code_hash, auth_request_id, expires_at)
        SELECT 'legacy-code', id, expires_at FROM auth.oauth2_auth_requests;
        INSERT INTO auth.oauth2_refresh_tokens(token_hash, auth_request_id, client_id, user_id, expires_at)
        SELECT 'legacy-token', id, client_id, user_id, now() + interval '1 hour' FROM auth.oauth2_auth_requests;`,
	)
	migrateOAuth2TestDatabase(t, database, 28)
	assertOAuth2TestCount(
		t,
		database,
		"SELECT count(*) FROM auth.oauth2_auth_requests WHERE grant_id IS NULL AND done",
		1,
	)
	assertOAuth2TestCount(
		t,
		database,
		"SELECT count(*) FROM auth.oauth2_refresh_tokens WHERE grant_id IS NULL",
		1,
	)
	assertOAuth2TestCount(t, database, "SELECT count(*) FROM auth.oauth2_authorization_codes", 1)
	assertOAuth2TestCount(t, database, "SELECT count(*) FROM auth.oauth2_grants", 0)
	executeAuthMigrationSQL(t, database, `INSERT INTO auth.oauth2_grants(id, client_id, user_id)
        SELECT gen_random_uuid(), client_id, user_id FROM auth.oauth2_auth_requests;
        UPDATE auth.oauth2_auth_requests SET grant_id = (SELECT id FROM auth.oauth2_grants);
        UPDATE auth.oauth2_refresh_tokens SET grant_id = (SELECT id FROM auth.oauth2_grants);
        CREATE TABLE public.grant_items(grant_id uuid REFERENCES auth.oauth2_grants(id) ON DELETE CASCADE);
        INSERT INTO public.grant_items SELECT id FROM auth.oauth2_grants;`)

	var originalGrant uuid.UUID
	if err := database.QueryRowContext(t.Context(), "SELECT id FROM auth.oauth2_grants").
		Scan(&originalGrant); err != nil {
		t.Fatal(err)
	}

	migrateOAuth2TestDatabase(t, database, 27)
	assertAuthMigrationState(t, database, 27)
	migrateOAuth2TestDatabase(t, database, 28)

	body, err := fs.ReadFile(postgresMigrations, "postgres/00028_oauth2_grants.up.sql")
	if err != nil {
		t.Fatal(err)
	}

	executeAuthMigrationSQL(t, database, string(body))
	assertOAuth2TestCount(t, database, `SELECT count(*) FROM auth.oauth2_grants g
        JOIN auth.oauth2_auth_requests ar ON ar.grant_id = g.id
        JOIN auth.oauth2_refresh_tokens rt ON rt.grant_id = g.id
        JOIN public.grant_items item ON item.grant_id = g.id`, 1)

	q := oauth2TestQueries(t, database)
	if _, err := q.GetOAuth2GrantByID(t.Context(), originalGrant); err != nil {
		t.Fatalf("original grant after rollback and repeated upgrade: %v", err)
	}
}

func testPendingOAuth2Grant(
	t *testing.T,
	db *sql.DB,
	q *authsql.Queries,
	userID uuid.UUID,
	code authsql.CompleteOAuth2LoginAndInsertCodeRow,
) {
	t.Helper()

	assertOAuth2TestCount(t, db, "SELECT count(*) FROM auth.oauth2_refresh_tokens", 0)

	cleanupOAuth2TestRecords(t, q)

	if _, err := q.GetOAuth2GrantByID(t.Context(), code.GrantID); err != nil {
		t.Fatalf("reading pending consent grant after cleanup: %v", err)
	}

	assertOAuth2TestCount(t, db, "SELECT count(*) FROM auth.oauth2_auth_requests", 1)
	assertOAuth2TestCount(t, db, "SELECT count(*) FROM auth.oauth2_authorization_codes", 1)

	token := exchangeOAuth2TestCode(t, q, userID, code.CodeHash)
	if token.GrantID != authsql.UUID(code.GrantID) {
		t.Fatalf("refresh grant = %v, want %v", token.GrantID, code.GrantID)
	}

	if err := q.DeleteOAuth2RefreshTokenByHashAndClientID(
		t.Context(),
		authsql.DeleteOAuth2RefreshTokenByHashAndClientIDParams{
			TokenHash: token.TokenHash,
			ClientID:  token.ClientID,
		},
	); err != nil {
		t.Fatalf("revoking exchanged refresh token: %v", err)
	}
}

func testActiveOAuth2Grant(
	t *testing.T,
	db *sql.DB,
	q *authsql.Queries,
	userID uuid.UUID,
	code authsql.CompleteOAuth2LoginAndInsertCodeRow,
) {
	t.Helper()

	token := exchangeOAuth2TestCode(t, q, userID, code.CodeHash)
	if token.GrantID != authsql.UUID(code.GrantID) {
		t.Fatalf("refresh grant = %v, want %v", token.GrantID, code.GrantID)
	}

	rotated, err := q.UpdateOAuth2RefreshToken(
		t.Context(),
		authsql.UpdateOAuth2RefreshTokenParams{
			TokenHash:   token.TokenHash,
			TokenHash_2: uuid.NewString(),
			ExpiresAt:   token.ExpiresAt,
		},
	)
	if err != nil || rotated.GrantID != token.GrantID {
		t.Fatalf("rotating refresh token: grant = %v, error = %v", rotated.GrantID, err)
	}

	executeAuthMigrationSQL(
		t,
		db,
		"UPDATE auth.oauth2_auth_requests SET expires_at = now() - interval '1 second'",
	)
	cleanupOAuth2TestRecords(t, q)

	grant, err := q.GetOAuth2GrantByID(t.Context(), code.GrantID)
	if err != nil || grant.ID != code.GrantID || grant.UserID != userID {
		t.Fatalf("reading active grant: %v, %v", grant, err)
	}

	assertOAuth2TestCount(
		t,
		db,
		"SELECT count(*) FROM auth.oauth2_refresh_tokens WHERE auth_request_id IS NULL AND grant_id IS NOT NULL",
		1,
	)
	executeAuthMigrationSQL(
		t,
		db,
		"UPDATE auth.oauth2_refresh_tokens SET expires_at = now() - interval '1 second'",
	)

	if _, err := q.GetOAuth2RefreshTokenByHash(
		t.Context(),
		rotated.TokenHash,
	); !errors.Is(
		err,
		pgx.ErrNoRows,
	) {
		t.Fatalf("expired refresh lookup error = %v", err)
	}

	cleanupOAuth2TestRecords(t, q)

	if _, err := q.GetOAuth2GrantByID(
		t.Context(),
		code.GrantID,
	); !errors.Is(
		err,
		pgx.ErrNoRows,
	) {
		t.Fatalf("orphan lookup error = %v", err)
	}
}

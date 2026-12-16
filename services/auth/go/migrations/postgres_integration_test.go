//nolint:testpackage // Exercises the package-private embedded migration bundle against PostgreSQL.
package migrations

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"path"
	"testing"
	"testing/fstest"
	"time"

	"github.com/golang-migrate/migrate/v4/source"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/lib/pq"
	"github.com/nhost/nhost/internal/lib/pgmigrate"
	authsql "github.com/nhost/nhost/services/auth/go/sql"
)

// pi-lens-ignore: go-hardcoded-secrets
const authMigrationTestEnvironmentPrefix = "AUTH_MIGRATION_TEST_"

func TestPostgresMigrationFiveRollsBack(t *testing.T) {
	t.Parallel()

	database := openAuthMigrationTestDatabase(t)
	executeAuthMigrationSQL(t, database, "CREATE SCHEMA auth")

	migrateAuthThrough(t, database, 5)
	assertLegacyAuthMigrationTableAbsent(t, database)
	assertAuthSchemaMigrationsComment(t, database, true)

	migrateAuthThrough(t, database, 4)
	assertAuthSchemaMigrationsComment(t, database, false)
}

func TestPostgresOAuth2RefreshTokenMetadata(t *testing.T) {
	t.Parallel()

	database := openAuthMigrationTestDatabase(t)
	executeAuthMigrationSQL(t, database, "CREATE SCHEMA auth")
	migrateAuthThrough(t, database, 27)

	var tokenID uuid.UUID
	if err := database.QueryRowContext(t.Context(), `
		WITH new_user AS (INSERT INTO auth.users (locale) VALUES ('en') RETURNING id),
		     client AS (INSERT INTO auth.oauth2_clients DEFAULT VALUES RETURNING client_id)
		INSERT INTO auth.oauth2_refresh_tokens (token_hash, client_id, user_id, expires_at)
		SELECT 'legacy-hash', client_id, id, now() + interval '1 day' FROM client CROSS JOIN new_user
		RETURNING id
	`).Scan(&tokenID); err != nil {
		t.Fatalf("creating legacy OAuth2 refresh token: %v", err)
	}

	upgrade := func() {
		t.Helper()
		migrateAuthThrough(t, database, 28)

		var isNull bool
		if err := database.QueryRowContext(t.Context(), `
			SELECT metadata IS NULL FROM auth.oauth2_refresh_tokens
			WHERE id = $1 AND token_hash = 'legacy-hash'
		`, tokenID).Scan(&isNull); err != nil {
			t.Fatalf("reading OAuth2 refresh token after upgrade: %v", err)
		}

		if !isNull {
			t.Fatal("expected SQL NULL metadata on the existing OAuth2 refresh token")
		}
	}

	upgrade()
	executeAuthMigrationSQL(t, database, `
		UPDATE auth.oauth2_refresh_tokens SET metadata = '{"session":{"ip":"192.0.2.1"}}'
	`)
	migrateAuthThrough(t, database, 27)

	var hasMetadata bool
	if err := database.QueryRowContext(t.Context(), `
		SELECT to_jsonb(rt) ? 'metadata' FROM auth.oauth2_refresh_tokens AS rt
		WHERE id = $1 AND token_hash = 'legacy-hash'
	`, tokenID).Scan(&hasMetadata); err != nil {
		t.Fatalf("reading OAuth2 refresh token after rollback: %v", err)
	}

	if hasMetadata {
		t.Fatal("OAuth2 refresh token still has a metadata column after rollback")
	}

	upgrade()
}

func TestPostgresOIDCIssuerBinding(t *testing.T) {
	t.Parallel()

	database := openAuthMigrationTestDatabase(t)
	executeAuthMigrationSQL(t, database, "CREATE SCHEMA auth")

	migrateAuthThrough(t, database, 29)
	migrateAuthThrough(t, database, 30)

	const issuer = "https://idp.example/application/o/test/"

	userID, identity := seedProviderIdentity(t, database, issuer)
	migrateAuthThrough(t, database, 31)

	var databaseName string
	if err := database.QueryRowContext(t.Context(), "SELECT current_database()").
		Scan(&databaseName); err != nil {
		t.Fatal(err)
	}

	dsn := authMigrationDSNWithDatabase(
		t,
		os.Getenv(authMigrationTestEnvironmentPrefix+"DSN"),
		databaseName,
	)

	conn, err := pgx.Connect(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := conn.Close(context.WithoutCancel(t.Context())); err != nil {
			t.Error(err)
		}
	})

	queries := authsql.New(conn)

	params := assertOIDCRegistration(t, database, queries, issuer)
	assertOIDCIdentityLookup(t, queries, userID, identity)
	assertOIDCIdentityWrites(t, queries, userID, identity)
	assertOIDCSignupWithSession(t, database, queries, identity)

	for _, version := range []uint{30, 29} {
		migrateAuthThrough(t, database, version)
		migrateAuthThrough(t, database, 31)
		assertOIDCIdentityLookup(t, queries, userID, identity)

		if err := queries.RegisterOIDCProviders(t.Context(), params); err != nil {
			t.Fatal(err)
		}
	}
}

func assertOIDCRegistration(
	t *testing.T, database *sql.DB, queries *authsql.Queries, issuer string,
) authsql.RegisterOIDCProvidersParams {
	t.Helper()

	params := authsql.RegisterOIDCProvidersParams{
		ProviderIds: []string{"oidc:test", "oidc:second"},
		Issuers:     []string{issuer, "https://second.example"},
	}
	for range 2 {
		if err := queries.RegisterOIDCProviders(t.Context(), params); err != nil {
			t.Fatal(err)
		}
	}

	var pgErr *pgconn.PgError
	if err := queries.RegisterOIDCProviders(t.Context(), authsql.RegisterOIDCProvidersParams{
		ProviderIds: []string{"oidc:new", "oidc:test"},
		Issuers:     []string{issuer, "https://another.example"},
	}); !errors.As(err, &pgErr) || pgErr.ConstraintName != "user_providers_oidc_issuer_fkey" {
		t.Fatalf("expected issuer change rejection, got %v", err)
	}

	var exists bool
	if err := database.QueryRowContext(t.Context(),
		"SELECT EXISTS(SELECT 1 FROM auth.providers WHERE id = 'oidc:new')",
	).Scan(&exists); err != nil || exists {
		t.Fatalf("registration must be atomic, got exists=%v err=%v", exists, err)
	}

	if err := queries.RegisterOIDCProviders(t.Context(), authsql.RegisterOIDCProvidersParams{
		ProviderIds: []string{"oidc:second"},
		Issuers:     []string{"https://replacement.example"},
	}); err != nil {
		t.Fatalf("an unused slug should accept an issuer change: %v", err)
	}

	return params
}

func seedProviderIdentity(
	t *testing.T, database *sql.DB, issuer string,
) (uuid.UUID, authsql.GetUserByOIDCIdentityParams) {
	t.Helper()

	userID := uuid.New()
	if _, err := database.ExecContext(t.Context(),
		"INSERT INTO auth.users (id, locale, default_role) VALUES ($1, 'en', 'user')", userID,
	); err != nil {
		t.Fatal(err)
	}

	oldSubject := sha256.Sum256([]byte(issuer + "\x00shared-subject"))

	identity := authsql.GetUserByOIDCIdentityParams{
		ProviderID: "oidc:test",
		Issuer:     authsql.Text(issuer),
		Subject:    hex.EncodeToString(oldSubject[:]),
	}
	if _, err := database.ExecContext(t.Context(),
		"INSERT INTO auth.providers (id, oidc_issuer) VALUES ($1, $2)", identity.ProviderID, issuer,
	); err != nil {
		t.Fatal(err)
	}

	if _, err := database.ExecContext(t.Context(),
		`INSERT INTO auth.user_providers (user_id, provider_id, provider_user_id, access_token)
		 VALUES ($1, $2, $3, 'unset')`,
		userID, identity.ProviderID, identity.Subject,
	); err != nil {
		t.Fatal(err)
	}

	return userID, identity
}

func assertOIDCIdentityLookup(
	t *testing.T,
	queries *authsql.Queries,
	userID uuid.UUID,
	identity authsql.GetUserByOIDCIdentityParams,
) {
	t.Helper()

	if user, err := queries.GetUserByOIDCIdentity(
		t.Context(),
		identity,
	); err != nil ||
		user.ID != userID {
		t.Fatalf("issuer-bound identity lookup failed: %v", err)
	}

	identity.Issuer = authsql.Text("https://another.example")
	if _, err := queries.GetUserByOIDCIdentity(
		t.Context(),
		identity,
	); !errors.Is(
		err,
		pgx.ErrNoRows,
	) {
		t.Fatalf("identity matched across issuers: %v", err)
	}

	if _, err := queries.InsertUserProviderByEmail(
		t.Context(),
		authsql.InsertUserProviderByEmailParams{
			UserID: userID, ProviderID: "google", ProviderUserID: "same-email-different-provider",
		},
	); !errors.Is(
		err,
		pgx.ErrNoRows,
	) {
		t.Fatalf("implicit provider linking was allowed: %v", err)
	}
}

func assertOIDCIdentityWrites(
	t *testing.T,
	queries *authsql.Queries,
	userID uuid.UUID,
	identity authsql.GetUserByOIDCIdentityParams,
) {
	t.Helper()

	for _, tt := range []struct {
		issuer     pgtype.Text
		constraint string
	}{
		{issuer: pgtype.Text{}, constraint: "user_providers_oidc_issuer_check"},
		{issuer: authsql.Text("https://another.example"), constraint: "user_providers_oidc_issuer_fkey"},
	} {
		_, err := queries.InsertUserProvider(t.Context(), authsql.InsertUserProviderParams{
			UserID:         userID,
			ProviderID:     identity.ProviderID,
			ProviderUserID: "invalid",
			Issuer:         tt.issuer,
		})

		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.ConstraintName != tt.constraint {
			t.Fatalf("expected issuer constraint %q, got %v", tt.constraint, err)
		}
	}

	provider, err := queries.InsertUserProvider(t.Context(), authsql.InsertUserProviderParams{
		UserID:         userID,
		ProviderID:     identity.ProviderID,
		ProviderUserID: "explicit",
		Issuer:         identity.Issuer,
	})
	if err != nil || provider.Issuer != identity.Issuer {
		t.Fatalf("explicit link did not persist the issuer: %v", err)
	}

	builtin, err := queries.InsertUserProvider(t.Context(), authsql.InsertUserProviderParams{
		UserID:         userID,
		ProviderID:     "google",
		ProviderUserID: "builtin-subject",
		Issuer:         pgtype.Text{},
	})
	if err != nil || builtin.Issuer.Valid {
		t.Fatalf("built-in identity did not retain a NULL issuer: %v", err)
	}
}

// Exercise the generated signup query: main's refresh-token metadata and the
// OIDC provider fields must bind to distinct parameters in the same statement.
func assertOIDCSignupWithSession(
	t *testing.T,
	database *sql.DB,
	queries *authsql.Queries,
	identity authsql.GetUserByOIDCIdentityParams,
) {
	t.Helper()

	const sessionMetadata = `{"client":"oidc-migration-test"}`

	expiry := authsql.TimestampTz(time.Now().Add(time.Hour))
	params := authsql.InsertUserWithUserProviderAndRefreshTokenParams{
		ID:                    uuid.New(),
		Locale:                "en",
		DefaultRole:           "user",
		Roles:                 []string{"user"},
		TicketExpiresAt:       expiry,
		RefreshTokenExpiresAt: expiry,
		RefreshTokenMetadata:  []byte(sessionMetadata),
		ProviderID:            identity.ProviderID,
		Issuer:                identity.Issuer,
		ProviderUserID:        "signup-subject",
	}

	row, err := queries.InsertUserWithUserProviderAndRefreshToken(t.Context(), params)
	if err != nil {
		t.Fatalf("creating issuer-bound signup with session: %v", err)
	}

	var matches bool

	err = database.QueryRowContext(t.Context(), `
		SELECT EXISTS (
			SELECT FROM auth.refresh_tokens AS token
			JOIN auth.user_providers AS identity USING (user_id)
			JOIN auth.user_roles AS role USING (user_id)
			WHERE token.id = $1 AND token.user_id = $2 AND token.metadata = $3::jsonb
			  AND identity.provider_id = $4 AND identity.provider_user_id = $5
			  AND identity.issuer = $6 AND role.role = 'user'
		)`, row.RefreshTokenID, params.ID, sessionMetadata, params.ProviderID, params.ProviderUserID,
		params.Issuer.String).Scan(&matches)
	if err != nil || !matches {
		t.Fatalf(
			"signup did not persist token metadata, identity and role together: match=%t err=%v",
			matches,
			err,
		)
	}
}

func openAuthMigrationTestDatabase(t *testing.T) *sql.DB {
	t.Helper()

	dsnEnvironment := authMigrationTestEnvironmentPrefix + "DSN"
	requiredEnvironment := authMigrationTestEnvironmentPrefix + "DATABASE_REQUIRED"

	adminDSN := os.Getenv(dsnEnvironment)
	if adminDSN == "" {
		if os.Getenv(requiredEnvironment) == "1" {
			t.Fatalf("%s must identify a PostgreSQL test database", dsnEnvironment)
		}

		t.Skipf("%s is not set", dsnEnvironment)
	}

	adminDatabase, err := sql.Open("postgres", adminDSN)
	if err != nil {
		t.Fatalf("opening PostgreSQL integration server: %v", err)
	}

	t.Cleanup(func() {
		if err := adminDatabase.Close(); err != nil {
			t.Errorf("closing PostgreSQL integration server: %v", err)
		}
	})

	if err := adminDatabase.PingContext(t.Context()); err != nil {
		t.Fatalf("connecting to PostgreSQL integration server: %v", err)
	}

	databaseName := randomAuthMigrationTestDatabaseName(t)
	quotedDatabase := pq.QuoteIdentifier(databaseName)

	result, err := adminDatabase.ExecContext(
		t.Context(),
		"CREATE DATABASE "+quotedDatabase,
	)
	if err != nil {
		t.Fatalf("creating PostgreSQL integration database %q: %v", databaseName, err)
	}

	if result == nil {
		t.Fatalf("creating PostgreSQL integration database %q returned no result", databaseName)
	}

	testDSN := authMigrationDSNWithDatabase(t, adminDSN, databaseName)

	database, err := sql.Open("postgres", testDSN)
	if err != nil {
		t.Fatalf("opening PostgreSQL integration database %q: %v", databaseName, err)
	}

	database.SetMaxOpenConns(4)

	if err := database.PingContext(t.Context()); err != nil {
		if closeErr := database.Close(); closeErr != nil {
			t.Errorf("closing unreachable PostgreSQL integration database: %v", closeErr)
		}

		t.Fatalf("connecting to PostgreSQL integration database %q: %v", databaseName, err)
	}

	cleanupContext := context.WithoutCancel(t.Context())
	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Errorf("closing PostgreSQL integration database: %v", err)
		}

		result, err := adminDatabase.ExecContext(
			cleanupContext,
			"DROP DATABASE IF EXISTS "+quotedDatabase+" WITH (FORCE)",
		)
		if err != nil {
			t.Errorf("dropping PostgreSQL integration database %q: %v", databaseName, err)
		} else if result == nil {
			t.Errorf("dropping PostgreSQL integration database %q returned no result", databaseName)
		}
	})

	return database
}

func randomAuthMigrationTestDatabaseName(t *testing.T) string {
	t.Helper()

	suffix, err := uuid.NewRandom()
	if err != nil {
		t.Fatalf("generating random PostgreSQL integration database name: %v", err)
	}

	return "auth_migration_test_" + hex.EncodeToString(suffix[:])
}

func authMigrationDSNWithDatabase(t *testing.T, dsn, database string) string {
	t.Helper()

	parsed, err := url.Parse(dsn)
	if err != nil {
		t.Fatalf("parsing PostgreSQL integration DSN: %v", err)
	}

	if parsed.Scheme != "postgres" && parsed.Scheme != "postgresql" {
		t.Fatalf("PostgreSQL integration DSN must be a URL, got scheme %q", parsed.Scheme)
	}

	parsed.Path = "/" + database
	parsed.RawPath = ""

	return parsed.String()
}

func authMigrationBundleThrough(t *testing.T, maximum uint) fstest.MapFS {
	t.Helper()

	entries, err := fs.ReadDir(postgresMigrations, postgresMigrationPath)
	if err != nil {
		t.Fatalf("reading embedded Auth migration directory: %v", err)
	}

	bundle := make(fstest.MapFS)
	for _, entry := range entries {
		parsed, parseErr := source.Parse(entry.Name())
		if parseErr != nil {
			t.Fatalf("parsing Auth migration %q: %v", entry.Name(), parseErr)
		}

		if parsed.Version > maximum {
			continue
		}

		migrationPath := path.Join(postgresMigrationPath, entry.Name())

		body, readErr := fs.ReadFile(postgresMigrations, migrationPath)
		if readErr != nil {
			t.Fatalf("reading embedded Auth migration %q: %v", migrationPath, readErr)
		}

		bundle[migrationPath] = &fstest.MapFile{Data: body}
	}

	return bundle
}

func executeAuthMigrationSQL(t *testing.T, database *sql.DB, statement string) {
	t.Helper()

	result, err := database.ExecContext(t.Context(), statement)
	if err != nil {
		t.Fatalf("executing Auth integration SQL: %v", err)
	}

	if result == nil {
		t.Fatal("executing Auth integration SQL returned no result")
	}
}

func migrateAuthThrough(t *testing.T, database *sql.DB, wantVersion uint) {
	t.Helper()

	if err := pgmigrate.Migrate(
		t.Context(),
		slog.New(slog.DiscardHandler),
		database,
		authMigrationBundleThrough(t, wantVersion),
		postgresMigrationPath,
		schemaName,
	); err != nil {
		t.Fatalf("pgmigrate.Migrate(through version %d) error = %v", wantVersion, err)
	}

	var (
		version uint
		dirty   bool
	)
	if err := database.QueryRowContext(
		t.Context(),
		"SELECT version, dirty FROM auth.schema_migrations",
	).Scan(&version, &dirty); err != nil {
		t.Fatalf("reading Auth migration state: %v", err)
	}

	if version != wantVersion || dirty {
		t.Fatalf("Auth migration state = (%d, %t), want (%d, false)", version, dirty, wantVersion)
	}
}

func assertLegacyAuthMigrationTableAbsent(t *testing.T, database *sql.DB) {
	t.Helper()

	var exists bool
	if err := database.QueryRowContext(
		t.Context(),
		"SELECT to_regclass('auth.migrations') IS NOT NULL",
	).Scan(&exists); err != nil {
		t.Fatalf("checking for legacy Auth migration table: %v", err)
	}

	if exists {
		t.Fatal("legacy auth.migrations table unexpectedly exists")
	}
}

func assertAuthSchemaMigrationsComment(t *testing.T, database *sql.DB, wantComment bool) {
	t.Helper()

	var comment sql.NullString
	if err := database.QueryRowContext(
		t.Context(),
		"SELECT obj_description('auth.schema_migrations'::regclass, 'pg_class')",
	).Scan(&comment); err != nil {
		t.Fatalf("reading auth.schema_migrations comment: %v", err)
	}

	if comment.Valid != wantComment {
		t.Fatalf("auth.schema_migrations comment present = %t, want %t", comment.Valid, wantComment)
	}
}

func TestPostgresMigrationUserThrottlesRollsBack(t *testing.T) {
	t.Parallel()

	database := openAuthMigrationTestDatabase(t)

	executeAuthMigrationSQL(t, database, "CREATE SCHEMA auth")

	for step, version := range []uint{28, 29, 28, 29} {
		migrateAuthThrough(t, database, version)
		assertUserThrottlesTable(t, database, version == 29)

		// Rolling back must also work with a throttle recorded.
		if step == 1 {
			executeAuthMigrationSQL(
				t,
				database,
				`INSERT INTO auth.users (id, locale) VALUES ('00000000-0000-0000-0000-000000000001', 'en')`,
			)
			executeAuthMigrationSQL(
				t,
				database,
				`INSERT INTO auth.user_throttles (user_id, key, resets_at)
				VALUES ('00000000-0000-0000-0000-000000000001', 'totp', now())`,
			)
		}
	}
}

func assertUserThrottlesTable(t *testing.T, database *sql.DB, want bool) {
	t.Helper()

	var exists bool
	if err := database.QueryRowContext(
		t.Context(),
		`SELECT to_regclass('auth.user_throttles') IS NOT NULL`,
	).Scan(&exists); err != nil {
		t.Fatal(err)
	}

	if exists != want {
		t.Fatalf("auth.user_throttles exists = %t, want %t", exists, want)
	}
}

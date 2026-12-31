package server_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/nhost/nhost/internal/lib/serve"
	"github.com/nhost/nhost/services/auth/go/server"
)

const waitLimit = 10 * time.Second

// serveRoutes mounts Auth at its configured base path and requires a clean stop.
func serveRoutes(t *testing.T, cfg server.Config) string {
	t.Helper()

	def := server.Definition(cfg)
	def.Patterns = []string{cfg.BasePath + "/"}
	logs := boundAddress{Handler: slog.DiscardHandler, addr: make(chan string, 1)}
	opts := serve.Options{Logger: slog.New(logs), ShutdownTimeout: time.Second}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})

	var runErr error
	go func() {
		defer close(done)

		runErr = serve.Run(ctx, &http.Server{Addr: "127.0.0.1:0"}, opts, def)
	}()

	t.Cleanup(func() {
		cancel()

		select {
		case <-done:
			checkError(t, runErr)
		case <-time.After(waitLimit):
			t.Fatal("Auth did not shut down")
		}
	})

	select {
	case addr := <-logs.addr:
		return "http://" + addr
	case <-done:
		t.Fatalf("Auth exited before listening: %v", runErr)
	case <-time.After(waitLimit):
		t.Fatal("Auth did not start listening")
	}

	return ""
}

func testDatabase(t *testing.T) string {
	t.Helper()

	dsn := os.Getenv("AUTH_MIGRATION_TEST_DSN")
	if dsn == "" {
		if os.Getenv("AUTH_MIGRATION_TEST_DATABASE_REQUIRED") == "1" {
			t.Fatal("AUTH_MIGRATION_TEST_DSN is required")
		}

		t.Skip("AUTH_MIGRATION_TEST_DSN is not set")
	}

	admin, err := pgx.Connect(t.Context(), dsn)
	checkError(t, err)
	t.Cleanup(func() {
		if err := admin.Close(context.WithoutCancel(t.Context())); err != nil {
			t.Errorf("closing PostgreSQL admin connection: %v", err)
		}
	})

	dbName := "auth_runner_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	quoted := pgx.Identifier{dbName}.Sanitize()
	_, err = admin.Exec(t.Context(), "CREATE DATABASE "+quoted)
	checkError(t, err)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), waitLimit)
		defer cancel()

		if _, err := admin.Exec(ctx, "DROP DATABASE "+quoted+" WITH (FORCE)"); err != nil {
			t.Errorf("dropping PostgreSQL test database: %v", err)
		}
	})

	database, err := url.Parse(dsn)
	checkError(t, err)

	database.Path = "/" + dbName
	database.RawPath = ""

	testDSN := database.String()
	conn, err := pgx.Connect(t.Context(), testDSN)

	checkError(t, err)
	defer func() { checkError(t, conn.Close(context.WithoutCancel(t.Context()))) }()

	// pgmigrate creates its tracking table before the first migration runs.
	_, err = conn.Exec(t.Context(), "CREATE SCHEMA auth")
	checkError(t, err)

	return testDSN
}

func testConfig(t *testing.T, prefix string) server.Config {
	t.Helper()

	dsn := testDatabase(t)
	hasura := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/metadata" {
			t.Errorf("Hasura request = %s %s; want POST /v1/metadata", r.Method, r.URL.Path)
		}

		if _, err := io.WriteString(w, "{}"); err != nil {
			t.Errorf("writing Hasura response: %v", err)
		}
	}))
	t.Cleanup(hasura.Close)

	cfg := server.Config{}
	cfg.Version = "runner-fixture"
	cfg.APIPrefix = prefix
	cfg.EncryptionKey = strings.Repeat("ab", 32)
	cfg.Postgres.URL = dsn
	cfg.Hasura.GraphQLURL = hasura.URL + "/v1/graphql"
	cfg.Hasura.JWTSecret = fmt.Sprintf(`{"type":"HS256","key":%q}`, strings.Repeat("fixture-", 4))
	cfg.ServerURL = "http://auth.example.test"
	cfg.ClientURL = "http://client.example.test"
	cfg.Users.DefaultRole = "user"
	cfg.Users.DefaultAllowedRoles = []string{cfg.Users.DefaultRole}
	cfg.Users.DefaultLocale = "en"
	cfg.Users.AllowedLocales = []string{"en"}
	cfg.SMTP.AuthMethod = "PLAIN"
	cfg.SMTP.TemplatesPath = "../../email-templates"
	cfg.TOTP.Issuer = "auth"

	return cfg
}

func checkError(t *testing.T, err error) {
	t.Helper()

	if err != nil {
		t.Fatal(err)
	}
}

// boundAddress observes the listener address without probing a known port.
type boundAddress struct {
	slog.Handler

	addr chan string
}

func (boundAddress) Enabled(context.Context, slog.Level) bool { return true }

func (h boundAddress) Handle(ctx context.Context, record slog.Record) error {
	if record.Message == "starting server" {
		record.Attrs(func(attr slog.Attr) bool {
			if attr.Key == "address" {
				h.addr <- attr.Value.String()

				return false
			}

			return true
		})
	}

	return h.Handler.Handle(ctx, record) //nolint:wrapcheck // Delegates to the discard handler.
}

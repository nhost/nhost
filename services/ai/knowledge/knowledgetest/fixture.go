//go:build integration

// Package knowledgetest provides a disposable PostgreSQL source on the ai-dev Hasura.
package knowledgetest

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/nhost/nhost/services/ai/hasura"
	"go.yaml.in/yaml/v3"
)

const (
	// GraphQLURL is always local; never send fixture credentials to an ambient endpoint.
	GraphQLURL     = "http://127.0.0.1:8080/v1/graphql"
	fixtureTimeout = 15 * time.Second
	jwtLifetime    = 5 * time.Minute
)

// Fixture owns a per-test database, source and role namespace.
type Fixture struct {
	DB     *sql.DB
	Source string
	admin  *hasura.Client
	secret string
	key    string
}

// New serializes metadata-changing tests across Go test binaries. Keep the
// dedicated session (and lock) until the source and database have been removed.
func New(t *testing.T) *Fixture {
	t.Helper()

	env := composeEnvironment(t)

	dsn, err := url.Parse(env["HASURA_GRAPHQL_DATABASE_URL"])
	if err != nil || dsn.Host != "postgres:5432" || dsn.Path != "/local" {
		t.Fatal("expected the ai-dev Docker database")
	}

	secret := env["HASURA_GRAPHQL_ADMIN_SECRET"]

	var signing struct {
		Key string `json:"key"`
	}
	if json.Unmarshal([]byte(env["HASURA_GRAPHQL_JWT_SECRET"]), &signing) != nil ||
		signing.Key == "" ||
		secret == "" {
		t.Fatal("missing ai-dev credentials")
	}

	host := *dsn
	host.Host = "127.0.0.1:5432"
	host.RawQuery = "sslmode=disable"
	name := "ai_knowledge_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	createDatabase(t, host.String(), name)

	host.Path = "/" + name
	dsn.Path = host.Path
	client := &http.Client{ //nolint:exhaustruct // Local test endpoint only.
		Timeout:       fixtureTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	f := &Fixture{
		Source: name,
		DB:     openDatabase(t, host.String()),
		admin:  hasura.NewClient(client, GraphQLURL, nil, hasura.WithAdminSecret(secret)),
		secret: secret,
		key:    signing.Key,
	}
	t.Cleanup(func() {
		f.Metadata(t, "pg_drop_source", map[string]any{"name": name, "cascade": true})
	})
	f.Metadata(t, "pg_add_source", map[string]any{
		"name": name,
		"configuration": map[string]any{
			"connection_info": map[string]any{"database_url": dsn.String()},
		},
	})

	return f
}

// Read the checked-in fixture, without Compose interpolation or environment overrides.
func composeEnvironment(t *testing.T) map[string]string {
	t.Helper()

	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("locating ai-dev fixture")
	}

	data, err := os.ReadFile(
		filepath.Join(filepath.Dir(file), "../../build/dev/docker/docker-compose.yaml"),
	)
	if err != nil {
		t.Fatalf("reading ai-dev fixture: %v", err)
	}

	var compose struct {
		Services map[string]struct {
			Environment map[string]string `yaml:"environment"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal(data, &compose); err != nil {
		t.Fatal("parsing ai-dev compose fixture")
	}

	return compose.Services["graphql"].Environment
}

func openDatabase(t *testing.T, dsn string) *sql.DB {
	t.Helper()

	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal("opening ai-dev database")
	}

	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("closing ai-dev database: %v", err)
		}
	})

	return db
}

func createDatabase(t *testing.T, dsn, name string) {
	t.Helper()

	conn, err := openDatabase(t, dsn).Conn(t.Context())
	if err != nil {
		if os.Getenv("AI_KNOWLEDGE_TEST_REQUIRED") == "" {
			t.Skip("ai-dev PostgreSQL unavailable; run make dev-env-up-short")
		}

		t.Fatal("connecting to required ai-dev PostgreSQL")
	}

	t.Cleanup(func() {
		if err := conn.Close(); err != nil {
			t.Errorf("closing metadata lock session: %v", err)
		}
	})

	if _, err := conn.ExecContext(
		t.Context(),
		`SELECT pg_advisory_lock(hashtext('ai-knowledge-hasura-metadata'))`,
	); err != nil {
		t.Fatalf("locking Hasura metadata: %v", err)
	}

	quoted := pq.QuoteIdentifier(name)
	if _, err := conn.ExecContext(t.Context(), "CREATE DATABASE "+quoted); err != nil {
		t.Fatalf("creating disposable database: %v", err)
	}

	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), fixtureTimeout)
		defer cancel()

		if _, err := conn.ExecContext(ctx, "DROP DATABASE "+quoted+" WITH (FORCE)"); err != nil {
			t.Errorf("dropping disposable database: %v", err)
		}
	})
}

// Metadata applies an operation to the local Hasura without printing any request or response body.
func (f *Fixture) Metadata(t *testing.T, operation string, args map[string]any) {
	t.Helper()

	var result any

	err := f.admin.QueryMetadata(context.WithoutCancel(t.Context()), map[string]any{
		"type": operation, "args": args,
	}, &result)
	if err != nil {
		if e, ok := errors.AsType[*hasura.MetadataRequestError](err); ok {
			t.Fatalf("%s: %s (%s)", operation, e.Body.Code, e.Body.Path)
		}

		t.Fatalf("%s: ai-dev metadata request failed (%T)", operation, err)
	}
}

// JWT signs a short-lived Hasura caller with the supplied default and additional roles.
func (f *Fixture) JWT(t *testing.T, userID, role string, otherRoles ...string) http.Header {
	t.Helper()

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": userID,
		"exp": time.Now().Add(jwtLifetime).Unix(),
		"https://hasura.io/jwt/claims": map[string]any{
			"x-hasura-user-id":       userID,
			"x-hasura-default-role":  role,
			"x-hasura-allowed-roles": append([]string{role}, otherRoles...),
		},
	})

	value, err := token.SignedString([]byte(f.key))
	if err != nil {
		t.Fatal("signing ai-dev JWT")
	}

	return http.Header{"Authorization": {"Bearer " + value}}
}

// AdminHeaders returns a new header map suitable for impersonating a role.
func (f *Fixture) AdminHeaders() http.Header {
	return http.Header{"X-Hasura-Admin-Secret": {f.secret}}
}

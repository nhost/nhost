package server_test

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	_ "github.com/mattn/go-sqlite3"
	"github.com/nhost/nhost/services/constellation/server"
)

func TestDefinitionFileSQLiteGraphQLAfterWorkerStops(t *testing.T) {
	t.Parallel()

	const adminSecret = "test-admin-secret"

	definition := server.Definition(server.Config{
		MetadataPath: sqliteMetadata(t), AdminSecret: adminSecret,
		JWTSecret:                    `{"type":"HS256","key":"test-jwt-secret-32-bytes-long-1234"}`,
		GraphQLRequestBodyLimitBytes: 1024,
		SubscriptionPollInterval:     time.Second,
	})

	service, err := definition.Build(t.Context(), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	done := make(chan error, 1)
	go func() { done <- service.Background(ctx) }()

	cancel()

	select {
	case err := <-done:
		t.Cleanup(func() {
			if err := service.Close(t.Context()); err != nil {
				t.Errorf("Close: %v", err)
			}
		})

		if err != nil {
			t.Fatalf("Background: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Background did not stop after cancellation")
	}

	// The background worker exiting must not close resources owned by the
	// service. The current snapshot must still serve requests until Close.
	req := httptest.NewRequest(
		http.MethodPost,
		"/v1/graphql",
		strings.NewReader(`{"query":"{ items { id name } }"}`),
	)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Hasura-Admin-Secret", adminSecret)

	rec := httptest.NewRecorder()
	service.Handler.ServeHTTP(rec, req)

	want := `{"data":{"items":[{"id":1,"name":"Alice"}]}}`
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != want {
		t.Fatalf("GraphQL response = %d %s; want 200 %s", rec.Code, rec.Body.String(), want)
	}
}

func TestDefinitionLimitsWebSocketMessages(t *testing.T) {
	t.Parallel()

	const connectionInit = `{"type":"connection_init"}`

	for _, basePath := range []string{"", "/graphql"} {
		listener := webSocketLimitListener(t, basePath, int64(len(connectionInit)))

		for _, endpoint := range []string{basePath + "/v1/graphql", basePath + "/v1"} {
			t.Run(endpoint, func(t *testing.T) {
				t.Parallel()

				assertWebSocketLimit(t, listener+endpoint, connectionInit)
			})
		}
	}
}

func webSocketLimitListener(t *testing.T, basePath string, limit int64) string {
	t.Helper()

	service, err := server.Definition(server.Config{
		BasePath:     basePath,
		MetadataPath: sqliteMetadata(t), AdminSecret: "test-admin-secret",
		JWTSecret:                    `{"type":"HS256","key":"test-jwt-secret-32-bytes-long-1234"}`,
		GraphQLRequestBodyLimitBytes: limit,
		SubscriptionPollInterval:     time.Second,
	}).Build(t.Context(), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	t.Cleanup(func() {
		if err := service.Close(context.Background()); err != nil {
			t.Errorf("Close: %v", err)
		}
	})

	listener := httptest.NewServer(service.Handler)
	t.Cleanup(listener.Close)

	return "ws" + strings.TrimPrefix(listener.URL, "http")
}

func assertWebSocketLimit(t *testing.T, url, connectionInit string) {
	t.Helper()

	dialer := websocket.Dialer{Subprotocols: []string{"graphql-transport-ws"}}

	client, resp, err := dialer.Dial(url, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer client.Close()

	resp.Body.Close()

	if err := client.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}

	// The first message is exactly at the limit, the second one byte over.
	for _, message := range []string{connectionInit, connectionInit + " "} {
		if err := client.WriteMessage(websocket.TextMessage, []byte(message)); err != nil {
			t.Fatalf("write: %v", err)
		}
	}

	if _, data, err := client.ReadMessage(); err != nil ||
		!strings.Contains(string(data), `"connection_ack"`) {
		t.Fatalf("message at the limit: got %s, %v; want connection_ack", data, err)
	}

	if _, _, err := client.ReadMessage(); !websocket.IsCloseError(
		err, websocket.CloseMessageTooBig,
	) {
		t.Fatalf("message over the limit: %v; want close code 1009", err)
	}
}

func sqliteMetadata(t *testing.T) string {
	t.Helper()

	dir := t.TempDir()
	dbPath := filepath.Join(dir, "test.db")
	seedSQLite(t, dbPath)

	return fileMetadata(t, dir, "sqlite", dbPath, "")
}

func fileMetadata(t *testing.T, dir, kind, databaseURL, schema string) string {
	t.Helper()

	metadataPath := filepath.Join(dir, "metadata.toml")
	if err := os.WriteFile(metadataPath, fmt.Appendf(nil, `
[[databases]]
name = "default"
kind = %q
[databases.configuration.connection_info]
database_url = %q
[[databases.tables]]
[databases.tables.table]
name = "items"
schema = %q
`, kind, databaseURL, schema), 0o600); err != nil {
		t.Fatal(err)
	}

	return metadataPath
}

func seedSQLite(t *testing.T, path string) {
	t.Helper()

	db, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()

	if _, err := db.ExecContext(t.Context(), `
CREATE TABLE items (id INTEGER PRIMARY KEY, name TEXT NOT NULL);
INSERT INTO items (id, name) VALUES (1, 'Alice');`); err != nil {
		t.Fatal(err)
	}
}

package controller_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/gorilla/websocket"
	"github.com/nhost/nhost/services/constellation/controller"
)

func testScalarSubscriptions(t *testing.T, router http.Handler) {
	t.Helper()

	done := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(done)

		router.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)

	dialer := websocket.Dialer{Subprotocols: []string{"graphql-transport-ws"}}

	conn, resp, err := dialer.DialContext(
		t.Context(),
		"ws"+strings.TrimPrefix(srv.URL, "http")+"/graphql",
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}

	if err := resp.Body.Close(); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := conn.Close(); err != nil {
			t.Error(err)
		}
		// A hijacked connection outlives httptest.Server.Close. Wait for the
		// subscriptions to stop before the shared controller shuts down.
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("WebSocket handler did not exit")
		}
	})

	if err := conn.SetReadDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}

	headers := map[string]string{"X-Hasura-Admin-Secret": testAdminSecret}
	if err := conn.WriteJSON(
		map[string]any{"type": "connection_init", "payload": map[string]any{"headers": headers}},
	); err != nil {
		t.Fatal(err)
	}

	var ack map[string]any
	if err := conn.ReadJSON(&ack); err != nil || ack["type"] != "connection_ack" {
		t.Fatalf("connection ack: %v, %v", ack, err)
	}

	tests := []struct {
		name, query string
		variables   map[string]any
	}{
		{"inline", `subscription{echo_labels(args:{v:["inline"]}){label}}`, nil},
		{
			"variable",
			`subscription($v:_text!){echo_labels(args:{v:$v}){label}}`,
			map[string]any{"v": []string{"variable"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			payload := controller.GraphQLRequest{Query: tt.query, Variables: tt.variables}
			if err := conn.WriteJSON(
				map[string]any{"id": tt.name, "type": "subscribe", "payload": payload},
			); err != nil {
				t.Fatal(err)
			}

			var msg map[string]any
			if err := conn.ReadJSON(&msg); err != nil {
				t.Fatal(err)
			}

			want := map[string]any{
				"id": tt.name, "type": "next",
				"payload": map[string]any{"data": map[string]any{
					"echo_labels": []any{map[string]any{"label": tt.name}},
				}},
			}
			if diff := cmp.Diff(want, msg); diff != "" {
				t.Errorf("subscription (-want +got):\n%s", diff)
			}

			if err := conn.WriteJSON(
				map[string]string{"id": tt.name, "type": "complete"},
			); err != nil {
				t.Fatal(err)
			}
		})
	}
}

//go:build integration

package integration_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
)

type object map[string]any

func (s *stack) permissions(t *testing.T) {
	t.Helper()

	owner := object{"uploaded_by_user_id": object{"_eq": "X-Hasura-User-Id"}}

	operations := make([]object, 0, 4)
	for _, op := range []struct {
		table, action string
		permission    object
	}{
		{"files", "insert", object{
			"columns": "*", "check": owner,
			"set": object{"uploaded_by_user_id": "X-Hasura-User-Id"},
		}},
		{"files", "select", object{"columns": "*", "filter": owner}},
		{"files", "update", object{"columns": "*", "filter": owner, "check": owner}},
		{"buckets", "select", object{"columns": "*", "filter": object{}}},
	} {
		operations = append(
			operations,
			object{"type": "pg_create_" + op.action + "_permission", "args": object{
				"source":     "default",
				"role":       "user",
				"table":      object{"schema": "storage", "name": op.table},
				"permission": op.permission,
			}},
		)
	}

	req := s.direct.post(t, "/graphql/v1/metadata", object{"type": "bulk", "args": operations})
	req.Header.Set("X-Hasura-Admin-Secret", s.admin)
	send(t, req, "", 200)
}

type (
	file struct {
		ID    string `json:"id"`
		Owner string `json:"uploadedByUserId"`
	}
	result struct {
		Data struct {
			Files []file `json:"files"`
		} `json:"data"`
		Errors []object `json:"errors"`
	}
)

func (e endpoint) query(t *testing.T, path string, user session) result {
	t.Helper()

	trace := secret()[:32]
	req := e.post(t, path, object{"query": "{ files { id uploadedByUserId } }"})
	req.Header.Set("X-B3-TraceId", trace)
	res := send(t, req, user.AccessToken, 200)
	assert.Equal(t, trace, res.header.Get("X-B3-TraceId"))

	return decode[result](t, res)
}

func (e endpoint) waitForPermissions(t *testing.T, user session) {
	t.Helper()
	// Constellation reloads the permission schema asynchronously after the metadata write.
	deadline := time.NewTimer(30 * time.Second)
	defer deadline.Stop()

	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()

	for e.query(t, "/graphql/v1", user).Data.Files == nil {
		select {
		case <-deadline.C:
			t.Fatal("storage permissions not ready")
		case <-ticker.C:
		}
	}
}

func (s *stack) graphql(t *testing.T, owner, other session) {
	t.Helper()

	for _, user := range []session{owner, other} {
		s.direct.upload(t, user, fixture(t), "jpeg")
	}

	for _, path := range []string{"/graphql/v1", "/graphql/v1/graphql"} {
		t.Run(strings.TrimPrefix(path, "/graphql/"), func(t *testing.T) {
			for _, user := range []session{owner, other} {
				res := s.direct.query(t, path, user)
				assert.Empty(t, res.Errors)
				assert.NotEmpty(t, res.Data.Files)

				for _, row := range res.Data.Files {
					assert.Equal(t, user.User.ID, row.Owner)
				}
			}
		})
	}
}

type frame struct {
	Type    string `json:"type"`
	ID      string `json:"id"`
	Payload result `json:"payload"`
}

func readFrame(t *testing.T, conn *websocket.Conn, want string) frame {
	t.Helper()

	for {
		var msg frame
		check(t, conn.ReadJSON(&msg))

		if msg.Type == "ping" {
			check(t, conn.WriteJSON(object{"type": "pong"}))
			continue
		}

		if msg.Type != want {
			t.Fatalf("received %q websocket frame, want %q", msg.Type, want)
		}

		return msg
	}
}

func (e endpoint) subscription(t *testing.T) {
	t.Helper()

	user := e.account(t)
	conn := e.subscribe(t, user)
	id := e.upload(t, user, fixture(t), "jpeg")
	assertDelivery(t, conn, user, id)
	check(t, conn.WriteJSON(object{"type": "complete", "id": t.Name()}))
}

func (e endpoint) subscribe(t *testing.T, user session) *websocket.Conn {
	t.Helper()

	// Constellation keys subscription state by the raw operation ID across connections,
	// so connections must not reuse IDs: https://github.com/nhost/nhost/issues/5169.
	operationID := t.Name()
	target, host := e.route("/graphql/v1/graphql")

	headers := http.Header{}
	if host != "" {
		headers.Set("Host", host)
	}

	const protocol = "graphql-transport-ws"

	dialer := websocket.Dialer{Subprotocols: []string{protocol}, HandshakeTimeout: 10 * time.Second}

	conn, resp, err := dialer.DialContext(
		t.Context(),
		"ws"+strings.TrimPrefix(target, "http"),
		headers,
	)
	if resp != nil {
		check(t, resp.Body.Close())
	}

	check(t, err)
	t.Cleanup(func() { check(t, conn.Close()) })

	assert.Equal(t, protocol, conn.Subprotocol())

	deadline := time.Now().Add(45 * time.Second)
	check(t, conn.SetReadDeadline(deadline))
	check(t, conn.SetWriteDeadline(deadline))
	check(
		t,
		conn.WriteJSON(
			object{
				"type":    "connection_init",
				"payload": object{"headers": object{"Authorization": "Bearer " + user.AccessToken}},
			},
		),
	)

	readFrame(t, conn, "connection_ack")
	check(
		t,
		conn.WriteJSON(
			object{
				"id":      operationID,
				"type":    "subscribe",
				"payload": object{"query": "subscription { files { id uploadedByUserId } }"},
			},
		),
	)

	assertDelivery(t, conn, user, "")

	return conn
}

func assertDelivery(t *testing.T, conn *websocket.Conn, user session, id string) {
	t.Helper()
	frame := readFrame(t, conn, "next")
	assert.Equal(t, t.Name(), frame.ID)
	assert.Empty(t, frame.Payload.Errors)

	want := []file{}
	if id != "" {
		want = append(want, file{id, user.User.ID})
	}

	assert.Equal(t, want, frame.Payload.Data.Files)
}

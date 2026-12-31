//go:build integration

package integration_test

import (
	"bufio"
	"bytes"
	"encoding/json/v2"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
)

type logEvent struct {
	Message string `json:"msg"`
	Service string `json:"service"`
	Error   string `json:"error"`
}

func (s *stack) events(t *testing.T, id string) []logEvent {
	t.Helper()
	stdout, _ := s.logs(t, id)

	var events []logEvent
	for line := range bytes.Lines(stdout) {
		var event logEvent
		if err := json.Unmarshal(line, &event); err != nil || event.Message == "" {
			t.Fatalf("invalid JSON log on stdout line %d", len(events)+1)
		}

		events = append(events, event)
	}

	if !assert.NotEmpty(t, events) {
		t.FailNow()
	}

	return events
}

func (s *stack) exit(t *testing.T, id string, want int) time.Time {
	t.Helper()
	s.docker(t, nil, "wait", id)

	state := strings.Fields(
		s.docker(t, nil, "inspect", "--format", "{{.State.ExitCode}} {{.State.FinishedAt}}", id),
	)
	if !assert.Len(t, state, 2) {
		t.FailNow()
	}

	if !assert.Equal(t, strconv.Itoa(want), state[0]) {
		t.FailNow()
	}

	finished, err := time.Parse(time.RFC3339Nano, state[1])
	check(t, err)

	return finished
}

func TestStartupFailure(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name, env, cause string
		late             bool
	}{
		{
			"invalid-budget",
			"ENGINE_SHUTDOWN_TIMEOUT=0s",
			"shutdown-timeout must be positive",
			false,
		},
		{
			"late-constellation",
			"CONSTELLATION_JWT_SECRET=invalid",
			"building constellation: initializing JWT auth",
			true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := newStack(t)

			var original record
			if tt.late {
				s.direct = s.replicas(t, 1)[0]
				s.permissions(t)
				original = s.writeRecord(t, 1)
			}

			id := s.compose(t, "run", "-d", "--no-deps", "-e", tt.env, "engine")
			t.Cleanup(func() { s.docker(t, nil, "rm", "-f", id) })
			s.exit(t, id, 1)

			events := s.events(t, id)
			for _, event := range events {
				assert.NotEqual(t, "starting server", event.Message)
			}

			failure := events[len(events)-1]
			assert.Equal(t, "nhost-engine failed", failure.Message)

			if !strings.Contains(failure.Error, tt.cause) {
				t.Fatalf("expected failure at %s", tt.cause)
			}

			if tt.late {
				// The runner joins any rollback failures to the build error on subsequent lines.
				if strings.Contains(failure.Error, "\n") {
					t.Fatal("unexpected additional startup or rollback error")
				}

				s.checkTargets(t)
				original.verify(t, s)
			}
		})
	}
}

// Hold back the second half of a real multipart request until shutdown has begun.
// A raw connection lets the test also leave it stalled without a blocked writer goroutine.
func (e endpoint) pauseUpload(t *testing.T, user session, data []byte) func() string {
	t.Helper()
	body, contentType := multipartUpload(t, data, "jpeg")
	req := e.request(t, http.MethodPost, filesPath, bytes.NewReader(body))
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Authorization", "Bearer "+user.AccessToken)

	var wire bytes.Buffer
	check(t, req.Write(&wire))

	conn, err := net.DialTimeout("tcp", e.addr, 10*time.Second)
	check(t, err)
	t.Cleanup(func() { check(t, conn.Close()) })
	check(t, conn.SetDeadline(time.Now().Add(time.Minute)))
	_, err = conn.Write(wire.Next(wire.Len() - len(body)/2))
	check(t, err)

	deadline := time.Now().Add(15 * time.Second)

	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()

	for {
		metrics := e.get(t, "/metrics", "", 200)
		if bytes.Contains(
			metrics.data,
			[]byte(`nhost_engine_http_requests_in_flight{embedded_service="storage"} 1`+"\n"),
		) {
			break
		}

		if time.Now().After(deadline) {
			t.Fatal("no storage request in flight")
		}

		<-ticker.C
	}

	return func() string {
		t.Helper()

		_, err := wire.WriteTo(conn)
		check(t, err)
		res, err := http.ReadResponse(bufio.NewReader(conn), req)
		check(t, err)
		result, err := io.ReadAll(res.Body)
		check(t, res.Body.Close())
		check(t, err)

		if !assert.Equal(t, http.StatusCreated, res.StatusCode) {
			t.FailNow()
		}

		return uploadedID(t, response{res.Header, result})
	}
}

func (s *stack) terminate(t *testing.T, id string) time.Time {
	t.Helper()

	start := time.Now()

	s.docker(t, nil, "kill", "--signal=SIGTERM", id)

	return start
}

// Wait for Constellation to swap snapshots before attaching the drain subscription.
func (s *stack) reload(t *testing.T, id string) {
	t.Helper()
	before := len(s.events(t, id))
	s.replaceMetadata(t, s.exportMetadata(t))

	deadline := time.NewTimer(30 * time.Second)
	defer deadline.Stop()

	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-deadline.C:
			t.Fatal("no metadata reload after replace_metadata")
		case <-ticker.C:
			for _, event := range s.events(t, id)[before:] {
				if event.Message == "metadata reloaded successfully" {
					return
				}
			}
		}
	}
}

func TestGracefulDrain(t *testing.T) {
	t.Parallel()
	s := newStack(t)
	s.direct = s.replicas(t, 1)[0]
	id := s.compose(t, "ps", "-q", "engine")
	s.permissions(t)
	user := s.direct.account(t)
	s.direct.waitForPermissions(t, user)
	s.reload(t, id)
	conn := s.direct.subscribe(t, user)
	data := append(fixture(t), make([]byte, 1<<20)...)
	finish := s.direct.pauseUpload(t, user, data)
	start := s.terminate(t, id)
	check(t, conn.SetReadDeadline(time.Now().Add(10*time.Second)))

	for {
		_, _, err := conn.ReadMessage()
		if err != nil {
			if !websocket.IsCloseError(err, websocket.CloseGoingAway) {
				t.Fatalf("websocket: %v", err)
			}

			break
		}
	}

	fileID := finish()
	elapsed := s.exit(t, id, 0).Sub(start)
	t.Logf("graceful exit 0 after %v", elapsed)

	counts := map[string]int{}
	for _, event := range s.events(t, id) {
		switch event.Message {
		case "shutting down cohort manager", "shutting down stream cohort manager":
			assert.Equal(t, "constellation", event.Service)
			counts[event.Message]++
		}
	}

	assert.GreaterOrEqual(t, counts["shutting down cohort manager"], 2)
	assert.GreaterOrEqual(t, counts["shutting down stream cohort manager"], 2)
	t.Logf("cohort shutdowns: %v", counts)
	// Restart only after checking the first process's exit status and logs.
	engine := s.replicas(t, 1)[0]
	download := engine.get(t, filesPath+"/"+fileID, user.AccessToken, 200)
	assert.True(t, bytes.Equal(data, download.data), "drained upload bytes differ")
}

func TestStalledDrain(t *testing.T) {
	t.Parallel()

	const (
		budget  = 6 * time.Second
		reserve = 2 * time.Second
	)

	s := newStack(t)
	s.env = append(
		s.env,
		"IT_SHUTDOWN_TIMEOUT="+budget.String(),
		"IT_CLEANUP_RESERVE="+reserve.String(),
	)
	s.direct = s.replicas(t, 1)[0]
	id := s.compose(t, "ps", "-q", "engine")
	s.permissions(t)
	user := s.direct.account(t)
	s.direct.waitForPermissions(t, user)
	s.direct.pauseUpload(t, user, fixture(t))
	start := s.terminate(t, id)
	elapsed := s.exit(t, id, 1).Sub(start)
	t.Logf("stalled exit 1 after %v (budget %v)", elapsed, budget)
	assert.GreaterOrEqual(t, elapsed, budget-reserve)
	assert.LessOrEqual(t, elapsed, budget)
}

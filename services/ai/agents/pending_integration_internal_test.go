//go:build integration

package agents

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/uuid"
	"github.com/nhost/nhost/internal/lib/pgmigrate"
	"github.com/nhost/nhost/services/ai/agents/provider"
	providermock "github.com/nhost/nhost/services/ai/agents/provider/mock"
	"github.com/nhost/nhost/services/ai/agents/tool"
	"github.com/nhost/nhost/services/ai/knowledge/knowledgetest"
	"go.uber.org/mock/gomock"
)

func pendingDatabases(t *testing.T) (*sql.DB, *sql.DB) {
	t.Helper()

	return migratePendingDatabases(t, knowledgetest.New(t))
}

func migratePendingDatabases(t *testing.T, fixture *knowledgetest.Fixture) (*sql.DB, *sql.DB) {
	t.Helper()

	db := fixture.DB
	db.SetMaxOpenConns(2)

	if _, err := db.ExecContext(
		t.Context(),
		`CREATE SCHEMA ai; CREATE SCHEMA auth; CREATE TABLE auth.users(id uuid PRIMARY KEY)`,
	); err != nil {
		t.Fatal(err)
	}

	logger := slog.New(slog.DiscardHandler)
	if err := pgmigrate.Migrate(
		t.Context(),
		logger,
		db,
		os.DirFS("../migrations"),
		"postgres",
		"ai",
	); err != nil {
		t.Fatal(err)
	}

	locks, err := sql.Open(
		"postgres",
		strings.Replace(defaultTestDSN, "/local?", "/"+fixture.Source+"?", 1),
	)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := locks.Close(); err != nil {
			t.Error(err)
		}
	})

	return db, locks
}

func TestKnowledgePending(t *testing.T) {
	t.Parallel()

	db, locks := pendingDatabases(t)
	logger := slog.New(slog.DiscardHandler)

	const sessions = 10
	locks.SetMaxOpenConns(sessions)
	svc := NewService(
		nil,
		locks,
		db,
		"test-replica-key",
		nil,
		ToolConfig{},
		"",
		"",
		knowledgetest.GraphQLURL,
	)

	// Hold every lock until *all* detached writes finish. A second checkout
	// from the lock pool would time out even for the first proposal.
	turns := make([]messageTurn, sessions)
	for i := range turns {
		var id string
		if err := db.QueryRowContext(t.Context(), `WITH a AS (
  INSERT INTO ai.agents(name,provider,model) VALUES ('fixture','openai','test-model') RETURNING id
) INSERT INTO ai.agent_sessions(agent_id) SELECT id FROM a RETURNING id`).Scan(&id); err != nil {
			t.Fatal(err)
		}

		release, err := svc.tryLockSession(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		defer release()

		turns[i] = newTurn(id, testAgent(), nil)
		turns[i].callerFingerprint = svc.callerFingerprint(
			http.Header{"Authorization": {"private-credential"}},
		)
	}

	ordinary := provider.ToolCall{ID: "ordinary", Name: "lookup", Arguments: `{"q":"ordinary"}`}
	private := provider.ToolCall{
		ID:               "internal",
		Name:             "memory_update",
		Arguments:        privateArgs,
		ProviderMetadata: []byte(`"opaque"`),
	}
	registry := tool.NewRegistry()
	mustRegister(t, registry, &fakeTool{name: ordinary.Name})
	mustRegister(t, registry, &fakeTool{name: private.Name})
	registry.SetRequiresApproval(private.Name)

	var workers sync.WaitGroup

	writers := make([]fakeWriter, sessions)
	for i, turn := range turns {
		p := providermock.NewMockProvider(gomock.NewController(t))
		expectStreamResponses(p, pendingEvents(ordinary, private))
		workers.Go(func() {
			svc.runAndPersist(
				t.Context(),
				logger,
				&writers[i],
				p,
				registry,
				conversation{},
				turn,
				nil,
			)
		})
	}

	workers.Wait()

	if locks.Stats().InUse != sessions || locks.Stats().WaitCount != 0 {
		t.Fatal("proposal writes contended for the lock pool")
	}

	for i, turn := range turns {
		checkPendingPair(t, db, turn, writers[i].events, ordinary, private)
	}

	// Insert a different assistant with the same session: failure of the
	// private unique constraint must roll back that assistant too.
	turn := turns[0]
	p := providermock.NewMockProvider(gomock.NewController(t))
	expectStreamResponses(p, pendingEvents(private))

	writer := &fakeWriter{}
	svc.runAndPersist(t.Context(), logger, writer, p, registry, conversation{}, turn, nil)

	if len(writer.events) != 2 || writer.events[1] != "error:failed to persist messages" {
		t.Fatal("approval advertised after failed commit")
	}

	var paired bool
	if err := db.QueryRowContext(t.Context(), `SELECT count(*)=$1 AND count(p.assistant_id)=$1
 FROM ai.agent_messages m FULL JOIN ai.agent_pending_approvals p ON m.id=p.assistant_id`, sessions).Scan(&paired); err != nil || !paired {
		t.Fatalf("orphan after rejected proposal: %v", err)
	}

	if _, err := db.ExecContext(
		t.Context(),
		`DELETE FROM ai.agent_messages WHERE session_id=$1`,
		turn.sessionID,
	); err != nil {
		t.Fatal(err)
	}

	checkPendingMetrics(t, svc, db, turn, private)
}

func checkPendingPair(
	t *testing.T,
	db *sql.DB,
	turn messageTurn,
	events []string,
	ordinary, private provider.ToolCall,
) {
	t.Helper()

	if len(events) != 3 || !strings.HasPrefix(events[2], "tool_approval_required:") {
		t.Fatal("missing committed approval")
	}

	var public struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(
		[]byte(strings.TrimPrefix(events[1], "tool_call:")),
		&public,
	); err != nil {
		t.Fatal(err)
	}

	if uuid.Validate(public.ID) != nil || !strings.Contains(events[2], public.ID) ||
		strings.Contains(events[2], private.ID) {
		t.Fatal("inconsistent wire IDs")
	}

	var (
		valid                       bool
		payload, digest, transcript []byte
	)
	if err := db.QueryRowContext(
		t.Context(),
		`SELECT p.calls,p.digest,m.tool_calls,
    p.caller_fingerprint=$3 AND p.state='{}' AND p.expires_at>now() AND p.turn_id=$2
    AND m.turn_id=p.turn_id AND m.session_id=p.session_id AND m.role='assistant'
    AND to_jsonb(p)::text NOT LIKE '%private-credential%' AND to_jsonb(m)::text NOT LIKE '%private-argument%'
    AND m.usage_details IS NULL AND m.context_compaction IS NULL
FROM ai.agent_pending_approvals p JOIN ai.agent_messages m ON p.assistant_id=m.id WHERE p.session_id=$1`,
		turn.sessionID,
		turn.id,
		turn.callerFingerprint,
	).Scan(&payload, &digest, &transcript, &valid); err != nil || !valid {
		t.Fatalf("invalid proposal binding: %v", err)
	}

	want := []pendingCall{
		{
			ProviderID: ordinary.ID,
			PublicID:   ordinary.ID,
			Name:       ordinary.Name,
			Arguments:  ordinary.Arguments,
		},
		{
			ProviderID: private.ID,
			PublicID:   public.ID,
			Name:       private.Name,
			Arguments:  private.Arguments,
		},
	}

	var got []pendingCall
	if err := json.Unmarshal(payload, &got); err != nil || !cmp.Equal(want, got) {
		t.Fatal("lost private arguments, mapping or order")
	}

	encoded, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}

	sum := sha256.Sum256(encoded)
	if !bytes.Equal(sum[:], digest) {
		t.Fatal("wrong proposal digest")
	}

	private.Arguments = "{}"

	var projected []provider.ToolCall
	if err := json.Unmarshal(
		transcript,
		&projected,
	); err != nil ||
		!cmp.Equal([]provider.ToolCall{ordinary, private}, projected) {
		t.Fatal("lost provider state or exposed private arguments")
	}
}

func checkPendingMetrics(
	t *testing.T,
	svc *Service,
	db *sql.DB,
	turn messageTurn,
	call provider.ToolCall,
) {
	t.Helper()

	result := streamResult{
		content:      "checking",
		toolCalls:    []provider.ToolCall{call},
		status:       statusCompleted,
		stopReason:   provider.StopReasonToolUse,
		durationMs:   new(int64(8)),
		firstTokenMs: new(int64(2)),
		usage: &provider.Usage{
			ResponseID:       "response",
			InputTokens:      new(int64(103)),
			OutputTokens:     new(int64(9)),
			TotalTokens:      new(int64(112)),
			CacheReadTokens:  new(int64(0)),
			CacheWriteTokens: new(int64(13)),
			ReasoningTokens:  new(int64(3)),
			CostUSD:          new("0.000000123456789123"),
			Details:          map[string]int64{"audio": 1},
		},
		snapshot: &contextSnapshot{
			ContextWindow:        2048,
			EstimatedInputTokens: 500,
			ReservedOutputTokens: 256,
			AvailableTokens:      1292,
			compaction:           []byte(`{"strategy":"vcc"}`),
		},
	}
	msg := assistantMessageFromResult(result)
	result.publicIDs = callIDs{call.ID: uuid.NewString()}

	batch := finishLoop([]messageRecord{msg}, &result)
	if err := svc.persistLoop(t.Context(), turn, batch.Messages, batch); err != nil {
		t.Fatal(err)
	}

	var valid bool
	if err := db.QueryRowContext(t.Context(), `SELECT content='checking' AND provider='openai' AND model='test-model'
  AND stop_reason='tool_use' AND status='completed' AND duration_ms=8 AND time_to_first_token_ms=2
  AND provider_response_id='response' AND input_tokens=103 AND output_tokens=9 AND total_tokens=112
  AND cache_read_tokens=0 AND cache_write_tokens=13 AND reasoning_tokens=3 AND usage_details='{"audio":1}'
  AND cost_source='reported' AND cost_usd=0.000000123456789123 AND context_compaction='{"strategy":"vcc"}'
  AND context_window=2048 AND estimated_input_tokens=500 AND reserved_output_tokens=256 AND available_tokens=1292
 FROM ai.agent_messages WHERE id=$1`, msg.id).
		Scan(&valid); err != nil ||
		!valid {
		t.Fatalf("lost assistant metrics: %v", err)
	}
}

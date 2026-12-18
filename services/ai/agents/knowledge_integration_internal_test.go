//go:build integration

package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/uuid"
	"github.com/nhost/nhost/services/ai/agents/provider"
	"github.com/nhost/nhost/services/ai/agents/tool"
	"github.com/nhost/nhost/services/ai/hasura"
	"github.com/nhost/nhost/services/ai/knowledge"
	"github.com/nhost/nhost/services/ai/knowledge/knowledgetest"
)

// The default source may already own the production names. Translate just the
// fixture namespace on the wire, leaving authorization, introspection, filters,
// writes and agent persistence to the real Hasura and disposable database.
func parityEndpoint(t *testing.T) string {
	t.Helper()

	toFixture := strings.NewReplacer(
		"aiAgent",
		"qaAgent",
		"AiAgent",
		"QaAgent",
		"aiKnowledge",
		"qaKnowledge",
		"AiKnowledge",
		"QaKnowledge",
	)
	toClient := strings.NewReplacer(
		"qaAgent",
		"aiAgent",
		"QaAgent",
		"AiAgent",
		"qaKnowledge",
		"aiKnowledge",
		"QaKnowledge",
		"AiKnowledge",
	)
	client := &http.Client{
		Timeout:       10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error("reading fixture request")
			return
		}

		if strings.Contains(string(body), "Knowledge") &&
			r.Header.Get("X-Hasura-Admin-Secret") != "" {
			t.Error("service credentials reached Knowledge")
			return
		}

		req, err := http.NewRequestWithContext(
			r.Context(),
			http.MethodPost,
			knowledgetest.GraphQLURL,
			strings.NewReader(toFixture.Replace(string(body))),
		)
		if err != nil {
			t.Error("building fixture request")
			return
		}

		req.Header = r.Header.Clone()
		req.Header.Del("Accept-Encoding")

		res, err := client.Do(req)
		if err != nil {
			t.Error("calling ai-dev Hasura")
			return
		}
		defer res.Body.Close()

		data, err := io.ReadAll(res.Body)
		if err != nil {
			t.Error("reading fixture response")
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(res.StatusCode)

		if _, err := io.WriteString(w, toClient.Replace(string(data))); err != nil {
			t.Error("writing fixture response")
		}
	}))
	t.Cleanup(server.Close)

	return server.URL
}

func trackParity(t *testing.T, f *knowledgetest.Fixture) {
	t.Helper()

	track := func(table, name string, roots map[string]string, columns map[string]string) {
		t.Helper()

		config := make(map[string]any)
		for column, alias := range columns {
			config[column] = map[string]string{"custom_name": alias}
		}

		roots["select"] = name
		f.Metadata(t, "pg_track_table", map[string]any{
			"source": f.Source,
			"table":  map[string]string{"schema": "ai", "name": table},
			"configuration": map[string]any{
				"custom_name":        name,
				"custom_root_fields": roots,
				"column_config":      config,
			},
		})
	}
	track("agents", "qaAgents", map[string]string{"select_by_pk": "qaAgent"}, map[string]string{
		"tools_config":   "toolsConfig",
		"context_config": "contextConfig",
		"user_id":        "userID",
		"created_at":     "createdAt",
		"updated_at":     "updatedAt",
	})
	track(
		"agent_sessions",
		"qaAgentSessions",
		map[string]string{"select_by_pk": "qaAgentSession"},
		map[string]string{
			"agent_id":   "agentID",
			"user_id":    "userID",
			"created_at": "createdAt",
			"updated_at": "updatedAt",
		},
	)
	track(
		"agent_messages",
		"qaAgentMessages",
		map[string]string{"insert": "insertQaAgentMessages"},
		map[string]string{
			"created_at":             "createdAt",
			"session_id":             "sessionID",
			"turn_id":                "turnID",
			"tool_calls":             "toolCalls",
			"tool_name":              "toolName",
			"tool_call_id":           "toolCallID",
			"duration_ms":            "durationMs",
			"time_to_first_token_ms": "timeToFirstTokenMs",
			"stop_reason":            "stopReason",
		},
	)
	track("knowledge_memories", "qaKnowledgeMemories", map[string]string{
		"select_by_pk": "qaKnowledgeMemory",
		"insert":       "insertQaKnowledgeMemories",
		"update":       "updateQaKnowledgeMemories",
		"delete":       "deleteQaKnowledgeMemories",
	}, map[string]string{"session_id": "sessionID", "always_present": "alwaysPresent", "user_id": "userID"})

	grant := func(table, role, verb string, permission map[string]any) {
		t.Helper()
		f.Metadata(t, "pg_create_"+verb+"_permission", map[string]any{
			"source":     f.Source,
			"table":      map[string]string{"schema": "ai", "name": table},
			"role":       f.Source + role,
			"permission": permission,
		})
	}

	owner := map[string]any{"user_id": map[string]string{"_eq": "X-Hasura-User-Id"}}
	for _, suffix := range []string{"_member", "_writer", "_none"} {
		grant("agent_sessions", suffix, "select", map[string]any{"columns": "*", "filter": owner})
	}

	const memories = "knowledge_memories"
	grant(
		memories,
		"_member",
		"select",
		map[string]any{"columns": []string{"id", "content", "always_present"}, "filter": owner},
	)
	grant(
		memories,
		"_member",
		"update",
		map[string]any{"columns": []string{"always_present"}, "filter": owner, "check": owner},
	)
	grant(memories, "_member", "delete", map[string]any{"filter": owner})

	for suffix, columns := range map[string][]string{"_member": {"content", "session_id", "always_present"}, "_writer": {"content"}} {
		grant(memories, suffix, "insert", map[string]any{
			"columns": columns,
			"set":     map[string]string{"user_id": "X-Hasura-User-Id"},
			"check":   owner,
		})
	}

	grant(
		memories,
		"_ids",
		"select",
		map[string]any{"columns": []string{"id"}, "filter": map[string]any{}},
	)

	role := f.Source + "_masked"
	f.Metadata(
		t,
		"add_inherited_role",
		map[string]any{
			"role_name": role,
			"role_set":  []string{f.Source + "_member", f.Source + "_ids"},
		},
	)
	t.Cleanup(func() { f.Metadata(t, "drop_inherited_role", map[string]any{"role_name": role}) })
}

type parityAgent struct {
	*knowledgetest.Fixture

	session  string
	svc      *Service
	requests []provider.StreamRequest
	calls    []provider.ToolCall
}

func (a *parityAgent) StreamResponse(
	_ context.Context,
	req provider.StreamRequest,
) <-chan provider.Event {
	a.requests = append(a.requests, req)
	if len(a.calls) == 0 {
		return eventChan(
			provider.NewContentDeltaEvent("done"),
			provider.NewCompleteEvent(provider.StopReasonEndTurn),
		)
	}

	calls := a.calls
	a.calls = nil

	return pendingEvents(calls...)
}

func newParityAgent(t *testing.T, alice, bob string) *parityAgent {
	t.Helper()
	a := &parityAgent{Fixture: knowledgetest.New(t)}
	db, locks := migratePendingDatabases(t, a.Fixture)
	trackParity(t, a.Fixture)
	a.exec(t, `INSERT INTO auth.users VALUES ($1), ($2)`, alice, bob)

	if err := db.QueryRowContext(t.Context(), `WITH agent AS (
  INSERT INTO ai.agents(name,provider,model) VALUES ('fixture','script','model') RETURNING id
) INSERT INTO ai.agent_sessions(agent_id,user_id) SELECT id,$1 FROM agent RETURNING id`, alice).Scan(&a.session); err != nil {
		t.Fatal(err)
	}

	endpoint := parityEndpoint(t)

	s, err := knowledge.NewService(endpoint, nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	admin := hasura.NewClient(
		&http.Client{Timeout: 10 * time.Second},
		endpoint,
		nil,
		hasura.WithAdminSecret(a.AdminHeaders().Get("X-Hasura-Admin-Secret")),
	)
	a.svc = NewService(
		admin,
		locks,
		db,
		"fixture-key",
		provider.Registry{"script": a},
		ToolConfig{Knowledge: s},
		"",
		"",
		endpoint,
	)

	return a
}

func (a *parityAgent) exec(t *testing.T, query string, args ...any) {
	t.Helper()

	if _, err := a.DB.ExecContext(t.Context(), query, args...); err != nil {
		t.Fatal(err)
	}
}

func (a *parityAgent) message(
	t *testing.T,
	headers http.Header,
	calls ...provider.ToolCall,
) *httptest.ResponseRecorder {
	t.Helper()

	a.calls, a.requests = calls, nil
	c, w := newHandlerContext(`{"message":"test"}`, a.session)
	c.Request.Header = headers.Clone()
	a.svc.HandleStreamMessage(c)

	if len(a.requests) == 0 {
		t.Fatalf("model not called, HTTP %d", w.Code)
	}

	assertNoKnowledgePayload(t, a.requests[0])

	return w
}

func (a *parityAgent) result(t *testing.T, headers http.Header, name, args string) string {
	t.Helper()
	w := a.message(t, headers, provider.ToolCall{ID: uuid.NewString(), Name: name, Arguments: args})
	assertSSE(t, w, "tool_result", "done")

	if len(a.requests) != 2 {
		t.Fatal("expected exactly one follow-up")
	}

	messages := a.requests[1].Messages

	last := messages[len(messages)-1]
	if last.ToolName != name || last.Role != provider.RoleTool {
		t.Fatal("missing tool response")
	}

	return last.Content
}

func (a *parityAgent) approve(
	t *testing.T,
	headers http.Header,
	id string,
	allow, mixed bool,
) *httptest.ResponseRecorder {
	t.Helper()

	decisions := fmt.Sprintf(`{"tool_call_id":%q,"approved":%t}`, id, allow)
	if mixed {
		decisions += `,{"tool_call_id":"ordinary","approved":false}`
	}

	c, w := newHandlerContext(`{"decisions":[`+decisions+`]}`, a.session)
	c.Request.Header = headers.Clone()
	a.svc.HandleApproveTools(c)

	return w
}

func proposalID(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	assertSSE(t, w, "tool_approval_required")
	_, payload, found := strings.Cut(w.Body.String(), "event: tool_approval_required\ndata: ")

	var approval struct {
		Calls []struct {
			ID       string `json:"id"`
			Required bool   `json:"requires_approval"`
		} `json:"tool_calls"`
	}
	if !found || json.Unmarshal([]byte(payload), &approval) != nil || len(approval.Calls) == 0 ||
		!approval.Calls[0].Required ||
		uuid.Validate(approval.Calls[0].ID) != nil {
		t.Fatal("no public approval ID")
	}

	return approval.Calls[0].ID
}

func (a *parityAgent) app(t *testing.T, h http.Header, read bool, body string, status int) string {
	t.Helper()

	c, w := newHandlerContext(body, "")

	c.Request.Header = h.Clone()
	if read {
		a.svc.tools.Knowledge.HandleRead(c)
	} else {
		a.svc.tools.Knowledge.HandleSearch(c)
	}

	if w.Code != status {
		t.Fatalf("unexpected app status %d", w.Code)
	}

	return w.Body.String()
}

func directParityCaller(h http.Header) *hasura.Client {
	return hasura.NewClient(
		&http.Client{Timeout: 10 * time.Second},
		knowledgetest.GraphQLURL,
		nil,
		withUserHeaders(h),
	)
}

//nolint:paralleltest // Sequential permission changes on one disposable Hasura source.
func TestKnowledgeAgentParity(t *testing.T) {
	alice, bob := uuid.NewString(), uuid.NewString()
	a := newParityAgent(t, alice, bob)
	member := a.JWT(
		t,
		alice,
		a.Source+"_member",
		a.Source+"_writer",
		a.Source+"_none",
		a.Source+"_masked",
	)
	role := func(suffix string) http.Header {
		h := member.Clone()
		h.Set("X-Hasura-Role", a.Source+suffix)

		return h
	}

	assertSSE(t, a.message(t, role("_none")), "done")

	if len(a.requests[0].Tools) != 0 {
		t.Fatal("unexpected tools without permissions")
	}

	const written = `{"affected_rows":1}`

	writer := role("_writer")

	var direct struct {
		Data struct {
			Write struct {
				Affected int `json:"affected_rows"`
			} `json:"write"`
		} `json:"data"`
	}

	const write = `mutation { write: insertQaKnowledgeMemories(objects:[{content:"writer"}]) {affected_rows} }`
	if err := directParityCaller(
		writer,
	).RawQuery(t.Context(), write, nil, &direct); err != nil ||
		direct.Data.Write.Affected != 1 {
		t.Fatalf("direct insert-only write failed: %T", err)
	}

	if a.result(t, writer, tool.MemoryCreate, `{"content":"writer"}`) != written ||
		len(a.requests[0].Tools) != 1 {
		t.Fatal("insert-only caller should have one tool and no returning selection")
	}

	if a.result(
		t,
		writer,
		tool.MemoryCreate,
		`{"content":"writer","always_present":false}`,
	) != toolExecutionFailMsg {
		t.Fatal("accepted a denied column")
	}

	var correct bool
	if err := a.DB.QueryRowContext(t.Context(), `SELECT count(*)=2 AND bool_and(user_id=$1 AND session_id IS NULL) FROM ai.knowledge_memories`, alice).
		Scan(&correct); err != nil ||
		!correct {
		t.Fatalf("insert-only presets or session omission failed: %v", err)
	}

	if a.result(
		t,
		member,
		tool.MemoryCreate,
		`{"content":"private-result","always_present":true}`,
	) != written {
		t.Fatal("missing write without tool configuration")
	}

	names := make([]string, 0, len(a.requests[0].Tools))
	for _, def := range a.requests[0].Tools {
		names = append(names, def.Name)
	}

	slices.Sort(names)

	if diff := cmp.Diff(
		[]string{
			"knowledge_read",
			"knowledge_search",
			"memory_create",
			"memory_delete",
			"memory_update",
		},
		names,
	); diff != "" {
		t.Fatal(diff)
	}

	var id string
	if err := a.DB.QueryRowContext(t.Context(), `SELECT id FROM ai.knowledge_memories WHERE user_id=$1 AND session_id=$2 AND always_present`, alice, a.session).
		Scan(&id); err != nil {
		t.Fatal(err)
	}

	hidden := uuid.NewString()
	a.exec(
		t,
		`INSERT INTO ai.knowledge_memories(id,user_id,content) VALUES ($1,$2,'private-result hidden')`,
		hidden,
		bob,
	)

	masked := role("_masked")

	var mask struct {
		Data struct {
			Note struct {
				ID      string  `json:"id"`
				Content *string `json:"content"`
			} `json:"note"`
		} `json:"data"`
	}

	const selectNote = `query($id:uuid!){note:qaKnowledgeMemory(id:$id){id content}}`
	if err := directParityCaller(
		masked,
	).RawQuery(t.Context(), selectNote, map[string]any{"id": hidden}, &mask); err != nil || mask.Data.Note.ID != hidden ||
		mask.Data.Note.Content != nil {
		t.Fatalf("expected conditional masking from Hasura: %T", err)
	}

	const search = `{"query":"private-result","source_types":["memory"]}`

	want := a.app(t, masked, false, search, 200)
	if got := a.result(
		t,
		masked,
		tool.KnowledgeSearch,
		search,
	); got != want ||
		strings.Contains(got, hidden) {
		t.Fatal("agent and app disagree on masked search")
	}

	var results struct {
		Results []struct {
			Ref json.RawMessage `json:"ref"`
		} `json:"results"`
	}
	if json.Unmarshal([]byte(want), &results) != nil || len(results.Results) != 1 ||
		!strings.Contains(string(results.Results[0].Ref), id) {
		t.Fatal("expected only the caller's citation")
	}

	read := `{"byte_limit":7,"ref":` + string(results.Results[0].Ref) + `}`
	if a.result(t, member, tool.KnowledgeRead, read) != a.app(t, member, true, read, 200) {
		t.Fatal("agent and app disagree on bounded read")
	}

	a.exec(t, `UPDATE ai.agents SET tools_config='{"graphql":{"require_approval_queries":true}}'`)
	public := proposalID(
		t,
		a.message(
			t,
			member,
			provider.ToolCall{ID: "lookup", Name: tool.KnowledgeRead, Arguments: read},
		),
	)
	a.exec(t, `UPDATE ai.knowledge_memories SET user_id=$2 WHERE id=$1`, id, bob)
	a.app(t, member, true, read, 404)
	response := a.approve(t, member, public, true, false)
	assertSSE(t, response, "tool_result", "done")

	if !strings.Contains(response.Body.String(), toolExecutionFailMsg) ||
		!strings.Contains(response.Body.String(), public) {
		t.Fatal("approved read ignored revocation")
	}

	a.exec(t, `UPDATE ai.knowledge_memories SET user_id=$2 WHERE id=$1`, id, alice)
	checkParityWrites(t, a, member, writer, id, hidden)
}

func checkParityWrites(
	t *testing.T,
	a *parityAgent,
	member, writer http.Header,
	id, hidden string,
) {
	t.Helper()

	if a.result(
		t,
		member,
		tool.MemoryUpdate,
		`{"id":"`+id+`","content":"changed"}`,
	) != toolExecutionFailMsg {
		t.Fatal("accepted an update to a denied column")
	}

	a.exec(t, `UPDATE ai.agents SET tools_config='{"graphql":{"require_approval_mutations":true}}'`)

	update := provider.ToolCall{
		ID:        "change",
		Name:      tool.MemoryUpdate,
		Arguments: `{"id":"` + id + `","always_present":false}`,
	}
	ordinary := provider.ToolCall{
		ID:        "ordinary",
		Name:      "graphql_query",
		Arguments: `{"query":"{__typename}"}`,
	}
	public := proposalID(t, a.message(t, member, update, ordinary))
	assertJSONError(t, a.approve(t, writer, public, true, true), http.StatusForbidden, "forbidden")

	check := func(pinned bool) {
		t.Helper()

		var ok bool
		if err := a.DB.QueryRowContext(t.Context(), `SELECT always_present=$2 AND content='private-result' FROM ai.knowledge_memories WHERE id=$1`, id, pinned).
			Scan(&ok); err != nil ||
			!ok {
			t.Fatalf("unexpected update state: %v", err)
		}
	}
	check(true)

	response := a.approve(t, member, public, true, true)
	assertSSE(t, response, "tool_result", "tool_denied", "done")
	check(false)

	if len(a.requests) != 2 || !strings.Contains(response.Body.String(), public) {
		t.Fatal("approval did not resume the provider")
	}

	messages := a.requests[1].Messages
	if messages[len(messages)-2].Content != `{"affected_rows":1}` {
		t.Fatal("approved result missing from resumed model input")
	}

	public = proposalID(t, a.message(t, member, update))
	a.Metadata(
		t,
		"pg_drop_update_permission",
		map[string]any{
			"source": a.Source,
			"table":  map[string]string{"schema": "ai", "name": "knowledge_memories"},
			"role":   a.Source + "_member",
		},
	)
	assertJSONError(t, a.approve(t, member, public, true, false), http.StatusForbidden, "forbidden")
	assertSSE(t, a.approve(t, member, public, false, false), "tool_denied", "done")
	a.exec(t, `UPDATE ai.agents SET tools_config='{}'`)

	if a.result(t, member, tool.MemoryDelete, `{"id":"`+hidden+`"}`) != `{"affected_rows":0}` ||
		a.result(t, member, tool.MemoryDelete, `{"id":"`+id+`"}`) != `{"affected_rows":1}` {
		t.Fatal("exact-ID delete ignored Hasura filter")
	}
}

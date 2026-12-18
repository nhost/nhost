//go:build integration

package migrations

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/uuid"
	"github.com/gqlgo/gqlgenc/clientv2"
	"github.com/nhost/nhost/internal/lib/pgmigrate"
	"github.com/nhost/nhost/services/ai/hasura"
	"github.com/nhost/nhost/services/ai/internal/callerheaders"
	"github.com/nhost/nhost/services/ai/knowledge/knowledgetest"
)

//nolint:paralleltest // Permission changes and mutations share one disposable source.
func TestKnowledgeCRUD(t *testing.T) {
	f := knowledgetest.New(t)
	alice, bob, group := uuid.NewString(), uuid.NewString(), uuid.NewString()
	role, writer := f.Source+"_member", f.Source+"_writer"
	prepareKnowledgeSource(t, f, alice, bob, group)
	admin := crudClient(f.AdminHeaders())
	track := func() {
		t.Helper()

		if err := trackKnowledgeTables(t.Context(), admin, f.Source); err != nil {
			t.Fatalf("tracking knowledge tables: %v", err)
		}
	}
	track()

	member := crudClient(f.JWT(t, alice, role))
	other := crudClient(f.JWT(t, bob, role))
	insertOnly := crudClient(f.JWT(t, alice, writer))
	runCRUD(t, []crudCase{
		{
			"no default document grant",
			member,
			`{ result: crud_aiKnowledgeDocuments { id } }`,
			nil,
			nil,
			"validation-failed",
		},
		{
			"no default memory grant",
			member,
			`{ result: crud_aiKnowledgeMemories { id } }`,
			nil,
			nil,
			"validation-failed",
		},
	})

	grantKnowledgeCRUD(t, f, role, writer)
	// Reapplying table customization must preserve operator relationships and grants.
	track()

	id := uuid.NewString()
	key := map[string]any{"id": id}

	const readDocument = `query($id: uuid!) { result: crud_aiKnowledgeDocument(id: $id) { content userID } }`
	runCRUD(t, []crudCase{
		{
			"document creator preset", member, `mutation($id: uuid!, $group: uuid!) {
  result: crud_insertAiKnowledgeDocument(object: {id: $id, groupID: $group, title: "Guide", content: "team"}) { userID }
}`, map[string]any{"id": id, "group": group}, &crudResult{UserID: alice}, "",
		},
		{
			"shared document",
			other,
			readDocument,
			key,
			&crudResult{UserID: alice, Content: "team"},
			"",
		},
		{
			"hidden metadata",
			other,
			`{ result: crud_aiKnowledgeDocuments { metadata } }`,
			nil,
			nil,
			"validation-failed",
		},
		{
			"post-update membership check", other, `mutation($id: uuid!, $group: uuid!) {
  result: crud_updateAiKnowledgeDocument(pk_columns: {id: $id}, _set: {groupID: $group}) { content }
}`, map[string]any{"id": id, "group": uuid.NewString()}, nil, "permission-error",
		},
		{
			"team edit", other, `mutation($id: uuid!) {
  result: crud_updateAiKnowledgeDocument(pk_columns: {id: $id}, _set: {content: "edited"}) { content contentVersion }
}`, key, &crudResult{Content: "edited", Version: 2}, "",
		},
	})

	if _, err := f.DB.ExecContext(
		t.Context(),
		`DELETE FROM public.memberships WHERE user_id = $1`,
		bob,
	); err != nil {
		t.Fatal(err)
	}

	runCRUD(t, []crudCase{
		{"revoked membership", other, readDocument, key, nil, ""},
		{
			"remaining membership",
			member,
			readDocument,
			key,
			&crudResult{UserID: alice, Content: "edited"},
			"",
		},
		{
			"delete document", member, `mutation($id: uuid!) {
  result: crud_deleteAiKnowledgeDocument(id: $id) { content }
}`, key, &crudResult{Content: "edited"}, "",
		},
		{"deleted document", member, readDocument, key, nil, ""},
	})

	checkMemoryCRUD(t, f, member, other, insertOnly, alice)
}

func prepareKnowledgeSource(t *testing.T, f *knowledgetest.Fixture, alice, bob, group string) {
	t.Helper()

	// The running AI service can already own the unprefixed GraphQL names.
	f.Metadata(t, "pg_update_source", map[string]any{
		"name": f.Source, "customization": map[string]any{
			"root_fields": map[string]string{"prefix": "crud_"},
			"type_names":  map[string]string{"prefix": "crud_"},
		},
	})

	if _, err := f.DB.ExecContext(t.Context(), `
CREATE SCHEMA ai;
CREATE SCHEMA auth;
CREATE TABLE auth.users (id uuid PRIMARY KEY);
CREATE TABLE public.memberships (group_id uuid, user_id uuid, PRIMARY KEY (group_id, user_id));`); err != nil {
		t.Fatal(err)
	}

	if _, err := f.DB.ExecContext(t.Context(), `WITH users AS (
  INSERT INTO auth.users VALUES ($1), ($2) RETURNING id
) INSERT INTO public.memberships SELECT $3, id FROM users`, alice, bob, group); err != nil {
		t.Fatal(err)
	}

	if err := pgmigrate.Migrate(
		t.Context(),
		slog.New(slog.DiscardHandler),
		f.DB,
		postgresMigrations,
		postgresMigrationPath,
		schemaName,
	); err != nil {
		t.Fatalf("migrating disposable source: %v", err)
	}
}

func grantKnowledgeCRUD(t *testing.T, f *knowledgetest.Fixture, role, writer string) {
	t.Helper()

	documents := map[string]string{"schema": "ai", "name": "knowledge_documents"}
	memories := map[string]string{"schema": "ai", "name": "knowledge_memories"}
	memberships := map[string]string{"schema": "public", "name": "memberships"}
	f.Metadata(t, "pg_track_table", map[string]any{"source": f.Source, "table": memberships})
	f.Metadata(t, "pg_create_array_relationship", map[string]any{
		"source": f.Source, "table": documents, "name": "memberships",
		"using": map[string]any{"manual_configuration": map[string]any{
			"remote_table":   memberships,
			"column_mapping": map[string]string{"group_id": "group_id"},
		}},
	})

	owner := map[string]any{"user_id": map[string]string{"_eq": "X-Hasura-User-Id"}}
	team := map[string]any{"memberships": owner}
	preset := map[string]string{"user_id": "X-Hasura-User-Id"}
	grant := func(table map[string]string, grantee, verb string, permission map[string]any) {
		t.Helper()
		f.Metadata(t, "pg_create_"+verb+"_permission", map[string]any{
			"source": f.Source, "table": table, "role": grantee, "permission": permission,
		})
	}
	grant(documents, role, "select", map[string]any{
		"columns": []string{"id", "user_id", "content", "content_version"}, "filter": team,
	})
	grant(documents, role, "insert", map[string]any{
		"columns": []string{"id", "group_id", "title", "content"}, "set": preset, "check": team,
	})
	grant(documents, role, "update", map[string]any{
		"columns": []string{"group_id", "content"}, "filter": team, "check": team,
	})
	grant(documents, role, "delete", map[string]any{"filter": team})
	grant(memories, writer, "insert", map[string]any{
		"columns": []string{"content"}, "set": preset, "check": owner,
	})
	grant(memories, role, "select", map[string]any{
		"columns": []string{
			"id",
			"user_id",
			"content",
			"content_version",
			"always_present",
		},
		"filter": owner,
	})
	grant(memories, role, "update", map[string]any{
		"columns": []string{"content", "always_present"}, "filter": owner, "check": owner,
	})
	grant(memories, role, "delete", map[string]any{"filter": owner})
}

func checkMemoryCRUD(
	t *testing.T,
	f *knowledgetest.Fixture,
	member, other, insertOnly *hasura.Client,
	alice string,
) {
	t.Helper()

	runCRUD(t, []crudCase{
		{
			"write only memory", insertOnly, `mutation {
  result: crud_insertAiKnowledgeMemories(objects: [{content: "private"}]) { affected_rows }
}`, nil, &crudResult{Rows: 1}, "",
		},
		{
			"write only cannot return data", insertOnly, `mutation {
  result: crud_insertAiKnowledgeMemories(objects: [{content: "private"}]) { returning { id } }
}`, nil, nil, "validation-failed",
		},
		{
			"cannot override owner preset", insertOnly, `mutation($id: uuid!) {
  result: crud_insertAiKnowledgeMemories(objects: [{userID: $id, content: "private"}]) { affected_rows }
}`, map[string]any{"id": uuid.NewString()}, nil, "validation-failed",
		},
	})

	var id string
	if err := f.DB.QueryRowContext(t.Context(), `SELECT id FROM ai.knowledge_memories`).
		Scan(&id); err != nil {
		t.Fatal(err)
	}

	key := map[string]any{"id": id}

	const (
		read = `query($id: uuid!) { result: crud_aiKnowledgeMemory(id: $id) { content userID alwaysPresent } }`
		edit = `mutation($id: uuid!) {
  result: crud_updateAiKnowledgeMemory(pk_columns: {id: $id}, _set: {content: "updated", alwaysPresent: true}) {
    content contentVersion alwaysPresent
  }
}`
		remove = `mutation($id: uuid!) { result: crud_deleteAiKnowledgeMemory(id: $id) { content } }`
	)
	runCRUD(t, []crudCase{
		{"not visible to another member", other, read, key, nil, ""},
		{"cannot edit another user's memory", other, edit, key, nil, ""},
		{"cannot delete another user's memory", other, remove, key, nil, ""},
		{
			"memory owner preset",
			member,
			read,
			key,
			&crudResult{UserID: alice, Content: "private"},
			"",
		},
		{
			"edit and pin",
			member,
			edit,
			key,
			&crudResult{Content: "updated", Version: 2, Pin: true},
			"",
		},
		{"delete memory", member, remove, key, &crudResult{Content: "updated"}, ""},
		{"deleted memory", member, read, key, nil, ""},
	})
}

type crudCase struct {
	name      string
	client    *hasura.Client
	query     string
	variables map[string]any
	want      *crudResult
	code      string
}

type crudResult struct {
	UserID  string        `json:"userID"`
	Content string        `json:"content"`
	Version hasura.BigInt `json:"contentVersion"`
	Pin     bool          `json:"alwaysPresent"`
	Rows    int           `json:"affected_rows"`
}

func runCRUD(t *testing.T, tests []crudCase) {
	t.Helper()

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var response struct {
				Data struct {
					Result *crudResult `json:"result"`
				} `json:"data"`
			}

			err := tt.client.RawQuery(t.Context(), tt.query, tt.variables, &response)

			gqlErr, ok := errors.AsType[*hasura.GraphqlError](err)
			if ok && len(gqlErr.Errors) == 1 {
				details := gqlErr.Errors[0].Extensions
				if tt.code == "" || details.Code != tt.code {
					t.Fatalf(
						"GraphQL failure at %s: code %q, want %q",
						details.Path,
						details.Code,
						tt.code,
					)
				}

				return
			}

			if err != nil || tt.code != "" {
				t.Fatalf("GraphQL error %T, want code %q", err, tt.code)
			}

			if diff := cmp.Diff(tt.want, response.Data.Result); diff != "" {
				t.Errorf("mutation or query result (-want +got):\n%s", diff)
			}
		})
	}
}

func crudClient(headers http.Header) *hasura.Client {
	client := &http.Client{
		Timeout:       10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}

	return hasura.NewClient(client, knowledgetest.GraphQLURL, nil, func(
		ctx context.Context, req *http.Request, info *clientv2.GQLRequestInfo,
		result any, next clientv2.RequestInterceptorFunc,
	) error {
		callerheaders.Forward(req.Header, headers)
		return next(ctx, req, info, result)
	})
}

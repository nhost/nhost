package controller_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/nhost/nhost/services/constellation/internal/lib/testdb"
	"github.com/nhost/nhost/services/constellation/metadata"
)

//nolint:paralleltest,tparallel // Sequential writes share one controller and pool within the testdb connection budget.
func TestMutationChecksWithEmptySelection(t *testing.T) {
	t.Parallel()

	pool := testdb.NewPostgres(t, `CREATE TABLE items (
		id integer PRIMARY KEY, owner text NOT NULL DEFAULT 'alice'
	)`)
	md := mutationCheckMetadata(pool.Config().ConnConfig.ConnString())

	// Expose the SQLSTATE so an unrelated execution error cannot pass as a denial.
	ctrl, err := newComputedController(t, md, true)
	if err != nil {
		t.Fatal(err)
	}

	router := newTestRouter(t, ctrl)
	empty := map[string]any{}

	tests := []struct {
		name, field string
		wantResult  any
		wantOwners  []string
	}{
		{
			"insert with default owner",
			`insert_items(objects: [{id: 3}]) { affected_rows @include(if: false) }`,
			empty,
			[]string{"original", "original", "alice"},
		},
		{
			"upsert new row",
			`insert_items(objects: [{id: 3, owner: "alice"}],
				on_conflict: {constraint: items_pkey, update_columns: [owner]}
			) { __typename @skip(if: true) }`,
			empty,
			[]string{"original", "original", "alice"},
		},
		{
			"upsert existing row",
			`insert_items(objects: [{id: 1, owner: "alice"}],
				on_conflict: {constraint: items_pkey, update_columns: [owner]}
			) { affected_rows @include(if: false) }`,
			empty,
			[]string{"alice", "original"},
		},
		{
			"update",
			`update_items(where: {id: {_eq: 1}}, _set: {owner: "alice"}) {
				... on items_mutation_response @skip(if: true) { returning { id } }
			}`,
			empty,
			[]string{"alice", "original"},
		},
		{
			// The second check must roll back the first, permitted update as well.
			"update many",
			`update_items_many(updates: [
				{where: {id: {_eq: 1}}, _set: {owner: "shared"}},
				{where: {id: {_eq: 2}}, _set: {owner: "alice"}}
			]) { affected_rows @skip(if: true) }`,
			[]any{empty, empty},
			[]string{"shared", "alice"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := pool.Exec(t.Context(), `TRUNCATE items;
				INSERT INTO items VALUES (1, 'original'), (2, 'original')`); err != nil {
				t.Fatal(err)
			}

			mutate := func(user string) map[string]any {
				return runMutationSessionRequest(t, router, http.Header{
					"X-Hasura-Admin-Secret": {testAdminSecret},
					"X-Hasura-Role":         {"user"},
					"X-Hasura-User-Id":      {user},
				}, "mutation { result: "+tt.field+" }")
			}

			denied := mutate("bob")

			assertItemOwners(t, pool, []string{"original", "original"})

			errs, _ := denied["errors"].([]any)
			if len(errs) != 1 || denied["data"] != nil {
				t.Fatalf("expected one permission error and no data, got %v", denied)
			}

			first, _ := errs[0].(map[string]any)

			message, _ := first["message"].(string)
			if !strings.Contains(message, "SQLSTATE ZZ901") {
				t.Fatalf("expected permission denial, got %v", denied)
			}

			allowed := mutate("alice")

			want := map[string]any{"data": map[string]any{"result": tt.wantResult}}
			if diff := cmp.Diff(want, allowed); diff != "" {
				t.Fatalf("mutation response (-want +got): %s", diff)
			}

			assertItemOwners(t, pool, tt.wantOwners)
		})
	}
}

func mutationCheckMetadata(connString string) *metadata.Metadata {
	columns := []string{"id", "owner"}
	check := map[string]any{"owner": map[string]any{"_in": []any{"shared", "X-Hasura-User-Id"}}}
	table := metadata.TableMetadata{
		Table: metadata.TableSource{Schema: "public", Name: "items"},
		SelectPermissions: []metadata.SelectPermission{{
			Role: "user", Permission: metadata.SelectPermissionConfig{
				Columns: columns, Filter: map[string]any{},
			},
		}},
		InsertPermissions: []metadata.InsertPermission{
			{
				Role:       "user",
				Permission: metadata.InsertPermissionConfig{Columns: columns, Check: check},
			},
		},
		UpdatePermissions: []metadata.UpdatePermission{{
			Role: "user", Permission: metadata.UpdatePermissionConfig{
				Columns: []string{"owner"}, Filter: map[string]any{}, Check: check,
			},
		}},
	}
	md := &metadata.Metadata{Databases: []metadata.DatabaseMetadata{{
		Name: "default", Kind: "postgres", Tables: []metadata.TableMetadata{table},
	}}}
	md.Databases[0].Configuration.ConnectionInfo.DatabaseURL = metadata.EnvString(connString)

	return md
}

func assertItemOwners(t *testing.T, pool *pgxpool.Pool, want []string) {
	t.Helper()

	var got []string
	if err := pool.QueryRow(t.Context(), `SELECT array_agg(owner ORDER BY id) FROM items`).
		Scan(&got); err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(got, want) {
		t.Fatalf("stored owners = %v, want %v", got, want)
	}
}

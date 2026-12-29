package controller_test

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/nhost/nhost/services/constellation/controller"
	"github.com/nhost/nhost/services/constellation/internal/lib/testdb"
	"github.com/nhost/nhost/services/constellation/metadata"
)

func selectLimitMutationMetadata(url string) *metadata.Metadata {
	items := metadata.TableMetadata{Table: metadata.TableSource{Schema: "public", Name: "items"}}

	functions := []metadata.FunctionMetadata{
		{Function: metadata.FunctionSource{Schema: "public", Name: "record_call"}},
		{Function: metadata.FunctionSource{Schema: "public", Name: "record_one"}},
	}
	for _, tc := range []struct {
		role  string
		limit *int
	}{
		{"uncapped", nil}, {"capped", new(1)}, {"zero", new(0)},
	} {
		items.SelectPermissions = append(items.SelectPermissions, metadata.SelectPermission{
			Role: tc.role, Permission: metadata.SelectPermissionConfig{
				Columns: []string{"name"}, Limit: tc.limit,
			},
		})
		for i := range functions {
			functions[i].Permissions = append(
				functions[i].Permissions, metadata.FunctionPermission{Role: tc.role},
			)
		}
	}

	return &metadata.Metadata{Databases: []metadata.DatabaseMetadata{
		{
			Name: "default",
			Kind: "postgres",
			Configuration: metadata.DatabaseConfiguration{
				ConnectionInfo: metadata.DatabaseConnectionInfo{
					DatabaseURL: metadata.EnvString(url),
				},
			},
			Tables:    []metadata.TableMetadata{items},
			Functions: functions,
		},
	}}
}

const (
	recordCallMutation = `mutation($tag:String!) {
		result:record_call(args:{tag:$tag}, where:{name:{_neq:"hidden"}}, order_by:{name:asc}) { name }
	}`
	recordOneMutation = `mutation($tag:String!) { result:record_one(args:{tag:$tag}) { name } }`
)

//nolint:paralleltest,tparallel // Share one PostgreSQL database and controller across the role matrix.
func TestSelectRowLimitFunctionMutation(t *testing.T) {
	t.Parallel()

	db := testdb.NewPostgres(t, `
		CREATE TABLE items (name text primary key);
		INSERT INTO items VALUES ('a'), ('b');
		CREATE TABLE calls (tag text);
		CREATE FUNCTION record_call(tag text) RETURNS SETOF items LANGUAGE plpgsql VOLATILE AS $$
		BEGIN
			IF tag = 'fail' THEN RAISE EXCEPTION 'mutation failed'; END IF;
			INSERT INTO calls VALUES (tag);
			RETURN QUERY SELECT name FROM items;
		END $$;
		CREATE FUNCTION record_one(tag text) RETURNS items LANGUAGE sql VOLATILE AS $$
			INSERT INTO calls VALUES (tag);
			SELECT name FROM items WHERE name = 'a';
		$$;`)
	md := selectLimitMutationMetadata(db.Config().ConnConfig.ConnString())

	ctrl, err := newComputedController(t, md, false)
	if err != nil {
		t.Fatal(err)
	}

	router := newTestRouter(t, ctrl)
	checkCalls := func(t *testing.T, tag string, want int) {
		t.Helper()

		var calls int

		row := db.QueryRow(t.Context(), "SELECT count(*) FROM calls WHERE tag=$1", tag)
		if err := row.Scan(&calls); err != nil {
			t.Fatal(err)
		}

		if calls != want {
			t.Errorf("committed calls for %q = %d, want %d", tag, calls, want)
		}
	}

	// As in Hasura, a cap of 0 never calls the function: it writes nothing,
	// cannot raise, and returns [] (SETOF) or null (single row).
	a, b := map[string]any{"name": "a"}, map[string]any{"name": "b"}
	for _, tc := range []struct {
		tag, role, query string
		want             any
		calls            int
	}{
		{"setof-uncapped", "uncapped", recordCallMutation, []any{a, b}, 1},
		{"setof-capped", "capped", recordCallMutation, []any{a}, 1},
		{"setof-zero", "zero", recordCallMutation, []any{}, 0},
		{"fail", "zero", recordCallMutation, []any{}, 0},
		{"one-uncapped", "uncapped", recordOneMutation, a, 1},
		{"one-capped", "capped", recordOneMutation, a, 1},
		{"one-zero", "zero", recordOneMutation, nil, 0},
	} {
		t.Run(tc.tag, func(t *testing.T) {
			got := nullableOrderByResponse(t, router, tc.role, controller.GraphQLRequest{
				Query: tc.query, Variables: map[string]any{"tag": tc.tag},
			})
			if got.Errors != nil {
				t.Fatalf("unexpected errors: %+v", got.Errors)
			}

			if diff := cmp.Diff(map[string]any{"result": tc.want}, got.Data); diff != "" {
				t.Errorf("mutation result (-want +got):\n%s", diff)
			}

			checkCalls(t, tc.tag, tc.calls)
		})
	}

	got := nullableOrderByResponse(t, router, "capped", controller.GraphQLRequest{Query: `mutation {
		first:record_call(args:{tag:"sibling"}) { name }
		second:record_call(args:{tag:"fail"}) { name }
	}`})
	if got.Errors == nil || got.Data != nil {
		t.Fatalf("wanted mutation failure, got %+v", got)
	}

	checkCalls(t, "sibling", 0)

	invalid := nullableOrderByResponse(
		t,
		router,
		"zero",
		controller.GraphQLRequest{Query: `mutation {
		record_call(args:{tag:"invalid"}, limit:-1) { name }
	}`},
	)
	if invalid.Errors == nil {
		t.Fatal("expected negative limit to fail validation")
	}

	checkCalls(t, "invalid", 0)
}

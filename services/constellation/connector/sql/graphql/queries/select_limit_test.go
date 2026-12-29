package queries_test

import (
	"context"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"errors"
	"log/slog"
	"math"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/jackc/pgx/v5/pgxpool"
	connSQL "github.com/nhost/nhost/services/constellation/connector/sql"
	"github.com/nhost/nhost/services/constellation/connector/sql/graphql/queries"
	"github.com/nhost/nhost/services/constellation/connector/sql/graphql/queries/arguments"
	"github.com/nhost/nhost/services/constellation/connector/sql/graphql/queries/core"
	grouped "github.com/nhost/nhost/services/constellation/connector/sql/graphql/queries/groupedaggregate"
	"github.com/nhost/nhost/services/constellation/connector/sql/graphql/queries/multiplexed"
	"github.com/nhost/nhost/services/constellation/connector/sql/graphql/schema"
	"github.com/nhost/nhost/services/constellation/connector/sql/postgres"
	"github.com/nhost/nhost/services/constellation/internal/lib/testdb"
	"github.com/nhost/nhost/services/constellation/metadata"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

const selectLimitDDL = `
CREATE TABLE limit_groups (id integer primary key, owner text not null);
CREATE TABLE limit_items (id integer primary key, owner text not null, score integer not null);
INSERT INTO limit_groups VALUES (1,'a'),(2,'b');
INSERT INTO limit_items VALUES (1,'a',20),(2,'a',20),(3,'a',10),(4,'b',10),(5,'b',20),(6,'b',30),(7,'c',40);`

const selectLimitPostgresDDL = `
CREATE FUNCTION limit_list() RETURNS SETOF limit_items LANGUAGE sql STABLE
AS $$ SELECT id, owner, score FROM limit_items $$;
CREATE FUNCTION limit_item() RETURNS limit_items LANGUAGE sql STABLE
AS $$ SELECT id, owner, score FROM limit_items WHERE id = 1 $$;
CREATE FUNCTION limit_write() RETURNS SETOF limit_items LANGUAGE sql VOLATILE
AS $$ SELECT id, owner, score FROM limit_items $$;
CREATE FUNCTION limit_group_items(g limit_groups) RETURNS SETOF limit_items LANGUAGE sql STABLE
AS $$ SELECT i.id, i.owner, i.score FROM limit_items i WHERE i.owner = g.owner $$;
CREATE FUNCTION limit_bonus(i limit_items) RETURNS integer LANGUAGE sql STABLE
AS $$ SELECT i.score + 1 $$;
CREATE FUNCTION limit_samples(i limit_items, extra integer) RETURNS SETOF integer LANGUAGE sql STABLE
AS $$ SELECT i.score + n FROM generate_series(1, extra) AS n $$;`

type selectLimitFixture struct {
	roots        queries.Roots
	grouped      *grouped.Ops
	driver       connSQL.Driver
	namespace    string
	postgresPool *pgxpool.Pool
	expected     map[string]map[string]any
}

func newSelectLimitFixture(t *testing.T, kind schema.DBKind) selectLimitFixture {
	t.Helper()

	var (
		driver       connSQL.Driver
		namespace    string
		postgresPool *pgxpool.Pool
	)
	if kind == schema.KindPostgres {
		postgresPool = testdb.NewPostgres(t, selectLimitDDL+selectLimitPostgresDDL)

		pgPool, err := postgres.Open(t.Context(), postgresPool.Config().ConnConfig.ConnString())
		if err != nil {
			t.Fatal(err)
		}

		driver = postgres.NewClient(pgPool)
		t.Cleanup(driver.Close)

		namespace = "public"
	} else {
		driver = testdb.NewSQLite(t, selectLimitDDL)
	}

	md := selectLimitMetadata(kind, namespace)

	objects, err := driver.Introspect(t.Context(), md)
	if err != nil {
		t.Fatal(err)
	}

	d := driver.Dialect()
	caps := schema.NewCapabilities(kind, d)
	caps.SupportsComputedTableSelection = d.SupportsFunctions()

	roots, batches, err := queries.BuildRoots(objects, md, d, caps)
	if err != nil {
		t.Fatal(err)
	}

	// Both dialects must return the same rows. Only the SQL goldens use -update.
	var expected map[string]map[string]any
	getData(t, "testdata/TestSelectLimitGoldens/results.json", &expected)

	return selectLimitFixture{
		roots:        roots,
		grouped:      batches,
		driver:       driver,
		namespace:    namespace,
		postgresPool: postgresPool,
		expected:     expected,
	}
}

func selectLimitMetadata(kind schema.DBKind, namespace string) *metadata.DatabaseMetadata {
	items := metadata.TableMetadata{
		Table: metadata.TableSource{Schema: namespace, Name: "limit_items"},
	}
	groups := metadata.TableMetadata{
		Table: metadata.TableSource{Schema: namespace, Name: "limit_groups"},
	}
	using := func(column string) metadata.RelationshipUsing {
		return metadata.RelationshipUsing{ManualConfiguration: &metadata.ManualConfiguration{
			RemoteTable: items.Table, ColumnMapping: map[string]string{column: column},
		}}
	}
	groups.ArrayRelationships = []metadata.ArrayRelationship{{Name: "items", Using: using("owner")}}
	groups.ObjectRelationships = []metadata.ObjectRelationship{{Name: "item", Using: using("id")}}

	groups.InsertPermissions = []metadata.InsertPermission{
		{Role: "writer", Permission: metadata.InsertPermissionConfig{
			Columns: []string{"id", "owner"},
		}},
	}
	for _, tc := range []struct {
		role          string
		items, groups *int
	}{
		{"reader", new(2), nil},
		{"zero", new(0), nil},
		{"zero_aggregate", new(0), nil},
		{"wide", new(math.MaxInt), nil},
		{"writer", new(2), new(0)},
		{"subscriber", new(2), nil},
		{metadata.RoleAdmin, new(0), new(0)},
	} {
		itemPerm := metadata.SelectPermissionConfig{
			Columns: []string{"id", "owner", "score"}, Limit: tc.items, AllowAggregations: true,
		}
		if tc.role == "subscriber" {
			itemPerm.Filter = map[string]any{"owner": map[string]any{"_eq": "X-Hasura-Owner"}}
		}

		groupPerm := metadata.SelectPermissionConfig{
			Columns: []string{"id", "owner"}, Limit: tc.groups, AllowAggregations: true,
		}
		if tc.role == "zero_aggregate" {
			groupPerm.Filter = map[string]any{"_exists": map[string]any{
				"_table": map[string]any{"schema": namespace, "name": "limit_items"},
				"_where": map[string]any{"id": map[string]any{"_eq": 3}},
			}}
		}

		items.SelectPermissions = append(items.SelectPermissions,
			metadata.SelectPermission{Role: tc.role, Permission: itemPerm})
		groups.SelectPermissions = append(groups.SelectPermissions,
			metadata.SelectPermission{Role: tc.role, Permission: groupPerm})
	}

	var functions []metadata.FunctionMetadata
	if kind == schema.KindPostgres {
		addLimitAggregateComputedFields(&items, namespace)

		groups.ComputedFields = []metadata.ComputedField{
			{Name: "computed_items", Definition: metadata.ComputedFieldDefinition{
				Function: metadata.FunctionSource{Schema: namespace, Name: "limit_group_items"},
			}},
		}
		for _, name := range []string{"limit_list", "limit_item", "limit_write"} {
			functions = append(functions, metadata.FunctionMetadata{
				Function:    metadata.FunctionSource{Schema: namespace, Name: name},
				Permissions: []metadata.FunctionPermission{{Role: "reader"}, {Role: "zero"}},
			})
		}
	}

	return &metadata.DatabaseMetadata{
		Kind:      string(kind),
		Tables:    []metadata.TableMetadata{groups, items},
		Functions: functions,
	}
}

//nolint:paralleltest,tparallel // Reuse one database fixture per dialect; the returning case inserts into it.
func TestSelectLimitGoldens(t *testing.T) {
	t.Parallel()

	for _, kind := range []schema.DBKind{schema.KindPostgres, schema.KindSQLite} {
		t.Run(string(kind), func(t *testing.T) {
			fixture := newSelectLimitFixture(t, kind)
			for _, tc := range append(selectLimitCases(kind), selectLimitAggregateCases(kind)...) {
				t.Run(tc.name, func(t *testing.T) {
					if tc.name == "returning" {
						t.Cleanup(func() {
							_, err := fixture.postgresPool.Exec(
								context.WithoutCancel(t.Context()),
								"DELETE FROM limit_groups WHERE id IN (11, 12)",
							)
							if err != nil {
								t.Errorf("restoring limit_groups fixture: %v", err)
							}
						})
					}

					ops := fixture.build(t, tc.query, tc.role, nil)
					fixture.checkOperations(t, ops)
				})
			}

			fixture.checkGrouped(t)
			fixture.checkGroupedAggregates(t, kind)

			if kind == schema.KindPostgres {
				fixture.checkSubscriptions(t)
			}
		})
	}
}

type selectLimitCase struct {
	name, role, query string
}

func selectLimitCases(kind schema.DBKind) []selectLimitCase {
	const (
		order  = `order_by:[{score:desc},{id:asc}]`
		nested = `items(` + order + `) { id }`
	)

	cases := []selectLimitCase{
		{"root_windows", "reader", `{
			omitted:limit_items(` + order + `){id}
			below:limit_items(` + order + `,limit:1){id}
			at:limit_items(` + order + `,limit:2){id}
			above:limit_items(` + order + `,limit:5){id}
			offset_only:limit_items(` + order + `,offset:2){id}
			offset_limit:limit_items(` + order + `,offset:2,limit:8){id}
			user_zero:limit_items(` + order + `,limit:0){id}
		}`},
		{"nested_arrays", "reader", `{ limit_groups(order_by:{id:asc}) { id ` + nested + ` } }`},
		{"zero", "zero", `{
			limit_items { id }
			limit_items_by_pk(id:1) { id }
			limit_groups(order_by:{id:asc}) { id item { id } ` + nested + ` }
		}`},
		{"zero_exemptions", "zero", `{
			filtered:limit_groups(where:{items:{id:{_eq:3}}}) { id }
			ordered:limit_groups(order_by:{item:{id:desc}}) { id }
			limit_items_aggregate { aggregate { count } }
		}`},
		{"admin", metadata.RoleAdmin, `{ limit_items(` + order + `) { id } }`},
		{"arrays_in_aggregate_nodes", "reader", `{
			limit_groups_aggregate(order_by:{id:asc}) { nodes { id ` + nested + ` } }
		}`},
	}
	if kind == schema.KindPostgres {
		cases = append(
			cases,
			selectLimitCase{"distinct", "reader", `{
				limit_items(distinct_on:[owner],order_by:[{owner:asc},{score:desc},{id:asc}]) { id }
			}`},
			selectLimitCase{
				"function",
				"reader",
				`{ limit_list(` + order + `,offset:1,limit:8) { id } }`,
			},
			selectLimitCase{"function_one", "zero", `{ limit_item { id } }`},
			selectLimitCase{"function_one_capped", "reader", `{ limit_item { id } }`},
			selectLimitCase{
				"function_mutation",
				"reader",
				`mutation { limit_write(` + order + `) { id } }`,
			},
			selectLimitCase{
				"function_mutation_zero",
				"zero",
				`mutation { limit_write(` + order + `) { id } }`,
			},
			selectLimitCase{"computed_table", "reader", `{
				limit_groups(order_by:{id:asc}) { id computed_items(` + order + `) { id } }
			}`},
			selectLimitCase{"returning", "writer", `mutation {
				insert_limit_groups(objects:[{id:11,owner:"a"},{id:12,owner:"b"}]) {
					affected_rows returning { id ` + nested + ` }
				}
			}`},
		)
	}

	return cases
}

func (f selectLimitFixture) build(
	t *testing.T,
	query, role string,
	session map[string]any,
) []core.SQLOperation {
	t.Helper()

	doc, err := parser.ParseQuery(&ast.Source{Input: query})
	if err != nil {
		t.Fatal(err)
	}

	ops, buildErr := f.roots.BuildQuery(doc.Operations[0], doc.Fragments, nil, role, session)
	if buildErr != nil {
		t.Fatal(buildErr)
	}

	return ops
}

func (f selectLimitFixture) checkOperations(t *testing.T, ops []core.SQLOperation) {
	t.Helper()

	// Execute typed Go parameters before the golden comparison normalizes them.
	data, err := f.driver.ExecuteOperations(t.Context(), ops, slog.Default())
	if err != nil {
		t.Fatal(err)
	}

	f.checkResult(t, ops, data)
}

func checkSelectLimitOperations(t *testing.T, ops []core.SQLOperation) {
	t.Helper()

	path := filepath.Join("testdata", t.Name()+".json")

	normalize(ops)

	if *updateGolden {
		updateGoldenFile(t, ops, path)
	}

	var want []core.SQLOperation
	getData(t, path, &want)
	normalize(want)

	if diff := cmp.Diff(want, ops, cmpopts.EquateEmpty()); diff != "" {
		t.Errorf("operations (-want +got):\n%s", diff)
	}
}

func (f selectLimitFixture) checkResult(
	t *testing.T,
	ops []core.SQLOperation,
	data map[string]any,
) {
	t.Helper()

	name := filepath.Base(t.Name())

	want, ok := f.expected[name]
	if !ok {
		t.Fatalf("missing expected result for %q", name)
	}

	encoded, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}

	var got map[string]any
	if err := json.Unmarshal(encoded, &got); err != nil {
		t.Fatal(err)
	}

	// Group order is immaterial to stitching; node order must match exactly.
	if groups, ok := got["grouped"]; ok {
		got["grouped"] = sortGroupedAggregateGroups(groups)
	}

	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("data (-want +got):\n%s", diff)
	}

	// Snapshot distinct SQL shapes, not every combination of roles and limits.
	switch name {
	case "root_windows",
		"nested_arrays",
		"grouped_projected",
		"computed_table",
		"function_one",
		"function_mutation",
		"function_mutation_zero",
		"aggregate_root",
		"aggregate_grouped_window",
		"aggregate_grouped_values",
		"aggregate_distinct_nodes",
		"aggregate_expanded",
		"aggregate_grouped_expanded_window",
		"stream_above",
		"aggregate_live":
		checkSelectLimitOperations(t, ops)
	}
}

func (f selectLimitFixture) checkGrouped(t *testing.T) {
	t.Helper()

	_, field, fragments := parseSingleField(
		t,
		`{ limit_items(order_by:[{score:desc},{id:asc}]) { id } }`,
	)
	for _, tc := range []struct {
		name                 string
		skip, matchProjected bool
	}{
		{"grouped", false, false},
		{"grouped_projected", false, true},
		{"grouped_skip", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			op, err := f.grouped.BuildGroupedCollectionSQL(grouped.BuildInput{
				TableSchema:        f.namespace,
				TableName:          "limit_items",
				Field:              field,
				Fragments:          fragments,
				Role:               "reader",
				SkipSelectLimit:    tc.skip,
				MatchProjectedKeys: tc.matchProjected,
				JoinColumnSQLName:  "owner",
				JoinValues:         []any{"a", "b"},
			}, f.roots.Operations[queries.OperationQuery])
			if err != nil {
				t.Fatal(err)
			}

			f.checkOperations(t, []core.SQLOperation{op})
		})
	}
}

func (f selectLimitFixture) checkSubscriptions(t *testing.T) {
	t.Helper()

	for _, tc := range []struct {
		name, role, query string
		cursor            map[string]any
	}{
		{"live", "subscriber", `subscription { limit_items(order_by:[{score:desc},{id:asc}]) { id } }`, nil},
		{"stream_above", "subscriber", `subscription { limit_items_stream(batch_size:5,cursor:[{initial_value:{id:8},ordering:DESC}]) { id } }`, map[string]any{"id": 8}},
		{"stream_below", "subscriber", `subscription { limit_items_stream(batch_size:1,cursor:[{initial_value:{id:8},ordering:DESC}]) { id } }`, map[string]any{"id": 8}},
		{"stream_zero", "zero", `subscription { limit_items_stream(batch_size:5,cursor:[{initial_value:{id:8},ordering:DESC}]) { id } }`, map[string]any{"id": 8}},
		{"stream_nested", "reader", `subscription {
			limit_groups_stream(batch_size:2,cursor:[{initial_value:{id:8},ordering:DESC}]) {
				id items(order_by:[{score:desc},{id:asc}]) { id }
			}
		}`, map[string]any{"id": 8}},
		{"function_live", "reader", `subscription { limit_list(order_by:[{score:desc},{id:asc}]) { id } }`, nil},
		{"aggregate_live", "subscriber", `subscription {
			limit_items_aggregate(order_by:[{score:desc},{id:asc}]) { aggregate { count sum { score } } nodes { id } }
		}`, nil},
		{"aggregate_function_live", "reader", `subscription {
			limit_list_aggregate(order_by:[{score:desc},{id:asc}]) { aggregate { count sum { score } } nodes { id } }
		}`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ops := f.build(t, tc.query, tc.role, map[string]any{
				"x-hasura-owner": core.SessionVarValue{Name: "x-hasura-owner"},
			})
			params := multiplexed.PrepareParams([]string{"sub-a", "sub-b"}, map[string][]any{
				"x-hasura-owner": {"a", "b"},
			}, tc.cursor)

			results, err := f.driver.ExecuteMultiplexedOperation(t.Context(), ops[0].SQL,
				append(params, ops[0].Parameters...), slog.Default())
			if err != nil {
				t.Fatal(err)
			}

			data := make(map[string]any, len(results))
			for _, row := range results {
				data[row.SubscriptionID] = jsontext.Value(row.Data)
			}

			f.checkResult(t, ops, data)
		})
	}

	t.Run("invalid_batch_size_with_zero_cap", func(t *testing.T) {
		doc, err := parser.ParseQuery(&ast.Source{Input: `subscription {
			limit_items_stream(batch_size:0,cursor:[{initial_value:{id:0}}]) { id }
		}`})
		if err != nil {
			t.Fatal(err)
		}

		_, buildErr := f.roots.BuildQuery(doc.Operations[0], nil, nil, "zero", nil)
		if !errors.Is(buildErr, arguments.ErrInvalidArgument) {
			t.Fatalf("expected invalid batch size with zero cap, got %v", buildErr)
		}
	})
}

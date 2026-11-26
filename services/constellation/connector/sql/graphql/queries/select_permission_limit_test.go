package queries_test

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"

	"github.com/nhost/nhost/services/constellation/connector/sql/graphql/queries"
	"github.com/nhost/nhost/services/constellation/connector/sql/graphql/queries/core"
	"github.com/nhost/nhost/services/constellation/connector/sql/graphql/queries/dialect"
	groupedaggdispatch "github.com/nhost/nhost/services/constellation/connector/sql/graphql/queries/groupedaggregate"
	"github.com/nhost/nhost/services/constellation/connector/sql/graphql/schema"
	"github.com/nhost/nhost/services/constellation/connector/sql/postgres"
	"github.com/nhost/nhost/services/constellation/internal/lib/testdb"
	"github.com/nhost/nhost/services/constellation/metadata"
)

const selectLimitDDL = `
CREATE TABLE authors (id int4 PRIMARY KEY, name text NOT NULL);
CREATE TABLE books (
	id int4 PRIMARY KEY,
	author_id int4 NOT NULL REFERENCES authors(id),
	title text NOT NULL
);
INSERT INTO authors VALUES (1, 'first'), (2, 'second');
INSERT INTO books VALUES
	(1, 1, 'a'), (2, 1, 'b'), (3, 1, 'c'), (4, 1, 'd'), (5, 1, 'e'),
	(6, 2, 'f'), (7, 2, 'g'), (8, 2, 'h');
`

func selectLimitMetadata() *metadata.DatabaseMetadata {
	limit := func(v int) *int { return &v }

	bookPermission := func(role string, cap *int) metadata.SelectPermission {
		return metadata.SelectPermission{
			Role: role,
			Permission: metadata.SelectPermissionConfig{
				Columns:           []string{"id", "author_id", "title"},
				Filter:            map[string]any{},
				Limit:             cap,
				AllowAggregations: true,
			},
		}
	}

	authorPermission := func(role string) metadata.SelectPermission {
		return metadata.SelectPermission{
			Role: role,
			Permission: metadata.SelectPermissionConfig{
				Columns: []string{"id", "name"},
				Filter:  map[string]any{},
			},
		}
	}

	return &metadata.DatabaseMetadata{
		Name: "default",
		Kind: "postgres",
		Tables: []metadata.TableMetadata{
			{
				Table: metadata.TableSource{Schema: "public", Name: "authors"},
				ArrayRelationships: []metadata.ArrayRelationship{
					{Name: "books", Using: metadata.RelationshipUsing{
						ForeignKeyConstraint: &metadata.ForeignKeyConstraint{
							Table:   metadata.TableSource{Schema: "public", Name: "books"},
							Columns: []string{"author_id"},
						},
					}},
				},
				SelectPermissions: []metadata.SelectPermission{
					authorPermission("reader"),
					authorPermission("blocked"),
					authorPermission("uncapped"),
				},
			},
			{
				Table: metadata.TableSource{Schema: "public", Name: "books"},
				ObjectRelationships: []metadata.ObjectRelationship{
					{
						Name:  "author",
						Using: metadata.RelationshipUsing{ForeignKeyColumns: []string{"author_id"}},
					},
				},
				SelectPermissions: []metadata.SelectPermission{
					bookPermission("reader", limit(2)),
					bookPermission("blocked", limit(0)),
					bookPermission("uncapped", nil),
				},
			},
		},
	}
}

func selectLimitRoots(t *testing.T) (queries.Roots, *pgxpool.Pool) {
	t.Helper()

	roots, _, pool := selectLimitFixture(t)

	return roots, pool
}

func selectLimitFixture(t *testing.T) (queries.Roots, *groupedaggdispatch.Ops, *pgxpool.Pool) {
	t.Helper()

	pool := testdb.NewPostgres(t, selectLimitDDL)
	md := selectLimitMetadata()

	pgPool, err := postgres.Open(t.Context(), pool.Config().ConnConfig.ConnString())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	client := postgres.NewClient(pgPool)
	t.Cleanup(client.Close)

	objects, err := client.Introspect(t.Context(), md)
	if err != nil {
		t.Fatalf("Introspect: %v", err)
	}

	d := dialect.NewPostgresDialect()

	roots, ops, err := queries.BuildRoots(
		objects, md, d, schema.NewCapabilities(schema.KindPostgres, d),
	)
	if err != nil {
		t.Fatalf("BuildRoots: %v", err)
	}

	return roots, ops, pool
}

func selectLimitOperation(
	t *testing.T, roots queries.Roots, role, query string,
) core.SQLOperation {
	t.Helper()

	doc, err := parser.ParseQuery(&ast.Source{Input: query})
	if err != nil {
		t.Fatalf("ParseQuery: %v", err)
	}

	ops, err := roots.BuildQuery(doc.Operations[0], doc.Fragments, nil, role, nil)
	if err != nil {
		t.Fatalf("BuildQuery: %v", err)
	}

	if len(ops) != 1 {
		t.Fatalf("operations = %d, want 1", len(ops))
	}

	return ops[0]
}

// TestSelectPermissionLimitExecution runs real queries against PostgreSQL and
// checks that a role's select-permission limit caps every kind of selection:
// root collections (with and without user limit/offset), array relationships
// per parent row, and aggregates. Single-row selections and uncapped roles
// are unaffected.
func TestSelectPermissionLimitExecution(t *testing.T) {
	t.Parallel()

	roots, pool := selectLimitRoots(t)

	tests := []struct {
		name  string
		role  string
		query string
		want  string
	}{
		{
			name:  "root collection is capped",
			role:  "reader",
			query: `query { books(order_by: {id: asc}) { id } }`,
			want:  `[{"id":1},{"id":2}]`,
		},
		{
			name:  "smaller user limit wins",
			role:  "reader",
			query: `query { books(limit: 1, order_by: {id: asc}) { id } }`,
			want:  `[{"id":1}]`,
		},
		{
			name:  "larger user limit is lowered",
			role:  "reader",
			query: `query { books(limit: 50, order_by: {id: asc}) { id } }`,
			want:  `[{"id":1},{"id":2}]`,
		},
		{
			name:  "cap applies after offset",
			role:  "reader",
			query: `query { books(offset: 3, order_by: {id: asc}) { id } }`,
			want:  `[{"id":4},{"id":5}]`,
		},
		{
			name: "array relationship is capped per parent",
			role: "reader",
			query: `query { authors(order_by: {id: asc}) {
				id books(order_by: {id: asc}) { id }
			} }`,
			want: `[{"books":[{"id":1},{"id":2}],"id":1},{"books":[{"id":6},{"id":7}],"id":2}]`,
		},
		{
			name:  "aggregate counts only capped rows",
			role:  "reader",
			query: `query { books_aggregate { aggregate { count } } }`,
			want:  `{"aggregate":{"count":2}}`,
		},
		{
			name:  "by_pk is unaffected",
			role:  "reader",
			query: `query { books_by_pk(id: 7) { id } }`,
			want:  `{"id":7}`,
		},
		{
			name:  "zero limit returns no rows",
			role:  "blocked",
			query: `query { books(order_by: {id: asc}) { id } }`,
			want:  `[]`,
		},
		{
			name:  "role without a limit is uncapped",
			role:  "uncapped",
			query: `query { books_aggregate { aggregate { count } } }`,
			want:  `{"aggregate":{"count":8}}`,
		},
		{
			name:  "admin is uncapped",
			role:  metadata.RoleAdmin,
			query: `query { books_aggregate { aggregate { count } } }`,
			want:  `{"aggregate":{"count":8}}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			op := selectLimitOperation(t, roots, tt.role, tt.query)

			var raw []byte
			if err := pool.QueryRow(t.Context(), op.SQL, op.Parameters...).Scan(&raw); err != nil {
				t.Fatalf("SQL: %v\n%s", err, op.SQL)
			}

			var got, want any
			if err := json.Unmarshal(raw, &got); err != nil {
				t.Fatalf("Unmarshal result: %v", err)
			}

			if err := json.Unmarshal([]byte(tt.want), &want); err != nil {
				t.Fatalf("Unmarshal want: %v", err)
			}

			if diff := cmp.Diff(want, got); diff != "" {
				t.Errorf("result (-want +got):\n%s\nSQL: %s", diff, op.SQL)
			}
		})
	}
}

// TestSelectPermissionLimitStreamBatch checks that a stream subscription's
// batch never exceeds the role's select-permission limit, while a smaller
// batch_size is kept.
func TestSelectPermissionLimitStreamBatch(t *testing.T) {
	t.Parallel()

	roots, _ := selectLimitRoots(t)

	tests := []struct {
		name      string
		role      string
		batchSize int
		wantLimit string
	}{
		{
			name:      "batch above the cap is lowered",
			role:      "reader",
			batchSize: 10,
			wantLimit: "LIMIT 2)",
		},
		{name: "batch below the cap is kept", role: "reader", batchSize: 1, wantLimit: "LIMIT 1)"},
		{
			name:      "uncapped role keeps its batch",
			role:      "uncapped",
			batchSize: 10,
			wantLimit: "LIMIT 10)",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			query := `subscription { books_stream(batch_size: ` + strconv.Itoa(tt.batchSize) +
				`, cursor: {initial_value: {id: 0}}) { id } }`

			op := selectLimitOperation(t, roots, tt.role, query)
			if !strings.Contains(op.SQL, tt.wantLimit) {
				t.Errorf("stream SQL does not contain %q:\n%s", tt.wantLimit, op.SQL)
			}
		})
	}
}

// TestSelectPermissionLimitGroupedCollection checks the batched collection
// used by cross-database array relationships: the target role's limit applies
// to each parent key on its own, not to the batch as a whole.
func TestSelectPermissionLimitGroupedCollection(t *testing.T) {
	t.Parallel()

	roots, ops, pool := selectLimitFixture(t)

	_, field, fragments := parseSingleField(t, `query { books(order_by: {id: asc}) { id } }`)

	built, err := ops.BuildGroupedCollectionSQL(groupedaggdispatch.BuildInput{
		TableSchema: "public", TableName: "books", Field: field,
		Fragments: fragments, Role: "reader", JoinColumns: []string{"author_id"},
		JoinTuples: [][]any{{int32(1)}, {int32(2)}},
	}, roots.Operations[queries.OperationQuery])
	if err != nil {
		t.Fatalf("BuildGroupedCollectionSQL: %v", err)
	}

	rows, err := pool.Query(t.Context(), built.SQL, built.Parameters...)
	if err != nil {
		t.Fatalf("SQL: %v\n%s", err, built.SQL)
	}
	defer rows.Close()

	var ids []float64

	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			t.Fatalf("Scan: %v", err)
		}

		var value any
		if err := json.Unmarshal(raw, &value); err != nil {
			t.Fatalf("Unmarshal: %v", err)
		}

		ids = append(ids, collectIDs(value)...)
	}

	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}

	slices.Sort(ids)

	if diff := cmp.Diff([]float64{1, 2, 6, 7}, ids); diff != "" {
		t.Errorf("book ids (-want +got):\n%s\nSQL: %s", diff, built.SQL)
	}
}

// collectIDs returns every "id" value found anywhere in a decoded JSON value.
func collectIDs(value any) []float64 {
	var ids []float64

	switch v := value.(type) {
	case map[string]any:
		for key, child := range v {
			if id, ok := child.(float64); ok && key == "id" {
				ids = append(ids, id)

				continue
			}

			ids = append(ids, collectIDs(child)...)
		}
	case []any:
		for _, child := range v {
			ids = append(ids, collectIDs(child)...)
		}
	}

	return ids
}

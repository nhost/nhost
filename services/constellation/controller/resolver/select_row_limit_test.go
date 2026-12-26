package resolver_test

import (
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/nhost/nhost/services/constellation/connector"
	"github.com/nhost/nhost/services/constellation/connector/groupedaggregate"
	connectormock "github.com/nhost/nhost/services/constellation/connector/mock"
	"github.com/nhost/nhost/services/constellation/connector/sql/sqlite"
	"github.com/nhost/nhost/services/constellation/controller/planner"
	"github.com/nhost/nhost/services/constellation/controller/resolver"
	resolvermock "github.com/nhost/nhost/services/constellation/controller/resolver/mock"
	"github.com/nhost/nhost/services/constellation/internal/jsonpath"
	"github.com/nhost/nhost/services/constellation/internal/lib/testdb"
	"github.com/nhost/nhost/services/constellation/metadata"
	"github.com/vektah/gqlparser/v2/ast"
	"go.uber.org/mock/gomock"
)

type rowLimitedCollectionConnector struct {
	connector.Connector
	*resolvermock.MockgroupedCollectionExecutor
	*resolvermock.MockselectRowLimiter
}

// The controller tests check the stitched rows. Here we check which operation
// reaches the target and which bounds it applies to the distinct parent keys.
func TestResolvePlannedSelectRowLimitRouting(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name, route      string
		keys             []any
		array, capped    bool
		negative, nonSQL bool
		wantTuples       [][]any
		wantErr          error
	}{
		{
			name: "capped array without modifiers", route: "grouped", keys: []any{"a", "b"},
			array: true, capped: true, wantTuples: [][]any{{"a"}, {"b"}},
		},
		{
			name: "capped array with one effective key", route: "grouped", keys: []any{"a", "a", nil},
			array: true, capped: true, wantTuples: [][]any{{"a"}},
		},
		{name: "uncapped array", route: "ordinary", keys: []any{"a", "b"}, array: true},
		{
			name: "capped array with negative offset", route: "ordinary", keys: []any{"a", "b"},
			array: true, capped: true, negative: true, wantErr: io.ErrUnexpectedEOF,
		},
		{
			name: "capped object with one key", route: "grouped", keys: []any{"a"},
			capped: true, wantTuples: [][]any{{"a"}},
		},
		{
			name: "capped object with many keys", route: "grouped", keys: []any{"a", "b", "a", nil},
			capped: true, wantTuples: [][]any{{"a"}, {"b"}},
		},
		{name: "uncapped object", route: "ordinary", keys: []any{"a", "b"}},
		{name: "only null keys", route: "none", keys: []any{nil, nil}, capped: true},
		{name: "non-SQL target", route: "ordinary", keys: []any{"a", "b"}, nonSQL: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			m := gomock.NewController(t)
			base := connectormock.NewMockConnector(m)
			executor := resolvermock.NewMockgroupedCollectionExecutor(m)
			limiter := resolvermock.NewMockselectRowLimiter(m)

			if !tt.nonSQL && tt.route != "none" {
				base.EXPECT().GetSchema().Return(nil, nil)

				if !tt.negative {
					limiter.EXPECT().HasSelectRowLimit("public", "kids", "reader").Return(tt.capped)
				}
			}

			switch tt.route {
			case "grouped":
				match := gomock.Cond(func(req groupedaggregate.Request) bool {
					return req.SkipSelectLimit == !tt.array && req.MatchProjectedKeys == tt.array &&
						req.TableSchema == "public" && req.TableName == "kids" &&
						req.Field.Name == "custom_root" && req.JoinColumnSQLName == "target_id" &&
						cmp.Equal(tt.wantTuples, req.JoinTuples)
				})
				executor.EXPECT().
					ExecuteGroupedCollection(gomock.Any(), match, "reader", nil, gomock.Any())
			case "ordinary":
				base.EXPECT().Execute(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(),
					"reader", nil, gomock.Any()).Return(nil, tt.wantErr)
			}

			parents := make([]any, len(tt.keys))
			for i, key := range tt.keys {
				parents[i] = map[string]any{"key": key}
			}

			r := resolver.New(map[string]connector.Connector{
				"target": rowLimitedCollectionConnector{base, executor, limiter},
			})

			err := r.ResolvePlanned(t.Context(), map[string]any{"parents": parents},
				selectRowLimitPlan(tt.array, tt.negative, tt.nonSQL),
				nil, func(_, _ string) string { return "custom_root" },
				map[string]any{"offset": -1}, "reader", nil, slog.Default(),
			)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("ResolvePlanned: got %v, want %v", err, tt.wantErr)
			}
		})
	}
}

func TestResolvePlannedSelectRowLimitJSONKeys(t *testing.T) {
	t.Parallel()

	path := testdb.SQLitePath(t, `CREATE TABLE kids (target_id JSON, name text primary key);
		INSERT INTO kids VALUES (1,'number'),('"1"','string');`)
	logger := slog.New(slog.DiscardHandler)

	target, err := sqlite.New(t.Context(), path, &metadata.DatabaseMetadata{
		Name: "target", Kind: "sqlite", Tables: []metadata.TableMetadata{{
			Table: metadata.TableSource{Name: "kids"},
			Configuration: metadata.TableConfiguration{
				CustomName: "Kid", CustomRootFields: metadata.CustomRootFields{Select: "kids"},
			},
			SelectPermissions: []metadata.SelectPermission{{
				Role: "reader", Permission: metadata.SelectPermissionConfig{
					Columns: []string{"target_id", "name"}, Limit: new(1), Filter: map[string]any{},
				},
			}},
		}},
	}, nil, logger)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(target.Close)
	r := resolver.New(map[string]connector.Connector{"target": target})
	plan := selectRowLimitPlan(true, false, false)
	plan.RemoteQueries[0].TargetTableSchema = ""

	results := map[string]any{"parents": []any{
		map[string]any{
			"key": float64(1),
		},
		map[string]any{"key": "team-eng"},
		map[string]any{"key": "1"},
	}}
	if err := r.ResolvePlanned(
		t.Context(),
		results,
		plan,
		nil,
		nil,
		nil,
		"reader",
		nil,
		logger,
	); err != nil {
		t.Fatal(err)
	}

	want := map[string]any{"parents": []any{
		map[string]any{"related": []any{map[string]any{"name": "number"}}},
		map[string]any{"related": []any{}},
		map[string]any{"related": []any{map[string]any{"name": "string"}}},
	}}
	if diff := cmp.Diff(want, results); diff != "" {
		t.Errorf("results (-want +got):\n%s", diff)
	}
}

func selectRowLimitPlan(array, negative, nonSQL bool) *planner.QueryPlan {
	plan := &planner.RemoteQueryPlan{
		SourcePath: jsonpath.Parse("parents"), SourceNamePath: jsonpath.Parse("parents"),
		TargetConnector: "target", TargetTableSchema: "public", TargetTable: "kids",
		JoinMapping: map[string]string{"key": "target_id"},
		OutputField: "related", IsArray: array, ResolverType: planner.ResolverKindDatabase,
		SourcePhantomFields: &planner.PhantomFieldSpec{Fields: []string{"key"}},
		Selection: &ast.Field{Name: "kids", Alias: "related", SelectionSet: ast.SelectionSet{
			&ast.Field{Name: "name"},
		}},
	}
	if negative {
		plan.Selection.Arguments = ast.ArgumentList{{
			Name: "offset", Value: &ast.Value{Kind: ast.Variable, Raw: "offset"},
		}}
	}

	if nonSQL {
		plan.ResolverType = planner.ResolverKindSchema
		plan.LHSFields = []string{"key"}
		plan.RemoteFieldPath = []planner.RemoteFieldPathEntry{{
			FieldName: "kids", Arguments: map[string]string{"search": "$key"},
		}}
		plan.Selection.Arguments = ast.ArgumentList{
			{Name: "limit", Value: &ast.Value{Kind: ast.IntValue, Raw: "2"}},
		}
	}

	return &planner.QueryPlan{RemoteQueries: []*planner.RemoteQueryPlan{plan}}
}

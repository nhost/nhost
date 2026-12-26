package sql

import (
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/nhost/nhost/services/constellation/connector/sql/graphql/queries"
	"github.com/nhost/nhost/services/constellation/connector/sql/graphql/queries/dialect"
	"github.com/nhost/nhost/services/constellation/connector/sql/graphql/schema"
	"github.com/nhost/nhost/services/constellation/connector/sql/introspection"
	"github.com/nhost/nhost/services/constellation/metadata"
)

func TestReconcileMetadata_SelectRootAllowlistsPreserveComputedGrantIndex(t *testing.T) {
	t.Parallel()

	objects := makeObjects()
	input := &metadata.DatabaseMetadata{
		Name: "default", Kind: "postgres",
		Tables: []metadata.TableMetadata{{
			Table: metadata.TableSource{Schema: "public", Name: "users"},
			SelectPermissions: []metadata.SelectPermission{
				{
					Role: "grant",
					Permission: metadata.SelectPermissionConfig{
						Columns:        []string{"id"},
						ComputedFields: []string{"stale"},
						QueryRootFields: new(
							[]string{"select", "select_aggregate"},
						),
						Limit: new(-1),
					},
				},
				{
					Role: "filter",
					Permission: metadata.SelectPermissionConfig{
						Columns: []string{"id"},
						Filter:  map[string]any{"stale": map[string]any{"_eq": "value"}},
					},
				},
				{
					Role:       "healthy",
					Permission: metadata.SelectPermissionConfig{Columns: []string{"id"}},
				},
			},
		}},
	}
	inc := metadata.NewInconsistencies()
	effective := reconcileMetadata(t.Context(), nil, inc, input, objects)
	dial := dialect.NewPostgresDialect()

	caps := schema.NewCapabilities(schema.KindPostgres, dial)
	if _, _, err := queries.BuildRoots(objects, effective, dial, caps); err != nil {
		t.Errorf("reconciled source must still build its roots: %v", err)
	}

	if diff := cmp.Diff(
		input.Tables[0].SelectPermissions[2:],
		effective.Tables[0].SelectPermissions,
	); diff != "" {
		t.Errorf("surviving permissions (-want +got):\n%s", diff)
	}

	records := inc.Snapshot()

	names := make([]string, 0, len(records))
	for _, record := range records {
		if record.Kind != "select_permission" || !strings.Contains(record.Reason, `"stale"`) {
			t.Errorf(
				"want a select permission inconsistency about the stale computed field: %+v",
				record,
			)
		}

		names = append(names, record.Name)
	}

	slices.Sort(names)

	if diff := cmp.Diff([]string{"public.users.filter", "public.users.grant"}, names); diff != "" {
		t.Errorf("inconsistent permissions (-want +got):\n%s", diff)
	}
}

func TestReconcileMetadata_SelectPermissionLimits(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		kind   string
		schema string
		name   string
	}{
		{"postgres", "public", "public.items."},
		{"sqlite", "", "items."},
	} {
		t.Run(tt.kind, func(t *testing.T) {
			t.Parallel()

			const malformed = "limit: expected an integer or null, got boolean"

			permissions := []metadata.SelectPermission{
				{Role: "negative", Permission: metadata.SelectPermissionConfig{Limit: new(-1)}},
				{
					Role:       "malformed",
					Permission: metadata.SelectPermissionConfig{InvalidLimit: malformed},
				},
				{
					Role: "reader",
					Permission: metadata.SelectPermissionConfig{
						Columns: []string{"id"},
						Limit:   new(10),
					},
				},
				{
					Role: "empty",
					Permission: metadata.SelectPermissionConfig{
						Columns: []string{"id"},
						Limit:   new(0),
					},
				},
				{
					Role:       "uncapped",
					Permission: metadata.SelectPermissionConfig{Columns: []string{"id"}},
				},
				{
					Role:       metadata.RoleAdmin,
					Permission: metadata.SelectPermissionConfig{Limit: new(-1)},
				},
			}
			input := &metadata.DatabaseMetadata{
				Name: "default", Kind: tt.kind,
				Tables: []metadata.TableMetadata{{
					Table:             metadata.TableSource{Schema: tt.schema, Name: "items"},
					SelectPermissions: slices.Clone(permissions),
				}},
			}
			objects := makeObjects(withTable(tt.schema, "items", "id"))
			inc := metadata.NewInconsistencies()

			got := reconcileMetadata(t.Context(), nil, inc, input, objects)
			if len(got.Tables) != 1 {
				t.Fatalf("got %d tables; want to keep items", len(got.Tables))
			}

			if diff := cmp.Diff(permissions[2:], got.Tables[0].SelectPermissions); diff != "" {
				t.Errorf("surviving permissions (-want +got):\n%s", diff)
			}

			if diff := cmp.Diff(permissions, input.Tables[0].SelectPermissions); diff != "" {
				t.Errorf("reconciliation mutated input (-want +got):\n%s", diff)
			}

			records := inc.Snapshot()
			names := make([]string, 0, len(records))

			reasons := make([]string, 0, len(records))
			for _, record := range records {
				if record.Kind != "select_permission" || record.Source != "default" {
					t.Errorf("unexpected inconsistency: %+v", record)
				}

				names = append(names, record.Name)
				reasons = append(reasons, record.Reason)
			}

			if diff := cmp.Diff(
				[]string{tt.name + "negative", tt.name + "malformed"},
				names,
			); diff != "" {
				t.Errorf("inconsistent permissions (-want +got):\n%s", diff)
			}

			if diff := cmp.Diff(
				[]string{"limit: unexpected negative value", malformed},
				reasons,
			); diff != "" {
				t.Errorf("reasons (-want +got):\n%s", diff)
			}
		})
	}
}

func TestReconcileMetadata_SelectRootAllowlists(t *testing.T) {
	t.Parallel()

	byPK := new([]string{"select", "select_by_pk"})
	aggregate := new([]string{"select", "select_aggregate"})
	compositePK := []string{"id", "name"}

	tests := []struct {
		name           string
		role           string
		primaryKeys    []string
		columns        []string
		query          *[]string
		subscription   *[]string
		allowAggregate bool
		wantColumns    []string
		wantReason     string
	}{
		{
			"missing PK column",
			"reader",
			compositePK,
			[]string{"id"},
			byPK,
			nil,
			false,
			nil,
			`cannot select primary key column "name"`,
		},
		{
			"no PK",
			"reader",
			nil,
			[]string{"*"},
			nil,
			byPK,
			false,
			nil,
			"the table has no primary key",
		},
		{
			"query aggregate disabled",
			"reader",
			compositePK,
			[]string{"id"},
			aggregate,
			nil,
			false,
			nil,
			`requires "allow_aggregations" to be true`,
		},
		{
			"subscription aggregate disabled",
			"reader",
			compositePK,
			[]string{"id"},
			nil,
			aggregate,
			false,
			nil,
			`requires "allow_aggregations" to be true`,
		},
		{
			"wildcard columns",
			"reader",
			compositePK,
			[]string{"*"},
			byPK,
			byPK,
			false,
			[]string{"id", "name"},
			"",
		},
		{
			"all PK columns and aggregates",
			"reader",
			compositePK,
			compositePK,
			byPK,
			aggregate,
			true,
			compositePK,
			"",
		},
		{"implicit roots", "reader", nil, []string{"id"}, nil, nil, false, []string{"id"}, ""},
		{
			"empty roots",
			"reader",
			nil,
			[]string{"id"},
			new([]string{}),
			new([]string{}),
			false,
			[]string{"id"},
			"",
		},
		{
			"admin bypass",
			metadata.RoleAdmin,
			nil,
			[]string{"id"},
			byPK,
			aggregate,
			false,
			[]string{"id"},
			"",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			objects := makeObjects(func(objects *introspection.Objects) {
				objects.Schemas["public"].Tables["users"].PrimaryKeys = tt.primaryKeys
			})
			input := &metadata.DatabaseMetadata{
				Name: "default", Kind: "postgres",
				Tables: []metadata.TableMetadata{{
					Table: metadata.TableSource{Schema: "public", Name: "users"},
					SelectPermissions: []metadata.SelectPermission{{
						Role: tt.role,
						Permission: metadata.SelectPermissionConfig{
							Columns: tt.columns, AllowAggregations: tt.allowAggregate,
							QueryRootFields: tt.query, SubscriptionRootFields: tt.subscription,
						},
					}, {
						Role:       "other",
						Permission: metadata.SelectPermissionConfig{Columns: []string{"name"}},
					}},
				}},
			}
			before := slices.Clone(input.Tables[0].SelectPermissions)
			inc := metadata.NewInconsistencies()

			got := reconcileMetadata(t.Context(), nil, inc, input, objects)
			permissions := got.Tables[0].SelectPermissions

			want := slices.Clone(before)

			want[0].Permission.Columns = tt.wantColumns
			if tt.wantReason != "" {
				want = want[1:]
			}

			if diff := cmp.Diff(want, permissions); diff != "" {
				t.Errorf("permission diff (-want +got):\n%s", diff)
			}

			if diff := cmp.Diff(before, input.Tables[0].SelectPermissions); diff != "" {
				t.Errorf("reconciliation mutated input (-want +got):\n%s", diff)
			}

			records := inc.Snapshot()
			if tt.wantReason == "" {
				if len(records) != 0 {
					t.Errorf("unexpected inconsistencies: %+v", records)
				}

				return
			}

			if len(records) != 1 || records[0].Kind != "select_permission" ||
				records[0].Source != "default" || records[0].Name != "public.users."+tt.role ||
				!strings.Contains(records[0].Reason, tt.wantReason) {
				t.Errorf(
					"inconsistencies = %+v; want select_permission for %s containing %q",
					records,
					tt.role,
					tt.wantReason,
				)
			}
		})
	}
}

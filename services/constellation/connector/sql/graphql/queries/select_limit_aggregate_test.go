package queries_test

import (
	"testing"

	"github.com/nhost/nhost/services/constellation/connector/sql/graphql/queries/core"
	grouped "github.com/nhost/nhost/services/constellation/connector/sql/graphql/queries/groupedaggregate"
	"github.com/nhost/nhost/services/constellation/connector/sql/graphql/schema"
	"github.com/nhost/nhost/services/constellation/metadata"
)

func addLimitAggregateComputedFields(items *metadata.TableMetadata, namespace string) {
	for _, name := range []string{"limit_bonus", "limit_samples"} {
		items.ComputedFields = append(items.ComputedFields, metadata.ComputedField{
			Name: name, Definition: metadata.ComputedFieldDefinition{
				Function: metadata.FunctionSource{Schema: namespace, Name: name},
			},
		})

		for i := range items.SelectPermissions {
			perm := &items.SelectPermissions[i].Permission
			perm.ComputedFields = append(perm.ComputedFields, name)
		}
	}
}

const (
	limitAggregateOrder          = `order_by:[{score:desc},{id:asc}]`
	limitAggregateSelection      = `{ aggregate { count sum { score } } nodes { id } }`
	limitAggregateMixedSelection = `{
		aggregate { count sum { score limit_bonus limit_samples(args:{extra:3}) } }
		nodes { id }
	}`
)

func selectLimitAggregateCases(kind schema.DBKind) []selectLimitCase {
	cases := []selectLimitCase{
		{"aggregate_root", "reader", `{
			all:limit_items_aggregate(` + limitAggregateOrder + `) ` + limitAggregateSelection + `
			below:limit_items_aggregate(` + limitAggregateOrder + `,limit:1) ` + limitAggregateSelection + `
			at:limit_items_aggregate(` + limitAggregateOrder + `,limit:2) ` + limitAggregateSelection + `
			above:limit_items_aggregate(` + limitAggregateOrder + `,limit:5,offset:2) ` + limitAggregateSelection + `
			empty:limit_items_aggregate(` + limitAggregateOrder + `,limit:0) ` + limitAggregateSelection + `
			only_values:limit_items_aggregate { aggregate { count sum { score } } }
		}`},
		{"aggregate_nested", "reader", `{
			limit_groups(order_by:{id:asc}) { id items_aggregate(` + limitAggregateOrder + `) {
				aggregate { count sum { score } }
				...Rows
				... on limit_items_aggregate { sample:nodes { score } other:nodes { id } }
			} }
		}
		fragment Rows on limit_items_aggregate { sample:nodes { id } }`},
		{"aggregate_zero", "zero_aggregate", `{
			filtered:limit_groups(where:{items:{id:{_eq:3}}}) { id }
			ordered:limit_groups(order_by:{items_aggregate:{sum:{score:desc}}}) {
				id items_aggregate ` + limitAggregateSelection + `
			}
			limit_items_aggregate ` + limitAggregateSelection + `
		}`},
	}
	if kind == schema.KindPostgres {
		const distinctWindow = `distinct_on:[owner],order_by:[{owner:desc},{score:desc},{id:asc}]`

		cases = append(cases,
			selectLimitCase{"aggregate_distinct", "reader", `{
				limit_items_aggregate(` + distinctWindow + `) ` + limitAggregateSelection + `
			}`},
			selectLimitCase{"aggregate_distinct_nodes", "reader", `{
				limit_items(` + distinctWindow + `) { id }
				limit_items_aggregate(` + distinctWindow + `) { nodes { id } }
				permuted:limit_items_aggregate(
					distinct_on:[owner,score],order_by:[{score:desc_nulls_last},{owner:asc},{id:asc}],offset:1
				) { nodes { id } }
			}`},
			selectLimitCase{"aggregate_function", "reader", `{
				limit_list_aggregate(` + limitAggregateOrder + `,offset:2) ` + limitAggregateSelection + `
			}`},
			selectLimitCase{"aggregate_expanded", "reader", `{
				limit_items_aggregate(` + limitAggregateOrder + `,limit:1) ` + limitAggregateMixedSelection + `
			}`},
		)
	}

	return cases
}

func (f selectLimitFixture) checkGroupedAggregates(t *testing.T, kind schema.DBKind) {
	t.Helper()

	tests := []selectLimitCase{
		{"aggregate_grouped", "reader", groupedLimitQuery("", limitAggregateSelection)},
		{
			"aggregate_grouped_window",
			"reader",
			groupedLimitQuery(",offset:1,limit:3", limitAggregateSelection),
		},
		{
			"aggregate_grouped_below",
			"reader",
			groupedLimitQuery(",offset:1,limit:1", limitAggregateSelection),
		},
		{"aggregate_grouped_zero", "zero", groupedLimitQuery("", limitAggregateSelection)},
		{"aggregate_grouped_values", "reader", groupedLimitQuery("", `{ aggregate { count } }`)},
		{
			"aggregate_grouped_wide_cap",
			"wide",
			groupedLimitQuery(",offset:1", limitAggregateSelection),
		},
	}
	if kind == schema.KindPostgres {
		tests = append(
			tests,
			selectLimitCase{
				"aggregate_grouped_expanded",
				"reader",
				groupedLimitQuery("", limitAggregateMixedSelection),
			},
			selectLimitCase{
				"aggregate_grouped_expanded_window",
				"reader",
				groupedLimitQuery(",offset:1,limit:3", limitAggregateMixedSelection),
			},
			selectLimitCase{
				"aggregate_grouped_expanded_below",
				"reader",
				groupedLimitQuery(",limit:1", limitAggregateMixedSelection),
			},
		)
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f.checkGroupedAggregate(t, tt)
		})
	}
}

func groupedLimitQuery(window, selection string) string {
	return `{ grouped(` + limitAggregateOrder + window + `) ` + selection + ` }`
}

func (f selectLimitFixture) checkGroupedAggregate(t *testing.T, tt selectLimitCase) {
	t.Helper()

	_, field, fragments := parseSingleField(t, tt.query)

	op, err := f.grouped.BuildGroupedAggregateSQL(grouped.BuildInput{
		TableSchema:       f.namespace,
		TableName:         "limit_items",
		Field:             field,
		Fragments:         fragments,
		Role:              tt.role,
		JoinColumnSQLName: "owner",
		JoinValues:        []any{"a", "b", "missing"},
	})
	if err != nil {
		t.Fatal(err)
	}

	f.checkOperations(t, []core.SQLOperation{op})
}

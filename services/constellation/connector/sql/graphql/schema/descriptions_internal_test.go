package schema

import (
	"testing"

	"github.com/nhost/nhost/services/constellation/connector/sql/introspection"
	"github.com/nhost/nhost/services/constellation/metadata"
)

func TestMetadataDescriptions(t *testing.T) {
	t.Parallel()

	md, err := metadata.FromHasuraJSON(
		[]byte(
			`{"version":3,"sources":[{"name":"default","kind":"postgres","configuration":{"connection_info":{"database_url":"postgres://example"}},"tables":[{
 "table":{"schema":"public","name":"items"},
 "configuration":{"comment":"Inventory","custom_root_fields":{"select":"allItems","update_by_pk":{"name":"edit","comment":"Edit an item"}},"column_config":{"title":{"custom_name":"label","comment":"Display label"},"qty":{"comment":"Quantity"}}},
 "array_relationships":[{"name":"related","comment":"Other items","using":{"manual_configuration":{"column_mapping":{"id":"id"},"remote_table":{"schema":"public","name":"items"}}}}]
 }]}]}`,
		),
	)
	if err != nil {
		t.Fatal(err)
	}

	objects := introspection.NewObjects()
	table := &introspection.Table{
		Schema:      "public",
		Name:        "items",
		IsUpdatable: true,
		PrimaryKeys: []string{"id"},
		Columns: []introspection.Column{
			{Name: "id", Type: "uuid"},
			{Name: "title", Type: "text", SupportsMinMax: true, Comment: new("Original")},
			{Name: "qty", Type: "int4", SupportsAgg: true},
		},
	}
	objects.Schemas["public"] = &introspection.Schema{
		Tables: map[string]*introspection.Table{"items": table},
	}

	sch, err := GenerateForRole(
		objects,
		roleAdmin,
		&md.Databases[0],
		Capabilities{Kind: KindPostgres},
	)
	if err != nil {
		t.Fatal(err)
	}

	defs := sch.ToAST().Definitions

	if *table.Columns[1].Comment != "Original" || table.Columns[2].Comment != nil ||
		table.Comment != nil {
		t.Fatal("mutated shared catalog")
	}

	if defs.ForName(*sch.QueryType).Fields.ForName("allItems") == nil {
		t.Fatal("lost shorthand root name")
	}

	items := defs.ForName("items")

	cases := []struct{ name, got, want string }{
		{"table", items.Description, "Inventory"},
		{"column", items.Fields.ForName("label").Description, "Display label"},
		{
			"input",
			defs.ForName("items_set_input").Fields.ForName("label").Description,
			"Display label",
		},
		{
			"max ordering",
			defs.ForName("items_max_order_by").Fields.ForName("label").Description,
			"Display label",
		},
		{
			"min ordering",
			defs.ForName("items_min_order_by").Fields.ForName("label").Description,
			"Display label",
		},
		{
			"avg ordering",
			defs.ForName("items_avg_order_by").Fields.ForName("qty").Description,
			"Quantity",
		},
		{"relationship", items.Fields.ForName("related").Description, "Other items"},
		{
			"root",
			defs.ForName(*sch.MutationType).Fields.ForName("edit").Description,
			"Edit an item",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if tc.got != tc.want {
				t.Errorf("got %q, want %q", tc.got, tc.want)
			}
		})
	}
}

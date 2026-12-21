package remoteschema

import (
	"testing"

	"github.com/nhost/nhost/services/constellation/graph"
)

func TestInheritDescriptionsRootTypes(t *testing.T) {
	t.Parallel()

	upstream, _, err := parseSDL(`
		schema { query: Read mutation: Write subscription: Watch }
		"Queries" type Read {
			"Find item" item("Item ID" id: ID!): String
			other: Query
		}
		type Query { "Not the root" item(id: ID!): String }
		type Write { "Save item" save: String }
		type Watch { "Watch items" changes: String }
	`)
	if err != nil {
		t.Fatal(err)
	}

	role, _, err := parseSDL(`
		type Query { item(id: ID!): String }
		type Mutation { save: String }
		type Subscription { changes: String }
	`)
	if err != nil {
		t.Fatal(err)
	}

	inheritDescriptions(map[string]*graph.Schema{"user": role}, upstream)
	defs := role.ToAST().Definitions
	query := defs.ForName("Query")
	item := query.Fields.ForName("item")

	tests := []struct{ name, got, want string }{
		{"root type", query.Description, "Queries"},
		{"query", item.Description, "Find item"},
		{"argument", item.Arguments.ForName("id").Description, "Item ID"},
		{"mutation", defs.ForName("Mutation").Fields.ForName("save").Description, "Save item"},
		{
			"subscription",
			defs.ForName("Subscription").Fields.ForName("changes").Description,
			"Watch items",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if tt.got != tt.want {
				t.Errorf("got %q, want %q", tt.got, tt.want)
			}
		})
	}
}

func TestInheritDescriptions(t *testing.T) {
	t.Parallel()

	upstream, _, err := parseSDL(`
		type Query {
			"Get logs" logs("Filter" filter: Filter, limit: Int): Row
			"Include deleted rows" rows(includeDeleted: Boolean, "Page size" limit: Int): Row
			"Admin details" config(resolve: Boolean!): String
			hidden: String
		}
		"Result" type Row { "Text" message: String "Private" internal: String }
		input Filter { "Which" level: Level }
		enum Level { "Errors" ERROR DEBUG }
	`)
	if err != nil {
		t.Fatal(err)
	}

	role, _, err := parseSDL(`
		type Query {
			logs(limit: Int, filter: Filter): Row
			rows(offset: Int, limit: Int): Row
			config(resolve: Boolean! @preset(value: false)): String
		}
		type Row { "Public override" message: String }
		input Filter { level: Level }
		enum Level { ERROR }
	`)
	if err != nil {
		t.Fatal(err)
	}

	inheritDescriptions(map[string]*graph.Schema{"user": role}, upstream)
	defs := role.ToAST().Definitions
	query := defs.ForName("Query").Fields

	row := defs.ForName("Row")
	if query.ForName("hidden") != nil || row.Fields.ForName("internal") != nil ||
		len(query.ForName("config").Arguments) != 0 ||
		query.ForName("config").Description != "" ||
		len(defs.ForName("Level").EnumValues) != 1 {
		t.Fatal("restricted elements resurfaced")
	}

	cases := []struct{ name, got, want string }{
		{"reordered arguments", query.ForName("logs").Description, "Get logs"},
		{"argument", query.ForName("logs").Arguments.ForName("filter").Description, "Filter"},
		{"same count but different names", query.ForName("rows").Description, ""},
		{
			"visible argument",
			query.ForName("rows").Arguments.ForName("limit").Description,
			"Page size",
		},
		{"type", row.Description, "Result"},
		{"field", row.Fields.ForName("message").Description, "Public override"},
		{"input", defs.ForName("Filter").Fields.ForName("level").Description, "Which"},
		{"enum", defs.ForName("Level").EnumValues.ForName("ERROR").Description, "Errors"},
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

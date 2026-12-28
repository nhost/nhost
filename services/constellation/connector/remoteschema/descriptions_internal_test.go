package remoteschema

import (
	"testing"

	"github.com/nhost/nhost/services/constellation/graph"
)

func TestInheritDescriptionsRestrictedOptions(t *testing.T) {
	t.Parallel()

	upstream, _, err := parseSDL(`
		type Query {
			"Set filter.includeDeleted" search("Include deleted" filter: Filter, "Page size" limit: Int): String
			"Search groups including deleted users" grouped("All groups" groups: [Group!]!): String
			"Include deleted" custom("All options" filter: Filter): String
			"Use DEBUG" logs("Log level" level: Level): String
			"Use options.level for DEBUG" events(options: Options): String
			"Users and teams" results: [Result!]!
		}
		"Supports includeDeleted" input Filter { "User name" name: String includeDeleted: Boolean group: Group }
		"Group including deleted users" input Group { "Use includeDeleted" filters: [Filter!] }
		"Includes DEBUG" enum Level { "Errors" ERROR DEBUG }
		"All levels" input Options { "Includes DEBUG" level: Level }
		"User or Team" union Result = User | Team
		type User { id: ID! }
		type Team { id: ID! }
	`)
	if err != nil {
		t.Fatal(err)
	}

	role, _, err := parseSDL(`
		type Query {
			search(filter: Filter, limit: Int): String
			grouped(groups: [Group!]!): String
			"Find users" custom("Public filter" filter: Filter): String
			logs(level: Level): String
			events(options: Options): String
			results: [Result!]!
		}
		input Filter { name: String group: Group }
		input Group { filters: [Filter!] }
		enum Level { ERROR }
		input Options { level: Level }
		union Result = User
		type User { id: ID! }
	`)
	if err != nil {
		t.Fatal(err)
	}

	full, _, err := parseSDL(`
		type Query { grouped(groups: [Group!]!): String results: [Result!]! }
		input Group { filters: [Filter!] }
		input Filter { group: Group includeDeleted: Boolean name: String }
		union Result = Team | User
		type User { id: ID! }
		type Team { id: ID! }
	`)
	if err != nil {
		t.Fatal(err)
	}

	// Stale permission metadata can expose the same number of members under other names.
	stale, _, err := parseSDL(`
		type Query { search(filter: Filter): String logs(level: Level): String results: [Result!]! }
		input Filter { name: String includeArchived: Boolean group: Group }
		input Group { filters: [Filter!] }
		enum Level { ERROR TRACE }
		union Result = User | Project
		type User { id: ID! }
		type Project { id: ID! }
	`)
	if err != nil {
		t.Fatal(err)
	}

	inheritDescriptions(
		map[string]*graph.Schema{"user": role, "staff": full, "legacy": stale},
		upstream,
	)
	defs := role.ToAST().Definitions
	query := defs.ForName("Query").Fields
	search := query.ForName("search")
	custom := query.ForName("custom")
	staff := full.ToAST().Definitions
	legacy := stale.ToAST().Definitions

	if defs.ForName("Filter").Fields.ForName("includeDeleted") != nil ||
		len(defs.ForName("Level").EnumValues) != 1 || len(defs.ForName("Result").Types) != 1 {
		t.Fatal("inheritance changed the role's permissions")
	}

	tests := []struct{ name, got, want string }{
		{"field", search.Description, ""},
		{"argument", search.Arguments.ForName("filter").Description, ""},
		{"sibling argument", search.Arguments.ForName("limit").Description, "Page size"},
		{"input type", defs.ForName("Filter").Description, ""},
		{
			"visible input field",
			defs.ForName("Filter").Fields.ForName("name").Description,
			"User name",
		},
		{"recursive input", defs.ForName("Group").Description, ""},
		{"nested list", defs.ForName("Group").Fields.ForName("filters").Description, ""},
		{"parent field", query.ForName("grouped").Description, ""},
		{"field override", custom.Description, "Find users"},
		{"argument override", custom.Arguments.ForName("filter").Description, "Public filter"},
		{"enum", defs.ForName("Level").Description, ""},
		{"visible value", defs.ForName("Level").EnumValues.ForName("ERROR").Description, "Errors"},
		{"enum argument", query.ForName("logs").Arguments.ForName("level").Description, ""},
		{"enum field", query.ForName("logs").Description, ""},
		{"nested enum", defs.ForName("Options").Fields.ForName("level").Description, ""},
		{"nested enum parent", query.ForName("events").Description, ""},
		{"union", defs.ForName("Result").Description, ""},
		{"union result", query.ForName("results").Description, ""},
		{"complete cycle", staff.ForName("Group").Description, "Group including deleted users"},
		{"complete union", staff.ForName("Result").Description, "User or Team"},
		{"renamed input field", legacy.ForName("Filter").Description, ""},
		{"renamed enum value", legacy.ForName("Level").Description, ""},
		{"renamed union member", legacy.ForName("Result").Description, ""},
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
		enum Level { DEBUG ERROR }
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
		query.ForName("config").Description != "" {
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

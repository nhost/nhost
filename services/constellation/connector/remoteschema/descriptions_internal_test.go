package remoteschema

import (
	"testing"

	"github.com/nhost/nhost/services/constellation/graph"
)

func TestInheritDescriptions(t *testing.T) {
	t.Parallel()

	upstream, _, err := parseSDL(
		`type Query { "Get logs" logs("Filter" filter: Filter): Row hidden: String "Admin details" config(resolve: Boolean!): String }
 "Result" type Row { "Text" message: String "Private" internal: String }
 input Filter { "Which" level: Level } enum Level { "Errors" ERROR DEBUG }`,
	)
	if err != nil {
		t.Fatal(err)
	}

	role, _, err := parseSDL(
		`type Query { logs(filter: Filter): Row config(resolve: Boolean! @preset(value: false)): String }
 type Row { "Public override" message: String }
 input Filter { level: Level } enum Level { ERROR }`,
	)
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
		{"query", query.ForName("logs").Description, "Get logs"},
		{"argument", query.ForName("logs").Arguments.ForName("filter").Description, "Filter"},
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

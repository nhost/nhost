package gen

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/nhost/nhost/cli/mcp/graphql"
)

var operationRe = regexp.MustCompile(`^\s*([A-Za-z_]\w*)[(:]`)

// operations returns the top-level field names of the given root type in an SDL.
func operations(schema, rootType string) []string {
	var (
		names  []string
		inside bool
	)

	for line := range strings.SplitSeq(schema, "\n") {
		switch {
		case line == "type "+rootType+" {":
			inside = true
		case inside && line == "}":
			return names
		case inside:
			if m := operationRe.FindStringSubmatch(line); m != nil {
				names = append(names, m[1])
			}
		}
	}

	return names
}

func loadIntrospection(t *testing.T) graphql.ResponseIntrospection {
	t.Helper()

	b, err := os.ReadFile("../../../mcp/graphql/testdata/schema.json")
	if err != nil {
		t.Fatalf("failed to read file: %v", err)
	}

	var introspection graphql.ResponseIntrospection
	if err := json.Unmarshal(b, &introspection); err != nil {
		t.Fatalf("failed to unmarshal json: %v", err)
	}

	return introspection
}

func TestBuildFilter(t *testing.T) {
	t.Parallel()

	introspection := loadIntrospection(t)

	queries := []string{"app", "apps", "config", "organization", "organizations", "regions"}

	tests := []struct {
		name          string
		withMutations bool
		mutations     []string
	}{
		{
			name:          "read only",
			withMutations: false,
			mutations:     nil,
		},
		{
			name:          "with mutations",
			withMutations: true,
			mutations:     []string{"billingDeleteApp", "insertApp", "updateConfig"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			schema := graphql.ParseSchema(introspection, buildFilter(tt.withMutations))

			if diff := cmp.Diff(queries, operations(schema, "Query")); diff != "" {
				t.Errorf("unexpected queries (-want +got):\n%s", diff)
			}

			if diff := cmp.Diff(tt.mutations, operations(schema, "Mutation")); diff != "" {
				t.Errorf("unexpected mutations (-want +got):\n%s", diff)
			}
		})
	}
}

func TestMissingOperations(t *testing.T) {
	t.Parallel()

	introspection := loadIntrospection(t)

	withoutMutations := introspection
	withoutMutations.Data.Schema.MutationType = nil

	tests := []struct {
		name          string
		introspection graphql.ResponseIntrospection
		filter        graphql.Filter
		want          []string
	}{
		{
			name:          "read only filter",
			introspection: introspection,
			filter:        buildFilter(false),
			want:          nil,
		},
		{
			name:          "filter with mutations",
			introspection: introspection,
			filter:        buildFilter(true),
			want:          nil,
		},
		{
			name:          "unknown operations",
			introspection: introspection,
			filter: graphql.Filter{
				AllowQueries: []graphql.Queries{
					{Name: "apps", DisableNesting: true},
					{Name: "doesNotExist", DisableNesting: true},
				},
				AllowMutations: []graphql.Queries{
					{Name: "insertApp", DisableNesting: true},
					{Name: "createProject", DisableNesting: true},
				},
			},
			want: []string{"query doesNotExist", "mutation createProject"},
		},
		{
			name:          "schema without mutations",
			introspection: withoutMutations,
			filter:        buildFilter(true),
			want: []string{
				"mutation updateConfig",
				"mutation insertApp",
				"mutation billingDeleteApp",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := missingOperations(tt.introspection, tt.filter)
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("unexpected missing operations (-want +got):\n%s", diff)
			}
		})
	}
}

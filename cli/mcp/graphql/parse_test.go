package graphql_test

import (
	"encoding/json"
	"flag"
	"os"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/nhost/nhost/internal/lib/graphqlschema"
)

var update = flag.Bool( //nolint:gochecknoglobals // Opt-in golden updates.
	"update",
	false,
	"refresh introspection SDL fixtures",
)

func TestParse(t *testing.T) {
	t.Parallel()

	b, err := os.ReadFile("testdata/schema.json")
	if err != nil {
		t.Fatalf("failed to read file: %v", err)
	}

	var response graphqlschema.ResponseIntrospection
	if err := json.Unmarshal(b, &response); err != nil {
		t.Fatalf("failed to unmarshal json: %v", err)
	}

	cases := []struct {
		name   string
		filter graphqlschema.Options
	}{
		{name: "without_filter", filter: graphqlschema.Options{Summary: new(false)}},
		{
			name: "with_filter",
			filter: graphqlschema.Options{
				Queries:   []string{"app", "apps"},
				Mutations: []string{"updateApp", "updateConfig"},
				Depth:     new(uint(100)),
			},
		},
		{
			name: "with_filter_and_disable_nesting",
			filter: graphqlschema.Options{
				Queries:   []string{"app", "apps"},
				Mutations: []string{"updateApp", "updateConfig"},
				Depth:     new(uint(1)),
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := tc.filter.Render(response)
			if err != nil {
				t.Fatal(err)
			}

			if *update {
				if err := os.WriteFile(
					"testdata/"+tc.name+".graphql",
					[]byte(got),
					0o600,
				); err != nil {
					t.Fatal(err)
				}
			}

			b, err := os.ReadFile("testdata/" + tc.name + ".graphql")
			if err != nil {
				t.Fatalf("failed to read file: %v", err)
			}

			if diff := cmp.Diff(string(b), got); diff != "" {
				t.Errorf("ParseSchema() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

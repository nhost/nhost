package hasura_test

import (
	json "encoding/json/v2"
	"testing"

	"github.com/goccy/go-yaml"
	"github.com/google/go-cmp/cmp"
	"github.com/nhost/nhost/services/constellation/metadata/internal/hasura"
)

func TestRootField(t *testing.T) {
	t.Parallel()

	cases := []struct{ name, yaml, json string }{
		{"name", "byID", `"byID"`},
		{
			"annotated",
			"name: app\ncomment: Fetch a project",
			`{"name":"app","comment":"Fetch a project"}`,
		},
		{"comment only", "comment: Read", `{"comment":"Read"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var field, roundTrip hasura.RootField
			if err := yaml.Unmarshal([]byte(tc.yaml), &field); err != nil {
				t.Fatal(err)
			}

			data, err := json.Marshal(field)
			if err != nil {
				t.Fatal(err)
			}

			if string(data) != tc.json {
				t.Errorf("got %s, want %s", data, tc.json)
			}

			if err := json.Unmarshal(data, &roundTrip); err != nil {
				t.Fatal(err)
			}

			if diff := cmp.Diff(field, roundTrip); diff != "" {
				t.Error(diff)
			}
		})
	}
}

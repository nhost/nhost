package controller

import (
	"testing"

	"github.com/google/go-cmp/cmp"
)

// oauth2ClaimsConfigFixture is an example configuration whose claim is the
// intersection of a user path and a grant path.
const oauth2ClaimsConfigFixture = `[{"key":"project-ids","value":"projectMembers[*].projectID","grantValue":"projects[*].projectID"}]`

func TestOAuth2CustomClaimsConfigFixture(t *testing.T) {
	t.Parallel()

	c, err := NewOAuth2CustomClaims(oauth2ClaimsConfigFixture, nil, "http://graphql/v1/graphql")
	if err != nil {
		t.Fatal(err)
	}

	if c == nil {
		t.Fatal("expected a claimer for the config fixture")
	}

	want := "query GetOAuth2Claims($userId: uuid!, $grantId: uuid!) { " +
		"user(id:$userId) {id projectMembers{projectID }} " +
		"grant: authOauth2Grant(id:$grantId) {id projects{projectID }} }"
	if diff := cmp.Diff(want, c.graphqlQuery); diff != "" {
		t.Fatalf("query (-want +got):\n%s", diff)
	}
}

func TestGraphQLErrorMessages(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		list []any
		want []string
	}{
		{
			name: "messages in order",
			list: []any{
				map[string]any{"message": "first"},
				map[string]any{"message": "second"},
			},
			want: []string{"first", "second"},
		},
		{
			name: "extensions left out",
			list: []any{
				map[string]any{
					"message": "database query error",
					"extensions": map[string]any{
						"internal": map[string]any{"statement": "SELECT secret"},
					},
				},
			},
			want: []string{"database query error"},
		},
		{
			name: "entries without a string message skipped",
			list: []any{
				"text",
				nil,
				map[string]any{"extensions": map[string]any{}},
				map[string]any{"message": float64(1)},
				map[string]any{"message": "kept"},
			},
			want: []string{"kept"},
		},
		{
			name: "capped",
			list: []any{
				map[string]any{"message": "1"},
				map[string]any{"message": "2"},
				map[string]any{"message": "3"},
				map[string]any{"message": "4"},
				map[string]any{"message": "5"},
				map[string]any{"message": "6"},
			},
			want: []string{"1", "2", "3", "4", "5"},
		},
		{
			name: "no messages",
			list: []any{map[string]any{}},
			want: []string{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if diff := cmp.Diff(tt.want, graphQLErrorMessages(tt.list)); diff != "" {
				t.Fatalf("messages (-want +got):\n%s", diff)
			}
		})
	}
}

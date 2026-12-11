package knowledge

import (
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestIdentifiers(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		text string
		want []string
	}{
		{
			name: "bare numbers and list markers",
			text: "OAuth 2 step 1 in 2024 1.",
			want: []string{},
		},
		{
			name: "identifiers and versions",
			text: "INV-2048 X-Hasura-Role oauth2 1.2",
			want: []string{"1.2", "inv-2048", "oauth2", "x-hasura-role"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if diff := cmp.Diff(tt.want, identifiers(tt.text)); diff != "" {
				t.Errorf("unexpected identifiers (-want +got):\n%s", diff)
			}
		})
	}
}

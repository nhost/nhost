package graphqlschema_test

import (
	"testing"

	"github.com/nhost/nhost/internal/lib/graphqlschema"
)

func TestCleanSDL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		line string
		want string
	}{
		{name: "spaces", line: "  ", want: ""},
		{name: "tabs", line: "\t\t", want: ""},
		{name: "empty", line: "", want: ""},
		{name: "indented text", line: "  text", want: "  text"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			input := []byte("  first\n" + tt.line + "\n  last\n")
			want := "  first\n" + tt.want + "\n  last\n"

			if got := string(graphqlschema.CleanSDL(input)); got != want {
				t.Errorf("CleanSDL() = %q, want %q", got, want)
			}
		})
	}
}

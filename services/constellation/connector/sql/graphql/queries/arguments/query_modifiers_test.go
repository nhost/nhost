package arguments_test

import (
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/nhost/nhost/services/constellation/connector/sql/graphql/queries/arguments"
	"github.com/nhost/nhost/services/constellation/connector/sql/graphql/queries/core"
)

func TestOrderBy_WriteSQL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		items []arguments.OrderByItem
		want  string
	}{
		{
			name:  "empty",
			items: nil,
			want:  "",
		},
		{
			name:  "single column ASC",
			items: []arguments.OrderByItem{{Column: "name", Direction: core.OrderAsc}},
			want:  `ORDER BY "name" ASC`,
		},
		{
			name: "multiple columns",
			items: []arguments.OrderByItem{
				{Column: "name", Direction: core.OrderAscNullsFirst},
				{Column: "age", Direction: core.OrderDesc},
			},
			want: `ORDER BY "name" ASC NULLS FIRST, "age" DESC`,
		},
		{
			name: "unknown direction falls back to ASC",
			items: []arguments.OrderByItem{
				{Column: "name", Direction: core.OrderDirection(99)},
			},
			want: `ORDER BY "name" ASC`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ob := &arguments.OrderBy{Items: tt.items}

			var b strings.Builder
			if _, _, err := ob.WriteSQL(&b, nil, 1); err != nil {
				t.Fatalf("WriteSQL: %v", err)
			}

			if got := b.String(); got != tt.want {
				t.Errorf("WriteSQL = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestLimit_WriteSQL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		value int
		want  string
	}{
		{"zero", 0, "LIMIT 0"},
		{"positive", 25, "LIMIT 25"},
		{"large", 1000000, "LIMIT 1000000"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			l := &arguments.Limit{Value: tt.value}

			var b strings.Builder
			if _, _, err := l.WriteSQL(&b, nil, 1); err != nil {
				t.Fatalf("WriteSQL: %v", err)
			}

			if got := b.String(); got != tt.want {
				t.Errorf("WriteSQL = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestOffset_WriteSQL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		value int
		want  string
	}{
		{"zero", 0, "OFFSET 0"},
		{"positive", 50, "OFFSET 50"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			o := &arguments.Offset{Value: tt.value}

			var b strings.Builder
			if _, _, err := o.WriteSQL(&b, nil, 1); err != nil {
				t.Fatalf("WriteSQL: %v", err)
			}

			if got := b.String(); got != tt.want {
				t.Errorf("WriteSQL = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestDistinctOn_WriteSQL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		columns []string
		want    string
	}{
		{"empty", nil, ""},
		{"single column", []string{"name"}, `DISTINCT ON ("name")`},
		{"multiple columns", []string{"name", "age"}, `DISTINCT ON ("name", "age")`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			d := &arguments.DistinctOn{Columns: tt.columns}

			var b strings.Builder
			d.WriteSQL(&b)

			if got := b.String(); got != tt.want {
				t.Errorf("WriteSQL = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestCapLimit(t *testing.T) {
	t.Parallel()

	order := &arguments.OrderBy{}
	limit := func(value int) *arguments.Limit { return &arguments.Limit{Value: value} }

	offset := &arguments.Offset{Value: 3}
	for _, tc := range []struct {
		name        string
		cap         int
		input, want []arguments.QueryModifier
	}{
		{"no limit", 2, nil, []arguments.QueryModifier{limit(2)}},
		{"below", 2, []arguments.QueryModifier{limit(1)}, []arguments.QueryModifier{limit(1)}},
		{"at", 2, []arguments.QueryModifier{limit(2)}, []arguments.QueryModifier{limit(2)}},
		{"above", 2, []arguments.QueryModifier{limit(3), offset}, []arguments.QueryModifier{limit(2), offset}},
		{"offset only", 2, []arguments.QueryModifier{offset}, []arguments.QueryModifier{limit(2), offset}},
		{"with ordering", 2, []arguments.QueryModifier{order, offset}, []arguments.QueryModifier{order, limit(2), offset}},
		{"zero cap", 0, []arguments.QueryModifier{order, limit(3)}, []arguments.QueryModifier{order, limit(0)}},
		{"append after ordering", 2, []arguments.QueryModifier{order}, []arguments.QueryModifier{order, limit(2)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Leave spare capacity to catch append overwriting a caller's backing array.
			backing := append(append([]arguments.QueryModifier{}, tc.input...), limit(99))
			for i, m := range tc.input {
				if l, ok := m.(*arguments.Limit); ok {
					backing[i] = limit(l.Value)
				}
			}

			got := arguments.CapLimit(backing[:len(tc.input)], tc.cap)
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("modifiers (-want +got):\n%s", diff)
			}

			wantInput := append(append([]arguments.QueryModifier{}, tc.input...), limit(99))
			if diff := cmp.Diff(wantInput, backing); diff != "" {
				t.Errorf("input mutated (-want +got):\n%s", diff)
			}
		})
	}
}

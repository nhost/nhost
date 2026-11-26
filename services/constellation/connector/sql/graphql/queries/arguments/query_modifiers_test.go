package arguments_test

import (
	"strings"
	"testing"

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

	orderBy := &arguments.OrderBy{
		Items: []arguments.OrderByItem{{Column: "id", Direction: core.OrderAsc}},
	}

	tests := []struct {
		name      string
		modifiers []arguments.QueryModifier
		limit     int
		want      string
	}{
		{
			name:      "no modifiers adds the cap",
			modifiers: nil,
			limit:     10,
			want:      "LIMIT 10",
		},
		{
			name:      "larger user limit is lowered",
			modifiers: []arguments.QueryModifier{&arguments.Limit{Value: 50}},
			limit:     10,
			want:      "LIMIT 10",
		},
		{
			name:      "smaller user limit is kept",
			modifiers: []arguments.QueryModifier{&arguments.Limit{Value: 3}},
			limit:     10,
			want:      "LIMIT 3",
		},
		{
			name:      "equal user limit is kept",
			modifiers: []arguments.QueryModifier{&arguments.Limit{Value: 10}},
			limit:     10,
			want:      "LIMIT 10",
		},
		{
			name:      "zero cap",
			modifiers: []arguments.QueryModifier{&arguments.Limit{Value: 5}},
			limit:     0,
			want:      "LIMIT 0",
		},
		{
			name:      "cap goes before offset",
			modifiers: []arguments.QueryModifier{orderBy, &arguments.Offset{Value: 4}},
			limit:     10,
			want:      `ORDER BY "id" ASC LIMIT 10 OFFSET 4`,
		},
		{
			name: "user limit with offset is lowered in place",
			modifiers: []arguments.QueryModifier{
				orderBy, &arguments.Limit{Value: 50}, &arguments.Offset{Value: 4},
			},
			limit: 10,
			want:  `ORDER BY "id" ASC LIMIT 10 OFFSET 4`,
		},
		{
			name:      "cap is appended after order by",
			modifiers: []arguments.QueryModifier{orderBy},
			limit:     10,
			want:      `ORDER BY "id" ASC LIMIT 10`,
		},
		{
			name: "every limit is lowered",
			modifiers: []arguments.QueryModifier{
				&arguments.Limit{Value: 50}, &arguments.Limit{Value: 1},
			},
			limit: 10,
			want:  "LIMIT 10 LIMIT 1",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := arguments.CapLimit(tt.modifiers, tt.limit)

			var b strings.Builder

			for i, m := range got {
				if i > 0 {
					b.WriteString(" ")
				}

				if _, _, err := m.WriteSQL(&b, nil, 1); err != nil {
					t.Fatalf("WriteSQL: %v", err)
				}
			}

			if b.String() != tt.want {
				t.Errorf("CapLimit rendered %q, want %q", b.String(), tt.want)
			}
		})
	}
}

func TestCapLimitDoesNotMutateInput(t *testing.T) {
	t.Parallel()

	userLimit := &arguments.Limit{Value: 50}
	modifiers := []arguments.QueryModifier{userLimit, &arguments.Offset{Value: 2}}

	got := arguments.CapLimit(modifiers, 10)

	if userLimit.Value != 50 {
		t.Errorf("input Limit mutated to %d, want 50", userLimit.Value)
	}

	if len(modifiers) != 2 || modifiers[0] != userLimit {
		t.Errorf("input slice changed: %v", modifiers)
	}

	if got[0] == userLimit {
		t.Error("CapLimit returned the input Limit instead of a lowered copy")
	}
}

package pgtypes_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/nhost/nhost/services/constellation/connector/sql/pgtypes"
)

func TestGraphQLName(t *testing.T) {
	t.Parallel()

	name := regexp.MustCompile(`^[_A-Za-z][_0-9A-Za-z]*$`)

	tests := []struct{ spelling, scalar, array string }{
		{"bigint", "bigint", "_int8"},
		{"bit varying", "varbit", "_varbit"},
		{"boolean", "boolean", "_bool"},
		{"character", "character", "_bpchar"},
		{"character varying", "varchar", "_varchar"},
		{"double precision", "float8", "_float8"},
		{"integer", "integer", "_int4"},
		{"real", "real", "_float4"},
		{"smallint", "smallint", "_int2"},
		{"time with time zone", "timetz", "_timetz"},
		{"time without time zone", "time", "_time"},
		{"timestamp with time zone", "timestamptz", "_timestamptz"},
		{"timestamp without time zone", "timestamp", "_timestamp"},
		{"text", "text", "_text"},
		{"uuid", "uuid", "_uuid"},
		{"_", "_", "pg___"},
		{"pair", "pair", "_pair"},
		{`"UserRole"`, "UserRole", "_UserRole"},
		{`"integer"`, "integer", "_integer"},
		{"other.pair", "pg_other_pair", "pg__other_pair"},
		{"stätus", "pg_st_tus", "pg__st_tus"},
		{"1st", "pg_1st", "_1st"},
		{"__p", "pg___p", "pg____p"},
	}
	for _, tt := range tests {
		t.Run(tt.spelling, func(t *testing.T) {
			t.Parallel()

			for spelling, want := range map[string]string{tt.spelling: tt.scalar, tt.spelling + "[]": tt.array} {
				got := pgtypes.GraphQLName(spelling)
				if got != want || !name.MatchString(got) || strings.HasPrefix(got, "__") {
					t.Errorf("GraphQLName(%q) = %q, want legal name %q", spelling, got, want)
				}
			}
		})
	}
}

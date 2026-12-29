package dialect_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/nhost/nhost/services/constellation/connector/sql/graphql/queries/dialect"
)

func TestWriteCollectionKeyMatch(t *testing.T) {
	t.Parallel()

	const (
		native = `"kids"."id" = "keys"."k"`
		exact  = native + ` AND "kids"."id"::text COLLATE "C" = "keys"."k"::text`
	)

	pg, sqlite := dialect.NewPostgresDialect(), dialect.NewSQLiteDialect()
	for _, tc := range []struct {
		name      string
		dial      dialect.Dialect
		sqlType   string
		projected bool
		want      string
	}{
		{"postgres_native", pg, "text", false, native},
		{"postgres_text", pg, "text", true, exact},
		{"postgres_varchar", pg, "varchar", true, exact},
		{"postgres_citext", pg, "citext", true, exact},
		{"postgres_numeric", pg, "numeric", true, native},
		{"postgres_interval", pg, "interval", true, exact},
		{"postgres_interval_native", pg, "interval", false, native},
		{
			"postgres_bpchar", pg, "bpchar", true,
			native + ` AND to_json("kids"."id")::text COLLATE "C" = to_json("keys"."k")::text`,
		},
		{"postgres_bpchar_native", pg, "bpchar", false, native},
		{"postgres_geometry", pg, "geometry", true, `"kids"."id" = ST_GeomFromGeoJSON("keys"."k")`},
		{
			"postgres_geography", pg, "geography", false,
			`"kids"."id" = ST_GeomFromGeoJSON("keys"."k")::geography`,
		},
		{"sqlite_native", sqlite, "text", false, native},
		{"sqlite_projected", sqlite, "text", true, native + ` AND "kids"."id" COLLATE BINARY = "keys"."k"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var b strings.Builder
			dialect.WriteCollectionKeyMatch(
				tc.dial,
				&b,
				`"kids"`,
				"id",
				`"keys"`,
				"k",
				tc.sqlType,
				tc.projected,
			)

			if got := b.String(); got != tc.want {
				t.Errorf("key predicate = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestCollectionKeyTransport(t *testing.T) {
	t.Parallel()

	point := map[string]any{"type": "Point", "coordinates": []any{1, 2}}
	for _, tc := range []struct {
		name       string
		dial       dialect.Dialect
		firstType  string
		tuples     [][]any
		wantSQL    string
		wantParams []any
		wantJSON   string
		wantNext   int
	}{
		{
			"postgres_spatial", dialect.NewPostgresDialect(),
			"geometry",
			[][]any{{point, 1}},
			`unnest($2::jsonb[], $3::int4[]) AS "keys"("key0", "key1")`,
			[]any{"prefix", []any{point}, []any{1}},
			`json_build_array("keys"."key0", "keys"."key1")`, 4,
		},
		{
			"postgres", dialect.NewPostgresDialect(),
			"jsonb",
			[][]any{{`"a"`, 1}, {`"b"`, 2}},
			`unnest($2::jsonb[], $3::int4[]) AS "keys"("key0", "key1")`,
			[]any{"prefix", []any{`"a"`, `"b"`}, []any{1, 2}},
			`json_build_array("keys"."key0", "keys"."key1")`, 4,
		},
		{
			"sqlite", dialect.NewSQLiteDialect(),
			"jsonb",
			[][]any{{`"a"`, 1}, {`"b"`, 2}},
			`(SELECT ? AS "key0", ? AS "key1" UNION ALL SELECT ?, ?) AS "keys"`,
			[]any{"prefix", `"a"`, 1, `"b"`, 2},
			`json_array("keys"."key0", "keys"."key1")`, 6,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var b strings.Builder

			params, next := dialect.WriteCollectionKeysFrom(
				tc.dial, &b, "keys", []string{"key0", "key1"},
				[]string{tc.firstType, "int4"}, tc.tuples,
				[]any{"prefix"}, 2,
			)
			if b.String() != tc.wantSQL || next != tc.wantNext ||
				!reflect.DeepEqual(params, tc.wantParams) {
				t.Fatalf("SQL=%q next=%d params=%#v", b.String(), next, params)
			}

			if key := dialect.CollectionKeyJSON(
				tc.dial,
				"keys",
				[]string{"key0", "key1"},
			); key != tc.wantJSON {
				t.Fatalf("composite JSON expression=%q", key)
			}

			if name := dialect.CollectionKeyName(0); name != "__cs_array_key_0" {
				t.Fatalf("key alias=%q", name)
			}
		})
	}
}

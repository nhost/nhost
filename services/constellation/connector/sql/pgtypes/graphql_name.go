package pgtypes

import (
	"regexp"
	"strings"
)

//nolint:gochecknoglobals // immutable lookup tables
var (
	// legalName accepts GraphQL names, except the reserved ones starting with "__".
	legalName        = regexp.MustCompile(`^([A-Za-z]\w*|_([A-Za-z0-9]\w*)?)$`)
	illegalCharacter = regexp.MustCompile(`\W`)

	// catalogNames lists the types that format_type does not call by their
	// pg_type name.
	catalogNames = map[string]string{
		"bigint":                      "int8",
		"bit varying":                 "varbit",
		"boolean":                     "bool",
		"character":                   "bpchar",
		"character varying":           "varchar",
		"double precision":            "float8",
		"integer":                     "int4",
		"real":                        "float4",
		"smallint":                    "int2",
		"time with time zone":         "timetz",
		"time without time zone":      "time",
		"timestamp with time zone":    "timestamptz",
		"timestamp without time zone": "timestamp",
	}
)

// GraphQLName returns the GraphQL scalar name for a type as format_type prints
// it. Legal names are returned unchanged. Otherwise the name is the pg_type
// name, with a leading "_" for an array: "text[]" is _text and "double
// precision" is float8. A type whose own name is illegal gets a pg_ prefix and
// underscores: "my type" is pg_my_type.
func GraphQLName(spelling string) string {
	if legalName.MatchString(spelling) {
		return spelling
	}

	name, isArray := strings.CutSuffix(spelling, "[]")
	if catalogName, ok := catalogNames[name]; ok {
		name = catalogName
	}

	name = strings.Trim(name, `"`)
	if isArray {
		name = "_" + name
	}

	if !legalName.MatchString(name) {
		return "pg_" + illegalCharacter.ReplaceAllString(name, "_")
	}

	return name
}

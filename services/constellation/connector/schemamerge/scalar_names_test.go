package schemamerge_test

import (
	"errors"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/nhost/nhost/services/constellation/connector/schemamerge"
	"github.com/nhost/nhost/services/constellation/graph"
	"github.com/vektah/gqlparser/v2/ast"
)

func scalarReferences(name string) *graph.Schema {
	arg := &graph.Argument{Name: "value", Type: graph.NewNonNullType(name)}
	field := &graph.Field{
		Name: "values", Type: graph.NewNonNullListType(graph.NewNonNullType(name)),
		Arguments: []*graph.Argument{arg},
	}

	return &graph.Schema{
		Scalars:    []*graph.ScalarType{{Name: name}},
		Types:      []*graph.ObjectType{{Name: "Row", Fields: []*graph.Field{field}}},
		Interfaces: []*graph.InterfaceType{{Name: "Values", Fields: []*graph.Field{field}}},
		Inputs: []*graph.InputObjectType{{Name: "Args", Fields: []*graph.InputField{
			{Name: "v", Type: graph.NewNonNullType(name)},
		}}},
		Directives: []*graph.DirectiveDefinition{
			{
				Name:      "filter",
				Arguments: []*graph.Argument{arg},
				Locations: []graph.DirectiveLocation{graph.LocationField},
			},
		},
	}
}

func TestBuildComposedSchema_ScalarReferences(t *testing.T) {
	t.Parallel()

	source := scalarReferences("text[]")

	doc, schema, _, err := schemamerge.BuildComposedSchema(
		source,
		"admin",
		map[string]string{"text[]": "_text"},
	)
	if err != nil {
		t.Fatal(err)
	}

	if diff := cmp.Diff(scalarReferences("text[]"), source); diff != "" {
		t.Fatalf("source modified (-want +got):\n%s", diff)
	}

	if schema.Types["text[]"] != nil || doc.Definitions.ForName("text[]") != nil ||
		schema.Types["_text"] == nil || schema.Types["_text"].Kind != ast.Scalar ||
		doc.Definitions.ForName("_text") == nil {
		t.Fatal("scalar declaration not renamed in both schema and document")
	}

	for _, name := range []string{"Row", "Values"} {
		field := doc.Definitions.ForName(name).Fields.ForName("values")
		if field.Type.String() != "[_text!]!" ||
			field.Arguments.ForName("value").Type.String() != "_text!" {
			t.Errorf("%s.values: %s, argument %s", name, field.Type, field.Arguments[0].Type)
		}
	}

	if got := schema.Types["Args"].Fields.ForName("v").Type.String(); got != "_text!" {
		t.Errorf("Args.v: %s", got)
	}

	arg := schema.Directives["filter"].Arguments.ForName("value")
	if got := arg.Type.String(); got != "_text!" {
		t.Errorf("@filter(value: %s)", got)
	}
}

func TestBuildComposedSchema_SharedScalar(t *testing.T) {
	t.Parallel()

	source := scalarReferences("my-int")
	source.Scalars = append(source.Scalars, &graph.ScalarType{Name: "my int"})
	source.Inputs[0].Fields[0].Type = graph.NewNamedType("my int")
	names := map[string]string{"my-int": "pg_my_int", "my int": "pg_my_int"}

	doc, schema, _, err := schemamerge.BuildComposedSchema(source, "admin", names)
	if err != nil {
		t.Fatal(err)
	}

	var count int
	for _, def := range doc.Definitions {
		if def.Name == "pg_my_int" {
			count++
		}
	}

	if count != 1 || schema.Types["my-int"] != nil || schema.Types["my int"] != nil {
		t.Fatal("expected only one shared scalar")
	}
}

func TestBuildComposedSchema_FallbackScalarClash(t *testing.T) {
	t.Parallel()

	// The enum occupies query_root. The quoted PostgreSQL enum is a scalar,
	// but the role still needs query_root_ for the fallback query.
	combined := minimalSchema("Mutation", "write", "double precision")
	combined.MutationType, combined.QueryType = combined.QueryType, nil
	combined.Enums = []*graph.EnumType{
		{Name: "query_root", Values: []*graph.EnumValue{{Name: "A"}}},
	}
	combined.Scalars = []*graph.ScalarType{{Name: `"query_root_"`}}
	combined.Types[0].Fields[0].Arguments = []*graph.Argument{
		{Name: "v", Type: graph.NewNamedType(`"query_root_"`)},
	}
	names := map[string]string{`"query_root_"`: "pg_query_root_", "double precision": "float8"}

	_, schema, fallback, err := schemamerge.BuildComposedSchema(combined, "reader", names)
	if err != nil {
		t.Fatal(err)
	}

	write := schema.Mutation.Fields.ForName("write")
	if !fallback || schema.Query.Name != "query_root_" ||
		write.Arguments[0].Type.Name() != "pg_query_root_" {
		t.Fatal("scalar moved the fallback root or was not renamed")
	}

	if write.Type.Name() != "double precision" ||
		schema.Types["double precision"].Kind != ast.Object ||
		names["double precision"] != "float8" {
		t.Fatal("table with the old spelling or shared rename map changed")
	}
}

func TestMergeConnectorSchema_PublishedScalar(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name, chosen string
		remote       *graph.Type
		conflict     bool
	}{
		{"published", "_text", graph.NewNonNullType("_text"), false},
		{"clash", "pg__text", graph.NewNonNullType("pg__text"), false},
		{"enum", "pg__text", graph.NewNonNullType("_text"), true},
		{"literal exclamation", "_text", graph.NewNamedType("text[]!"), false},
		{"nullability", "_text", graph.NewNamedType("_text"), true},
	}
	for _, tt := range tests {
		for _, order := range []string{"local first", "remote first"} {
			t.Run(tt.name+"/"+order, func(t *testing.T) {
				t.Parallel()

				local := scalarReferences("text[]")

				remote := remoteScalarReferences(tt.remote, tt.chosen)
				if order == "remote first" {
					local, remote = remote, local
				}

				names := map[string]string{"text[]": tt.chosen, "text[]!": "pg_text___"}

				combined := &graph.Schema{}
				fields := map[string]string{}

				err := schemamerge.MergeConnectorSchema(local, combined, "a", fields, nil, names)
				if err != nil {
					t.Fatal(err)
				}

				err = schemamerge.MergeConnectorSchema(remote, combined, "b", fields, nil, names)
				if tt.conflict {
					if !errors.Is(err, schemamerge.ErrConflictingInput) {
						t.Fatalf("want input conflict, got %v", err)
					}

					return
				}

				if err != nil {
					t.Fatal(err)
				}

				assertMergedScalar(t, combined, names, tt.remote.NamedType)
			})
		}
	}
}

func remoteScalarReferences(typ *graph.Type, chosen string) *graph.Schema {
	remote := scalarReferences(typ.NamedType)
	remote.Scalars[0].Description = "original"

	remote.Inputs[0].Fields[0].Type = typ
	if chosen == "pg__text" {
		remote.Enums = []*graph.EnumType{{Name: "_text", Values: []*graph.EnumValue{{Name: "A"}}}}
		if typ.NamedType == "_text" {
			remote.Scalars = nil
		}
	}
	// Only duplicate the input in the legacy spelling and conflict cases.
	if !typ.NonNull || typ.NamedType != chosen {
		remote.Types, remote.Interfaces, remote.Directives = nil, nil, nil
	}

	return remote
}

func assertMergedScalar(
	t *testing.T,
	combined *graph.Schema,
	names map[string]string,
	remote string,
) {
	t.Helper()

	if len(combined.Inputs) != 1 {
		t.Fatalf("expected one merged input, got %v", combined.Inputs)
	}

	_, schema, _, err := schemamerge.BuildComposedSchema(combined, "admin", names)
	if err != nil {
		t.Fatal(err)
	}

	if remote == names["text[]"] && schema.Types[remote].Description != "original" {
		t.Error("lost legal scalar description")
	}
}

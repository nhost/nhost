package composer_test

import (
	"log/slog"
	"testing"

	"github.com/nhost/nhost/services/constellation/connector/composer"
	"github.com/nhost/nhost/services/constellation/connector/composer/mock"
	"github.com/nhost/nhost/services/constellation/graph"
	"github.com/nhost/nhost/services/constellation/metadata"
	"github.com/vektah/gqlparser/v2/ast"
	"go.uber.org/mock/gomock"
)

func scalarArgumentSchema(spellings map[string]string) *graph.Schema {
	s := newMinimalSchema("search", "Result")
	s.Types[0].Fields[0].Arguments = []*graph.Argument{
		{Name: "args", Type: graph.NewNonNullType("search_args")},
	}

	input := &graph.InputObjectType{Name: "search_args"}
	for arg, name := range spellings {
		s.Scalars = append(s.Scalars, &graph.ScalarType{Name: name})
		input.Fields = append(
			input.Fields,
			&graph.InputField{Name: arg, Type: graph.NewNonNullType(name)},
		)
	}

	s.Inputs = []*graph.InputObjectType{input}

	return s
}

func TestCompose_ScalarNamesAcrossRolesAndSources(t *testing.T) {
	t.Parallel()

	tests := []struct{ local, other string }{{"a", "z"}, {"z", "a"}}
	for _, tt := range tests {
		t.Run("local="+tt.local, func(t *testing.T) {
			t.Parallel()

			md := &metadata.Metadata{
				Databases: []metadata.DatabaseMetadata{
					{Name: tt.other, Kind: "postgres", Tables: []metadata.TableMetadata{{
						Table:         metadata.TableSource{Schema: "public", Name: "labels"},
						Configuration: metadata.TableConfiguration{CustomName: "_text"},
					}}},
				},
				RemoteSchemas: []metadata.RemoteSchemaMetadata{{Name: "remote"}},
			}
			args := map[string]string{
				"labels":    "text[]",
				"role":      `"UserRole"`,
				"flag":      `"Boolean"`,
				"operation": `"Mutation"`,
				"root":      `"query_root"`,
				"fallback":  `"query_root_"`,
			}
			local := map[string]*graph.Schema{
				"admin": scalarArgumentSchema(args),
				"user":  scalarArgumentSchema(args),
			}
			other := generateRootFieldsTestSchema(t, "admin", &md.Databases[0])
			remote := newMinimalSchema("profile", "Profile")
			remote.Enums = []*graph.EnumType{statusEnum("STAFF")}
			remote.Enums[0].Name = "UserRole"

			result := composeScalarSchemas(t, md, map[string]map[string]*graph.Schema{
				tt.local: local, tt.other: {"admin": other}, "remote": {"admin": remote},
			})
			for _, role := range []string{"admin", "user"} {
				s := result.ValidatedSchemas[role]
				if s == nil || s.Types["search_args"] == nil {
					t.Fatalf("lost %s schema or function input", role)
				}

				if (s.Types["_text"] != nil) != (role == "admin") ||
					(s.Types["UserRole"] != nil) != (role == "admin") {
					t.Fatalf("wrong visibility of clashing types for %s", role)
				}

				expected := map[string]string{
					"labels":    "pg__text",
					"role":      "pg_UserRole",
					"flag":      "pg_Boolean",
					"operation": "pg_Mutation",
					"fallback":  "pg_query_root_",
					"root":      "pg_query_root",
				}
				for field, want := range expected {
					got := s.Types["search_args"].Fields.ForName(field)
					if got == nil || got.Type.String() != want+"!" ||
						s.Types[want] == nil || s.Types[want].Kind != ast.Scalar {
						t.Errorf("%s search_args.%s: got %v, want %s!", role, field, got, want)
					}
				}
			}
		})
	}
}

func TestCompose_ScalarSpellingIsTableInAnotherRole(t *testing.T) {
	t.Parallel()

	result := composeScalarSchemas(t, &metadata.Metadata{}, map[string]map[string]*graph.Schema{
		"db": {
			"admin": newMinimalSchema("measurements", "double precision"),
			"user":  scalarArgumentSchema(map[string]string{"weight": "double precision"}),
		},
	})

	admin, user := result.ValidatedSchemas["admin"], result.ValidatedSchemas["user"]
	if admin == nil || user == nil {
		t.Fatal("lost a role")
	}

	if admin.Query.Fields.ForName("measurements").Type.Name() != "double precision" ||
		admin.Types["double precision"].Kind != ast.Object {
		t.Error("admin table renamed")
	}

	if got := user.Types["search_args"].Fields.ForName("weight").Type.String(); got != "float8!" {
		t.Errorf("user argument = %s, want float8!", got)
	}
}

func composeScalarSchemas(
	t *testing.T,
	md *metadata.Metadata,
	schemas map[string]map[string]*graph.Schema,
) composer.Result {
	t.Helper()
	mocks := gomock.NewController(t)

	providers := make(map[string]composer.SchemaProvider)
	for name, roles := range schemas {
		provider := mock.NewMockSchemaProvider(mocks)
		provider.EXPECT().GetSchema().Return(roles, nil)
		provider.EXPECT().GetTypeName("public.labels").Return("_text").AnyTimes()
		providers[name] = provider
	}

	incs := metadata.NewInconsistencies()

	result := composer.New(providers, md, incs).Compose(t.Context(), slog.New(slog.DiscardHandler))
	if got := incs.Snapshot(); len(got) != 0 {
		t.Fatalf("composition inconsistencies: %v", got)
	}

	return result
}

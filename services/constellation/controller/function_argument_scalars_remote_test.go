package controller_test

import (
	"net/http/httptest"
	"testing"

	"github.com/nhost/nhost/services/constellation/controller"
	"github.com/nhost/nhost/services/constellation/metadata"
)

func testSharedScalarFunctions(t *testing.T, url metadata.EnvString) {
	t.Helper()

	tests := []struct {
		name, function             string
		table                      bool
		prefix, query, value, want string
	}{
		{
			name:     "array",
			function: "echo_labels",
			query:    `query($v:_text!){echo_labels(args:{v:$v}){label} other{echo_labels(args:{v:$v}){label}}}`,
			value:    "{shared}",
			want:     `{"data":{"echo_labels":[{"label":"shared"}],"other":{"echo_labels":[{"label":"shared"}]}}}`,
		},
		{
			name:     "remote table",
			function: "echo_labels",
			table:    true,
			query:    `query($v:pg__text!){echo_labels(args:{v:$v}){label} other{_text{id} echo_labels(args:{v:$v}){label}}}`,
			value:    "{shared}",
			want:     `{"data":{"echo_labels":[{"label":"shared"}],"other":{"_text":[{"id":1}],"echo_labels":[{"label":"shared"}]}}}`,
		},
		{
			name:     "Boolean",
			function: "echo_flag",
			query:    `query($v:pg_Boolean!){echo_flag(args:{v:$v}){label} other{echo_flag(args:{v:$v}){label}}}`,
			value:    "custom",
			want:     `{"data":{"echo_flag":[{"label":"custom"}],"other":{"echo_flag":[{"label":"custom"}]}}}`,
		},
		{
			name:   "prefixed computed field",
			prefix: "remote_",
			query: `query($v:pg_my_int!){
				function_rows_by_pk(label:"matched"){decorate(args:{v:$v})}
				other{function_rows_by_pk(label:"other"){decorate(args:{v:"first"})}}
			}`,
			value: "first",
			want:  `{"data":{"function_rows_by_pk":{"decorate":"matched:first"},"other":{"function_rows_by_pk":{"decorate":"other:first"}}}}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			remote := sharedScalarMetadata(url, tt.function)
			if tt.table {
				db := &remote.Databases[0]
				db.Tables = append(
					db.Tables,
					metadata.TableMetadata{
						Table: metadata.TableSource{Schema: "public", Name: "_text"},
					},
				)
			}

			srv := httptest.NewServer(functionScalarRouter(t, remote))
			t.Cleanup(srv.Close)

			local := sharedScalarMetadata(url, tt.function)
			local.RemoteSchemas = []metadata.RemoteSchemaMetadata{{
				Name: "other", Definition: metadata.RemoteSchemaDefinition{
					URL: metadata.EnvString(srv.URL + "/graphql"),
					Headers: []metadata.RemoteSchemaHeader{
						{Name: "X-Hasura-Admin-Secret", Value: testAdminSecret},
					},
					Customization: metadata.Customization{
						RootFieldsNamespace: "other",
						TypeNamesPrefix:     tt.prefix,
					},
				},
			}}
			assertScalarResponse(
				t,
				functionScalarRouter(t, local),
				controller.GraphQLRequest{
					Query:     tt.query,
					Variables: map[string]any{"v": tt.value},
				},
				tt.want,
			)
		})
	}
}

func sharedScalarMetadata(url metadata.EnvString, function string) *metadata.Metadata {
	db := metadata.DatabaseMetadata{Name: "db", Kind: "postgres"}
	db.Configuration.ConnectionInfo.DatabaseURL = url

	db.Tables = []metadata.TableMetadata{
		{Table: metadata.TableSource{Schema: "public", Name: "function_rows"}},
	}
	if function == "" {
		db.Tables[0].ComputedFields = []metadata.ComputedField{
			{Name: "decorate", Definition: metadata.ComputedFieldDefinition{
				Function: metadata.FunctionSource{Schema: "public", Name: "decorate"},
			}},
		}
	} else {
		db.Functions = []metadata.FunctionMetadata{
			{Function: metadata.FunctionSource{Schema: "public", Name: function}},
		}
	}

	return &metadata.Metadata{Databases: []metadata.DatabaseMetadata{db}}
}

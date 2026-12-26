package controller_test

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/nhost/nhost/services/constellation/controller"
	"github.com/nhost/nhost/services/constellation/internal/lib/testdb"
	"github.com/nhost/nhost/services/constellation/metadata"
)

func TestSelectRowLimitRoutingPreservesRemoteResults(t *testing.T) {
	t.Parallel()

	source := testdb.SQLitePath(t, `
		CREATE TABLE parents (id integer primary key, key text);
		INSERT INTO parents VALUES (1,'one'),(2,'two'),(3,'ONE'),(4,NULL);`)
	for _, tt := range []struct {
		kind, schema string
		newTarget    func(*testing.T) string
	}{
		{"sqlite", "", func(t *testing.T) string {
			t.Helper()

			return testdb.SQLitePath(t, `
				CREATE TABLE kids (key text COLLATE NOCASE primary key, name text, visible integer);
				INSERT INTO kids VALUES ('one','first',1),('two','hidden',0);`)
		}},
		{"postgres", "public", func(t *testing.T) string {
			t.Helper()

			return testdb.NewPostgres(t, `
				CREATE TABLE kids (key text primary key, name text, visible integer);
				INSERT INTO kids VALUES ('one','first',1),('two','hidden',0);`,
			).Config().ConnConfig.ConnString()
		}},
	} {
		t.Run(tt.kind, func(t *testing.T) {
			t.Parallel()

			md := selectRowLimitRoutingMetadata(source, tt.newTarget(t), tt.kind, tt.schema)

			ctrl, err := newComputedController(t, md, false)
			if err != nil {
				t.Fatal(err)
			}

			if inc := ctrl.Inconsistencies(); len(inc) > 0 {
				t.Fatalf("unexpected inconsistencies: %+v", inc)
			}

			first := map[string]any{"name": "first"}
			want := map[string]any{"parents": []any{
				map[string]any{"object": first, "array": []any{first}},
				map[string]any{"object": nil, "array": []any{}},
				map[string]any{"object": nil, "array": []any{}},
				map[string]any{"object": nil, "array": nil},
			}}

			router := newTestRouter(t, ctrl)
			for _, role := range []string{"uncapped", "capped"} {
				got := nullableOrderByResponse(t, router, role, controller.GraphQLRequest{
					Query: `{ parents(order_by: {id: asc}) { object { name } array { name } } }`,
				})
				if got.Errors != nil {
					t.Fatalf("role %s: unexpected errors: %+v", role, got.Errors)
				}

				if diff := cmp.Diff(want, got.Data); diff != "" {
					t.Errorf("role %s: results (-want +got):\n%s", role, diff)
				}
			}
		})
	}
}

func selectRowLimitRoutingMetadata(
	source, target, targetKind, targetSchema string,
) *metadata.Metadata {
	parent := metadata.TableMetadata{Table: metadata.TableSource{Name: "parents"}}

	kid := metadata.TableMetadata{Table: metadata.TableSource{Schema: targetSchema, Name: "kids"}}
	for _, spec := range []struct {
		name string
		kind string
	}{
		{"object", metadata.RelationshipTypeObject}, {"array", metadata.RelationshipTypeArray},
	} {
		parent.RemoteRelationships = append(parent.RemoteRelationships, metadata.RemoteRelationship{
			Name: spec.name, Definition: metadata.RemoteRelationshipDef{
				ToSource: &metadata.ToSourceRelationship{
					FieldMapping: map[string]string{"key": "key"}, RelationshipType: spec.kind,
					Source: "target", Table: kid.Table,
				},
			},
		})
	}

	for _, role := range []string{"uncapped", "capped"} {
		parent.SelectPermissions = append(parent.SelectPermissions, metadata.SelectPermission{
			Role: role, Permission: metadata.SelectPermissionConfig{
				Columns: []string{"id", "key"}, Filter: map[string]any{},
			},
		})

		perm := metadata.SelectPermissionConfig{
			Columns: []string{
				"key",
				"name",
			},
			Filter: map[string]any{"visible": map[string]any{"_eq": 1}},
		}
		if role == "capped" {
			perm.Limit = new(5)
		}

		kid.SelectPermissions = append(
			kid.SelectPermissions,
			metadata.SelectPermission{Role: role, Permission: perm},
		)
	}

	config := func(url string) metadata.DatabaseConfiguration {
		return metadata.DatabaseConfiguration{
			ConnectionInfo: metadata.DatabaseConnectionInfo{DatabaseURL: metadata.EnvString(url)},
		}
	}

	return &metadata.Metadata{Databases: []metadata.DatabaseMetadata{
		{
			Name:          "source",
			Kind:          "sqlite",
			Configuration: config(source),
			Tables:        []metadata.TableMetadata{parent},
		},
		{
			Name:          "target",
			Kind:          targetKind,
			Configuration: config(target),
			Tables:        []metadata.TableMetadata{kid},
			Customization: metadata.Customization{
				TypeNamesPrefix:     "T",
				RootFieldsNamespace: "target",
			},
		},
	}}
}

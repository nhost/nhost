package metadata_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/nhost/nhost/services/constellation/metadata"
)

// TestMarshalTOML_RoundTripsThroughFromDetect exercises the public API path:
// marshal to TOML, write to disk, parse back via FromDetect.
func TestMarshalTOML_RoundTripsThroughFromDetect(t *testing.T) {
	t.Parallel()

	original := &metadata.Metadata{
		Databases: []metadata.DatabaseMetadata{
			{
				Name: "default",
				Kind: "postgres",
				Configuration: metadata.DatabaseConfiguration{
					ConnectionInfo: metadata.DatabaseConnectionInfo{
						DatabaseURL: "postgres://localhost/db",
					},
				},
				Tables: []metadata.TableMetadata{
					{
						Table:  metadata.TableSource{Name: "users", Schema: "auth"},
						IsEnum: false,
						Configuration: metadata.TableConfiguration{
							Comment: "User accounts",
							ColumnConfig: map[string]metadata.ColumnConfig{
								"display_name": {CustomName: "displayName", Comment: "Public name"},
							},
							CustomRootFields: metadata.CustomRootFields{Select: "allUsers"},
							RootComments:     metadata.CustomRootFields{Select: "List users"},
						},
						ObjectRelationships: []metadata.ObjectRelationship{
							{
								Name:    "manager",
								Comment: "Direct supervisor",
								Using: metadata.RelationshipUsing{
									ForeignKeyColumns: []string{"manager_id"},
								},
							},
						},
						ArrayRelationships:  nil,
						RemoteRelationships: nil,
						SelectPermissions:   nil,
						InsertPermissions:   nil,
						UpdatePermissions:   nil,
						DeletePermissions:   nil,
					},
				},
				Functions: nil,
			},
		},
		RemoteSchemas: nil,
	}

	data, err := metadata.MarshalTOML(original)
	if err != nil {
		t.Fatalf("MarshalTOML: %v", err)
	}

	if !bytes.Contains(data, []byte("[databases.tables.configuration.root_comments]")) {
		t.Error("missing root_comments table in exported TOML")
	}

	path := filepath.Join(t.TempDir(), "meta.toml")

	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("writing toml: %v", err)
	}

	got, err := metadata.FromDetect(t.Context(), path)
	if err != nil {
		t.Fatalf("FromDetect: %v", err)
	}

	if diff := cmp.Diff(original, got, cmpopts.EquateEmpty()); diff != "" {
		t.Errorf("public round-trip mismatch (-want +got):\n%s", diff)
	}
}

package source_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/nhost/nhost/services/constellation/metadata"
	"github.com/nhost/nhost/services/constellation/metadata/source"
)

func TestFileMetadataSource_InitialLoad_ReadsToml(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	tomlPath := filepath.Join(dir, "meta.toml")

	const body = `
[[databases]]
name = "default"
kind = "postgres"

[databases.configuration.connection_info]
database_url = "postgres://localhost/db"

[[databases.tables]]
table = {name = "items", schema = "public"}
select_permissions = [
  {role = "uncapped", permission = {filter = {limit = {_eq = "10"}}}},
  {role = "empty", permission = {LIMIT = 0}},
  {role = "capped", permission = {limit = 10}},
  {role = "negative", permission = {limit = -1}},
]
`

	if err := os.WriteFile(tomlPath, []byte(body), 0o600); err != nil {
		t.Fatalf("writing temp file: %v", err)
	}

	src := source.NewFileMetadataSource(tomlPath)
	defer src.Close()

	meta, err := src.InitialLoad(t.Context())
	if err != nil {
		t.Fatalf("InitialLoad: %v", err)
	}

	if len(meta.Databases) != 1 || meta.Databases[0].Name != "default" {
		t.Fatalf("unexpected metadata: %+v", meta)
	}

	limits := map[string]*int{}
	for _, p := range meta.Databases[0].Tables[0].SelectPermissions {
		limits[p.Role] = p.Permission.Limit
	}

	want := map[string]*int{
		"uncapped": nil,
		"empty":    new(0),
		"capped":   new(10),
		"negative": new(-1),
	}
	if diff := cmp.Diff(want, limits); diff != "" {
		t.Errorf("limits before reconciliation (-want +got):\n%s", diff)
	}
}

func TestFileMetadataSource_HasuraSnapshotJSON_PreservesPreConversionRemoteField(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "databases"), 0o700); err != nil {
		t.Fatalf("creating metadata directory: %v", err)
	}

	const body = `
- name: default
  kind: postgres
  configuration:
    connection_info:
      database_url: postgres://localhost/db
  tables:
    - table:
        name: users
        schema: public
      configuration:
        column_config:
          id:
            custom_name: userId
      remote_relationships:
        - name: profile
          definition:
            to_remote_schema:
              remote_schema: profiles
              lhs_fields:
                - id
              remote_field:
                profile:
                  arguments:
                    id: "$id"
`

	if err := os.WriteFile(
		filepath.Join(dir, "databases", "databases.yaml"),
		[]byte(body),
		0o600,
	); err != nil {
		t.Fatalf("writing databases metadata: %v", err)
	}

	src := source.NewFileMetadataSource(filepath.Join(dir, "metadata.yaml"))
	defer src.Close()

	meta, err := src.InitialLoad(t.Context())
	if err != nil {
		t.Fatalf("InitialLoad: %v", err)
	}

	gotEntry := meta.Databases[0].Tables[0].ObjectRelationships[0].Using.
		ManualConfiguration.RemoteFieldPath[0]
	if got := gotEntry.Arguments["id"]; got != "$userId" {
		t.Fatalf("native remote_field argument = %q, want %q", got, "$userId")
	}

	raw, version := src.HasuraSnapshotJSON()
	if version != 0 {
		t.Fatalf("HasuraSnapshotJSON version = %d, want 0", version)
	}

	type remoteFieldCall struct {
		Arguments map[string]string          `json:"arguments"`
		Field     map[string]remoteFieldCall `json:"field"`
	}

	var snapshot struct {
		Sources []struct {
			Tables []struct {
				RemoteRelationships []struct {
					Definition struct {
						ToRemoteSchema struct {
							LHSFields   []string                   `json:"lhs_fields"`
							RemoteField map[string]remoteFieldCall `json:"remote_field"`
						} `json:"to_remote_schema"`
					} `json:"definition"`
				} `json:"remote_relationships"`
			} `json:"tables"`
		} `json:"sources"`
	}

	if err := json.Unmarshal(raw, &snapshot); err != nil {
		t.Fatalf("unmarshaling snapshot: %v", err)
	}

	toRemoteSchema := snapshot.Sources[0].Tables[0].RemoteRelationships[0].
		Definition.ToRemoteSchema
	if got := toRemoteSchema.LHSFields; len(got) != 1 || got[0] != "id" {
		t.Fatalf("snapshot lhs_fields = %v, want [id]", got)
	}

	if got := toRemoteSchema.RemoteField["profile"].Arguments["id"]; got != "$id" {
		t.Fatalf("snapshot remote_field argument = %q, want %q", got, "$id")
	}
}

func TestFileMetadataSource_InitialLoad_MissingFile(t *testing.T) {
	t.Parallel()

	src := source.NewFileMetadataSource("/does/not/exist.toml")
	defer src.Close()

	if _, err := src.InitialLoad(t.Context()); err == nil {
		t.Fatal("expected error for missing file, got nil")
	}
}

func TestFileMetadataSource_Watch_ChannelClosesOnClose(t *testing.T) {
	t.Parallel()

	src := source.NewFileMetadataSource("/irrelevant")

	ch := src.Watch(t.Context())

	src.Close()

	if _, ok := <-ch; ok {
		t.Error("expected channel to be closed after Close")
	}
}

func TestFileMetadataSource_Close_Idempotent(t *testing.T) {
	t.Parallel()

	src := source.NewFileMetadataSource("/irrelevant")

	src.Close()
	src.Close() // must not panic
}

func TestFileMetadataSource_YAMLTrailingEmptyDocument(t *testing.T) {
	t.Parallel()

	const table = `table: {name: items, schema: public}
select_permissions:
  - role: reader
    permission: {columns: [id], filter: {}, limit: 0}`

	inline := "\n    - " + strings.ReplaceAll(table, "\n", "\n      ")

	tests := []struct {
		name, prefix, tables string
		want                 int
	}{
		{"inline", "", inline, 0},
		{"nested", "", ` "!include default/tables/tables.yaml"`, 0},
		{
			"version directive",
			"%YAML 1.1\n---\n",
			strings.Replace(inline, "limit: 0", `limit: !!int "010"`, 1),
			8,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()

			databases := filepath.Join(dir, "databases")
			if err := os.MkdirAll(filepath.Join(databases, "default/tables"), 0o700); err != nil {
				t.Fatal(err)
			}

			for path, data := range map[string]string{
				"databases.yaml":                   tt.prefix + "- name: default\n  kind: postgres\n  tables:" + tt.tables + "\n---\n",
				"default/tables/tables.yaml":       `- "!include public_items.yaml"`,
				"default/tables/public_items.yaml": table + "\n",
			} {
				if err := os.WriteFile(
					filepath.Join(databases, path),
					[]byte(data),
					0o600,
				); err != nil {
					t.Fatal(err)
				}
			}

			src := source.NewFileMetadataSource(filepath.Join(dir, "metadata.yaml"))
			defer src.Close()

			m, err := src.InitialLoad(t.Context())
			if err != nil {
				t.Fatal(err)
			}

			snapshot, _ := src.HasuraSnapshotJSON()

			reloaded, err := metadata.FromHasuraJSON(snapshot)
			if err != nil {
				t.Fatal(err)
			}

			for _, doc := range []*metadata.Metadata{m, reloaded} {
				p := doc.Databases[0].Tables[0].SelectPermissions[0]
				if p.Role != "reader" || p.Permission.Limit == nil ||
					*p.Permission.Limit != tt.want {
					t.Errorf("expected a cap of %d on reader: %+v", tt.want, p)
				}
			}
		})
	}
}

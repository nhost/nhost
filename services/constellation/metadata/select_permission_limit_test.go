package metadata_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nhost/nhost/services/constellation/metadata"
)

func selectPermissionLimitJSON(permission string) []byte {
	return []byte(`{
		"version": 3,
		"sources": [{
			"name": "default",
			"kind": "postgres",
			"configuration": {"connection_info": {"database_url": "postgres://localhost/db"}},
			"tables": [{
				"table": {"name": "users", "schema": "public"},
				"select_permissions": [{"role": "user", "permission": ` + permission + `}]
			}]
		}]
	}`)
}

func writeSelectPermissionLimitYAML(t *testing.T, permission string) string {
	t.Helper()

	dir := t.TempDir()
	tablesDir := filepath.Join(dir, "databases", "default", "tables")

	if err := os.MkdirAll(tablesDir, 0o700); err != nil {
		t.Fatalf("mkdir tables dir: %v", err)
	}

	files := map[string]string{
		filepath.Join(dir, "databases", "databases.yaml"): `- name: default
  kind: postgres
  configuration:
    connection_info:
      database_url:
        from_env: NHOST_GRAPHQL_DATABASE_URL
  tables: "!include default/tables/tables.yaml"
`,
		filepath.Join(tablesDir, "tables.yaml"): `- "!include public_users.yaml"
`,
		filepath.Join(tablesDir, "public_users.yaml"): `table:
  name: users
  schema: public
select_permissions:
  - role: user
    permission:
` + permission,
	}

	for path, content := range files {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatalf("writing %s: %v", path, err)
		}
	}

	return filepath.Join(dir, "metadata.yaml")
}

func singleSelectPermission(t *testing.T, m *metadata.Metadata) metadata.SelectPermissionConfig {
	t.Helper()

	if len(m.Databases) != 1 || len(m.Databases[0].Tables) != 1 {
		t.Fatalf("unexpected metadata shape: %+v", m)
	}

	perms := m.Databases[0].Tables[0].SelectPermissions
	if len(perms) != 1 {
		t.Fatalf("expected 1 select permission, got %d", len(perms))
	}

	return perms[0].Permission
}

func assertLimit(t *testing.T, got *int, want *int) {
	t.Helper()

	switch {
	case got == nil && want == nil:
	case got == nil || want == nil:
		t.Errorf("Limit = %v, want %v", got, want)
	case *got != *want:
		t.Errorf("Limit = %d, want %d", *got, *want)
	}
}

func intPointer(v int) *int { return &v }

func TestSelectPermissionLimitFromHasuraJSON(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		permission string
		want       *int
	}{
		{
			name:       "absent",
			permission: `{"columns": ["id"], "filter": {}}`,
			want:       nil,
		},
		{
			name:       "positive",
			permission: `{"columns": ["id"], "filter": {}, "limit": 25}`,
			want:       intPointer(25),
		},
		{
			name:       "explicit zero",
			permission: `{"columns": ["id"], "filter": {}, "limit": 0}`,
			want:       intPointer(0),
		},
		{
			name:       "negative is kept for reconciliation",
			permission: `{"columns": ["id"], "filter": {}, "limit": -1}`,
			want:       intPointer(-1),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			m, err := metadata.FromHasuraJSON(selectPermissionLimitJSON(tt.permission))
			if err != nil {
				t.Fatalf("FromHasuraJSON: %v", err)
			}

			assertLimit(t, singleSelectPermission(t, m).Limit, tt.want)
		})
	}
}

func TestSelectPermissionLimitFromHasuraYAML(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		permission string
		want       *int
	}{
		{
			name: "absent",
			permission: `      columns: [id]
      filter: {}
`,
			want: nil,
		},
		{
			name: "positive",
			permission: `      columns: [id]
      filter: {}
      limit: 25
`,
			want: intPointer(25),
		},
		{
			name: "explicit zero",
			permission: `      columns: '*'
      filter: {}
      limit: 0
`,
			want: intPointer(0),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			path := writeSelectPermissionLimitYAML(t, tt.permission)

			m, err := metadata.FromDetect(t.Context(), path)
			if err != nil {
				t.Fatalf("FromDetect: %v", err)
			}

			assertLimit(t, singleSelectPermission(t, m).Limit, tt.want)
		})
	}
}

func TestSelectPermissionLimitTOMLRoundTrip(t *testing.T) {
	t.Parallel()

	m, err := metadata.FromHasuraJSON(selectPermissionLimitJSON(
		`{"columns": ["id"], "filter": {}, "limit": 25}`,
	))
	if err != nil {
		t.Fatalf("FromHasuraJSON: %v", err)
	}

	encoded, err := metadata.MarshalTOML(m)
	if err != nil {
		t.Fatalf("MarshalTOML: %v", err)
	}

	if !strings.Contains(string(encoded), "limit = 25") {
		t.Errorf("TOML export lost the limit:\n%s", encoded)
	}

	path := filepath.Join(t.TempDir(), "metadata.toml")
	if err := os.WriteFile(path, encoded, 0o600); err != nil {
		t.Fatalf("writing TOML: %v", err)
	}

	reloaded, err := metadata.FromDetect(t.Context(), path)
	if err != nil {
		t.Fatalf("FromDetect(TOML): %v", err)
	}

	assertLimit(t, singleSelectPermission(t, reloaded).Limit, intPointer(25))
}

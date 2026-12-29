package controller_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/nhost/nhost/services/constellation/controller"
	"github.com/nhost/nhost/services/constellation/internal/lib/testdb"
	"github.com/nhost/nhost/services/constellation/metadata"
	"github.com/nhost/nhost/services/constellation/metadata/source"
)

func TestSelectRowLimitYAMLKeysAndAliases(t *testing.T) {
	t.Parallel()

	const table = `table: {name: items}
select_permissions:
  - role: reader
    permission: {columns: [id], filter: {}, !!str limit: 0}
  - role: denied
    permission: {columns: [id], filter: {}, &k limit: 0}
  - role: capped
    permission: {columns: [id], filter: {}, *k : 2}
  - role: tagged
    permission: {columns: [id], filter: {}, limit: !!int &cap 1}
  - role: aliased
    permission: {columns: [id], filter: {}, limit: *cap}
  - role: numeric
    permission: {columns: [id], filter: {}, limit: &n 10}
  - role: guest
    permission: {columns: [id], filter: {id: {_lt: *n}}}
  - role: uncapped
    permission: {columns: [id], filter: {}, limit: &none null}
  - role: shared
    permission: {columns: [id], filter: {}, limit: *none}`

	for _, layout := range []string{"inline", "nested"} {
		t.Run(layout, func(t *testing.T) {
			t.Parallel()

			md := selectLimitYAMLMetadata(t, table, layout)

			router := selectLimitRemoteRouter(t, md)
			for _, tt := range []struct {
				role string
				ids  []int
			}{
				{"reader", nil},
				{"denied", nil},
				{"capped", []int{9, 10}},
				{"tagged", []int{9}},
				{"aliased", []int{9}},
				{"numeric", []int{9, 10, 11}},
				{"guest", []int{9}},
				{"uncapped", []int{9, 10, 11}},
				{"shared", []int{9, 10, 11}},
				{metadata.RoleAdmin, []int{9, 10, 11}},
			} {
				rows := make([]any, len(tt.ids))
				for i, id := range tt.ids {
					rows[i] = map[string]any{"id": float64(id)}
				}

				checkRemoteLimitData(t, router, tt.role, `{ items(order_by: {id: asc}) { id } }`,
					map[string]any{"items": rows})
			}
		})
	}
}

func TestSelectRowLimitYAMLMergeSequences(t *testing.T) {
	t.Parallel()

	const (
		reader = `{role: reader, permission: {columns: [id], filter: {}}}`
		editor = `{role: editor, permission: {columns: [id], filter: {}}}`
		whole  = `table: {name: items}
select_permissions:
  - <<: [{permission: {columns: [id], filter: {}, limit: 0}}, ` + reader + `]
  - ` + editor
		lists = `table: {name: items}
<<:
  - select_permissions:
      - {role: reader, permission: {columns: [id], filter: {}, limit: 0}}
      - ` + editor + `
      - &other {role: other, permission: {columns: [id], filter: {}, limit: 1}}
  - select_permissions: `
	)
	for _, tt := range []struct{ name, table string }{
		{"whole permission", whole},
		{"different permission cannot clear cap", `table: {name: items}
select_permissions:
  - <<:
      - permission: {columns: [id], filter: {id: {_lt: 11}}}
      - role: reader
        permission: {columns: [id], filter: {}, limit: 0}
  - ` + editor},
		{"capped sibling", whole + "\n  - {role: other, permission: {columns: [id], filter: {}, limit: 1}}"},
		{"same order", lists + "[" + reader + ", " + editor + ", *other]"},
		{"reordered", lists + "[" + editor + ", " + reader + ", *other]"},
		{"reordered with shared filter", `table: {name: items}
<<:
  - select_permissions:
      - {role: editor, permission: {columns: [id], filter: &f {id: {_lt: 12}}}}
      - {role: reader, permission: {columns: [id], filter: *f, limit: 0}}
  - select_permissions:
      - {role: reader, permission: {columns: [id], filter: *f}}
      - {role: editor, permission: {columns: [id], filter: *f}}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			router := selectLimitRemoteRouter(t, selectLimitYAMLMetadata(t, tt.table, "inline"))

			const query = `{ items(order_by: {id: asc}) { id } }`
			checkRemoteLimitData(t, router, "reader", query, map[string]any{"items": []any{}})
			checkRemoteLimitData(t, router, "editor", query, map[string]any{"items": []any{
				map[string]any{"id": 9.0}, map[string]any{"id": 10.0}, map[string]any{"id": 11.0},
			}})
		})
	}
}

func TestSelectRowLimitYAMLUnderscores(t *testing.T) {
	t.Parallel()

	const table = `table: {name: items}
select_permissions:
  - role: editor
    permission: {columns: [id], filter: {id: {_lt: 11}}, limit: 1_000}
  - role: reader
    permission: {columns: [id], filter: {}, limit: `

	for _, layout := range []string{"inline", "nested"} {
		for _, raw := range []string{"_10", "_10.0", "_1_000"} {
			t.Run(layout+"/"+raw, func(t *testing.T) {
				t.Parallel()

				md := selectLimitYAMLMetadata(t, table+raw+"}", layout)

				ctrl, err := newComputedController(t, md, false)
				if err != nil {
					t.Fatal(err)
				}

				inc := ctrl.Inconsistencies()
				if len(inc) != 1 || inc[0].Kind != metadata.InconsistencyKindSelectPermission ||
					inc[0].Name != "items.reader" || inc[0].Reason != "limit: expected an integer or null, got string" {
					t.Errorf("expected only the reader's invalid limit, got %+v", inc)
				}

				router := newTestRouter(t, ctrl)
				got := nullableOrderByResponse(
					t,
					router,
					"reader",
					controller.GraphQLRequest{Query: `{ items { id } }`},
				)

				want := []any{map[string]any{"message": "no schema available for role: reader"}}
				if got.Data != nil || !cmp.Equal(want, got.Errors) {
					t.Errorf("reader should have no access, got %+v", got)
				}

				checkRemoteLimitData(
					t,
					router,
					"editor",
					`{ items(order_by: {id: asc}) { id } }`,
					map[string]any{
						"items": []any{map[string]any{"id": 9.0}, map[string]any{"id": 10.0}},
					},
				)
			})
		}
	}
}

func selectLimitYAMLMetadata(t *testing.T, table, layout string) *metadata.Metadata {
	t.Helper()

	db := testdb.SQLitePath(t, `CREATE TABLE items (id integer primary key);
		INSERT INTO items VALUES (9),(10),(11);`)
	dir := t.TempDir()

	databases := filepath.Join(dir, "databases")
	if err := os.Mkdir(databases, 0o700); err != nil {
		t.Fatal(err)
	}

	write := func(name, contents string) {
		t.Helper()

		if err := os.WriteFile(
			filepath.Join(databases, name),
			[]byte(contents),
			0o600,
		); err != nil {
			t.Fatal(err)
		}
	}

	tables := "\n    - " + strings.ReplaceAll(table, "\n", "\n      ")
	if layout == "nested" {
		write("tables.yaml", `- "!include items.yaml"`)
		write("items.yaml", table+"\n")

		tables = ` "!include tables.yaml"`
	}

	write("databases.yaml", `- name: default
  kind: sqlite
  configuration:
    connection_info:
      database_url: "`+db+`"
  tables:`+tables+"\n")

	src := source.NewFileMetadataSource(filepath.Join(dir, "metadata.yaml"))
	defer src.Close()

	md, err := src.InitialLoad(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	return md
}

package metadata_test

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/nhost/nhost/services/constellation/metadata"
	"github.com/nhost/nhost/services/constellation/metadata/source"
)

// JSON limits are read exactly, as Hasura's server parses them. YAML limits
// follow Hasura's CLI instead; see TestSelectPermissionLimitYAMLScalars.
func TestSelectPermissionLimitInputs(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		raw      string
		want     *int
		wantKind string
	}{
		{"absent", "", nil, ""},
		{"null", "null", nil, ""},
		{"zero", "0", new(0), ""},
		{"positive", "10", new(10), ""},
		{"negative", "-1", new(-1), ""},
		{"whole decimal", "10.0", new(10), ""},
		{"exponent", "1e2", new(100), ""},
		{"negative exponent", "1200E-2", new(12), ""},
		{"positive exponent with fraction", "1.20e+1", new(12), ""},
		{"fraction", "1.5", nil, "number"},
		{"fraction near integer", "10.0000000000000001", nil, "number"},
		{"underflow is not zero", "1e-9999", nil, "number"},
		{"zero with huge exponent", "-0.00e99999999999999999999", new(0), ""},
		{"quoted integer", `"10"`, nil, "string"},
		{"quoted exponent", `"1e2"`, nil, "string"},
		{"boolean", "true", nil, "boolean"},
		{"object", "{}", nil, "object"},
		{"array", "[10]", nil, "array"},
		{"max int", fmt.Sprintf("%d.0", math.MaxInt), new(math.MaxInt), ""},
		{"min int", fmt.Sprintf("%d.0", math.MinInt), new(math.MinInt), ""},
		{"overflow", strconv.FormatUint(uint64(math.MaxInt)+1, 10), nil, "number"},
		{"negative overflow", fmt.Sprintf("-%d", uint64(math.MaxInt)+2), nil, "number"},
		{"exponent overflow", "1e99999999999999999999", nil, "number"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			fromJSON := readSelectLimitJSON(t, tt.raw)
			assertSelectLimit(t, fromJSON, tt.want, tt.wantKind)
			assertSelectLimitTOML(t, fromJSON, tt.want, tt.wantKind)
		})
	}
}

func readSelectLimitJSON(t *testing.T, raw string) *metadata.Metadata {
	t.Helper()

	permission := `"columns":["id"],"filter":{},"backend_only":true`
	if raw != "" {
		permission += `,"limit":` + raw
	}

	blob := fmt.Sprintf(`{"version":3,"sources":[{"name":"default","kind":"postgres","tables":[{
		"table":{"schema":"public","name":"items"},
		"select_permissions":[{"role":"reader","permission":{%s}}]
	}]}]}`, permission)

	m, err := metadata.FromHasuraJSON([]byte(blob))
	if err != nil {
		t.Fatalf("FromHasuraJSON: %v", err)
	}

	return m
}

func loadSelectLimitTable(t *testing.T, layout, permissions string) (*metadata.Metadata, []byte) {
	t.Helper()

	const databases = `- name: default
  kind: postgres
  tables:`

	table := `table: {name: items, schema: public}
select_permissions:
` + permissions
	list := "- " + strings.ReplaceAll(strings.TrimSuffix(table, "\n"), "\n", "\n  ")

	switch layout {
	case "inline":
		return loadSelectLimitYAML(
			t,
			databases+"\n    "+strings.ReplaceAll(list, "\n", "\n    ")+"\n",
			nil,
		)
	case "list":
		return loadSelectLimitYAML(t, databases+` "!include tables.yaml"`, map[string]string{
			"tables.yaml": list + "\n",
		})
	default:
		return loadSelectLimitYAML(
			t,
			databases+` "!include default/tables/tables.yaml"`,
			map[string]string{
				"default/tables/tables.yaml":       `- "!include public_items.yaml"`,
				"default/tables/public_items.yaml": table,
			},
		)
	}
}

// YAML limits follow Hasura's CLI, which reads YAML 1.1 types and converts
// floats through float64 before applying the metadata. Rows match its results
// for cli-migrations-v3 v2.48.10; a value the CLI refuses is an invalid limit.
func TestSelectPermissionLimitYAMLScalars(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		raw      string
		json     string
		want     *int
		wantKind string
	}{
		{"", "", nil, ""},
		{"null", "null", nil, ""},
		{"0", "0", new(0), ""},
		{"10", "10", new(10), ""},
		{"-1", "-1", new(-1), ""},
		{"010", "8", new(8), ""},
		{"0o10", "8", new(8), ""},
		{"0x10", "16", new(16), ""},
		{"+10", "10", new(10), ""},
		{"1_000", "1000", new(1000), ""},
		{"_10", `"_10"`, nil, "string"},
		{"_10.0", `"_10.0"`, nil, "string"},
		{"_1_000", `"_1_000"`, nil, "string"},
		{"'_10'", `"_10"`, nil, "string"},
		{`!!int "_10"`, `"_10"`, nil, "string"},
		{`!!int "10"`, "10", new(10), ""},
		{"9223372036854775807", "9223372036854775807", new(math.MaxInt), ""},
		{"9223372036854775808", "9223372036854775808", nil, "number"},
		{"10.0", "10", new(10), ""},
		{"+010.0", "10", new(10), ""},
		{"1200E-2", "12", new(12), ""},
		{"1.20e+1", "12", new(12), ""},
		{"1.0E+2", "100", new(100), ""},
		{"1.5", "1.5", nil, "number"},
		{"10.0000000000000001", "10", new(10), ""},
		{"-01.0000000000000001", "-1", new(-1), ""},
		{"1e-9999", "0", new(0), ""},
		{"9223372036854775807.0", "9223372036854776000", nil, "number"},
		{"1e2", `"1e2"`, nil, "string"},
		{"1E2", `"1E2"`, nil, "string"},
		{"1.0e2", `"1.0e2"`, nil, "string"},
		{"1.e2", `"1.e2"`, nil, "string"},
		{"-0.00e99999999999999999999", `"-0.00e99999999999999999999"`, nil, "string"},
		{"1e99999999999999999999", `"1e99999999999999999999"`, nil, "string"},
		{`"10"`, `"10"`, nil, "string"},
		{".", `"."`, nil, "string"},
		{`.inf`, `"+Inf"`, nil, "string"},
		{`!!float 10`, `"10"`, nil, "string"},
		{`!!float "10.0000000000000001"`, `"10.0000000000000001"`, nil, "string"},
		{`!!int broken`, `"broken"`, nil, "string"},
		{"true", "true", nil, "boolean"},
		{"{}", "{}", nil, "object"},
		{"[10]", "[10]", nil, "array"},
	} {
		permission := `  - role: reader
    permission:
      columns: [id]
      filter: {}
      backend_only: true
`
		if tt.raw != "" {
			permission += "      limit: " + tt.raw + "\n"
		}

		for _, layout := range []string{"inline", "list", "nested"} {
			t.Run(layout+"/"+tt.raw, func(t *testing.T) {
				t.Parallel()

				m, snapshot := loadSelectLimitTable(t, layout, permission)
				assertSelectLimit(t, m, tt.want, tt.wantKind)
				assertSelectLimitSnapshot(t, snapshot, tt.json, tt.want, tt.wantKind)
				assertSelectLimitTOML(t, m, tt.want, tt.wantKind)
			})
		}
	}
}

func TestSelectPermissionLimitYAMLTaggedAnchors(t *testing.T) {
	t.Parallel()

	const permissions = `  - role: reader
    permission: {columns: [id], filter: {}, limit: %s}
  - role: guest
    permission: {columns: [id], filter: {}, limit: *n}
`

	for _, tt := range []struct {
		raw, json string
		want      *int
		wantKind  string
	}{
		{"!!int &n 10", "10", new(10), ""},
		{"!!int &n 010", "8", new(8), ""},
		{`!!int &n "010"`, "8", new(8), ""},
		{`&n !!int "010"`, "8", new(8), ""},
		{"!!str &n 10", `"10"`, nil, "string"},
		{"!!float &n 10", `"10"`, nil, "string"},
	} {
		for _, layout := range []string{"inline", "list", "nested"} {
			t.Run(layout+"/"+tt.raw, func(t *testing.T) {
				t.Parallel()

				m, snapshot := loadSelectLimitTable(t, layout, fmt.Sprintf(permissions, tt.raw))
				if strings.Count(string(snapshot), `"limit":`+tt.json+`}`) != 2 {
					t.Errorf("expected both limits to be %s: %s", tt.json, snapshot)
				}

				reloaded, err := metadata.FromHasuraJSON(snapshot)
				if err != nil {
					t.Fatal(err)
				}

				for _, doc := range []*metadata.Metadata{m, reloaded} {
					grants := doc.Databases[0].Tables[0].SelectPermissions
					if len(grants) != 2 {
						t.Fatalf("expected both grants, got %d", len(grants))
					}

					assertSelectLimit(t, doc, tt.want, tt.wantKind)

					if diff := cmp.Diff(grants[0].Permission, grants[1].Permission); diff != "" {
						t.Errorf("alias differs from anchor (-reader +guest):\n%s", diff)
					}
				}

				assertSelectLimitTOML(t, m, tt.want, tt.wantKind)
			})
		}
	}
}

func TestSelectPermissionLimitYAMLKeysAndAliases(t *testing.T) {
	t.Parallel()

	allLayouts := []string{"inline", "list", "nested"}
	tests := []struct {
		layouts           []string
		name, permissions string
		limits            map[string]*int
		nulls             int
		guestFilter       map[string]any
	}{
		{
			layouts: allLayouts,
			name:    "tagged",
			permissions: `  - role: reader
    permission: {columns: [id], filter: {}, !!str limit: 0}
`,
			limits: map[string]*int{"reader": new(0)},
		},
		{
			// Only the inline decoder accepts collection tags on the mapping itself.
			layouts: []string{"inline"},
			name:    "canonical",
			permissions: `  - role: reader
    permission: !!map {
      ? !!str "columns"
      : !!seq [!!str "id"],
      ? !!str "filter"
      : !!map {},
      ? !!str "limit"
      : !!int "0",
    }
`,
			limits: map[string]*int{"reader": new(0)},
		},
		{
			layouts: allLayouts,
			name:    "explicit key with octal token",
			permissions: `  - role: reader
    permission: {columns: [id], filter: {}, ? !!str "limit" : !!int "010"}
`,
			limits: map[string]*int{"reader": new(8)},
		},
		{
			layouts: allLayouts,
			name:    "aliased key",
			permissions: `  - role: reader
    permission: {columns: [id], filter: {}, &k limit: 0}
  - role: guest
    permission: {columns: [id], filter: {}, *k : 2}
  - role: octal
    permission: {columns: [id], filter: {}, *k : !!int "010"}
`,
			limits: map[string]*int{"reader": new(0), "guest": new(2), "octal": new(8)},
		},
		{
			layouts: allLayouts,
			name:    "unknown key wrapper retains decoded cap",
			permissions: `  - role: reader
    permission: {columns: [id], filter: {}, !custom limit: 0}
`,
			limits: map[string]*int{"reader": new(0)},
		},
		{
			layouts: allLayouts,
			name:    "numeric filter",
			permissions: `  - role: reader
    permission: {columns: [id], filter: {}, limit: &n 10}
  - role: guest
    permission: {columns: [id], filter: {id: {_lt: *n}}}
`,
			limits:      map[string]*int{"reader": new(10), "guest": nil},
			guestFilter: map[string]any{"id": map[string]any{"_lt": int64(10)}},
		},
		{
			layouts: allLayouts,
			name:    "redefined anchor",
			permissions: `  - role: reader
    permission: {columns: [id], filter: {}, limit: &n 0}
  - role: guest
    permission: {columns: [id], filter: {}, limit: *n}
  - role: editor
    permission: {columns: [id], filter: {}, limit: &n 2}
  - role: owner
    permission: {columns: [id], filter: {}, limit: *n}
`,
			limits: map[string]*int{
				"reader": new(0),
				"guest":  new(0),
				"editor": new(2),
				"owner":  new(2),
			},
		},
		{
			layouts: allLayouts,
			name:    "shared null",
			nulls:   2,
			permissions: `  - role: reader
    permission: {columns: [id], filter: {}, limit: &n null}
  - role: guest
    permission: {columns: [id], filter: {}, limit: *n}
`,
			limits: map[string]*int{"reader": nil, "guest": nil},
		},
	}

	for _, tt := range tests {
		for _, layout := range tt.layouts {
			t.Run(layout+"/"+tt.name, func(t *testing.T) {
				t.Parallel()

				m, snapshot := loadSelectLimitTable(t, layout, tt.permissions)
				if strings.Count(string(snapshot), `"limit":null`) != tt.nulls {
					t.Errorf("expected %d explicit null limits: %s", tt.nulls, snapshot)
				}

				reloaded, err := metadata.FromHasuraJSON(snapshot)
				if err != nil {
					t.Fatal(err)
				}

				assertYAMLLimits(t, m, tt.limits, tt.guestFilter)
				assertYAMLLimits(t, reloaded, tt.limits, tt.guestFilter)
				assertYAMLLimits(t, roundTripSelectLimitTOML(t, m), tt.limits, tt.guestFilter)
			})
		}
	}
}

func roundTripSelectLimitTOML(t *testing.T, m *metadata.Metadata) *metadata.Metadata {
	t.Helper()

	encoded, err := metadata.MarshalTOML(m)
	if err != nil {
		t.Fatal(err)
	}

	result, err := loadSelectLimitTOML(t, encoded)
	if err != nil {
		t.Fatal(err)
	}

	return result
}

func assertYAMLLimits(
	t *testing.T,
	m *metadata.Metadata,
	want map[string]*int,
	guestFilter map[string]any,
) {
	t.Helper()

	got := map[string]*int{}
	for _, p := range m.Databases[0].Tables[0].SelectPermissions {
		if p.Permission.InvalidLimit != "" {
			t.Errorf("%s: %s", p.Role, p.Permission.InvalidLimit)
		}

		got[p.Role] = p.Permission.Limit
		if p.Role == "guest" && guestFilter != nil {
			if diff := cmp.Diff(guestFilter, p.Permission.Filter); diff != "" {
				t.Errorf("filter (-want +got):\n%s", diff)
			}
		}
	}

	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("limits (-want +got):\n%s", diff)
	}
}

func TestSelectPermissionLimitYAMLMergeAndInclude(t *testing.T) {
	t.Parallel()

	const (
		source = `- name: default
  kind: postgres
  tables:
    - table: {schema: public, name: items}
      select_permissions:
        - role: reader
          permission: &base {columns: [id], filter: {}, limit: 1.0e+2}
        - role: denied
          permission: {<<: *base, limit: 0}
        - role: cloned
          permission: *base
    - '!include included.yaml'
`
		included = `table: {schema: public, name: other}
select_permissions:
  - role: denied
    permission: {columns: [id], filter: {}, limit: 1.5}
`
	)

	m, snapshot := loadSelectLimitYAML(t, source, map[string]string{"included.yaml": included})

	fromSnapshot, err := metadata.FromHasuraJSON(snapshot)
	if err != nil {
		t.Fatalf("FromHasuraJSON: %v", err)
	}

	for _, loaded := range []*metadata.Metadata{m, fromSnapshot} {
		tables := loaded.Databases[0].Tables

		limits := make([]*int, 0, len(tables[0].SelectPermissions))
		for _, p := range tables[0].SelectPermissions {
			limits = append(limits, p.Permission.Limit)
		}

		if diff := cmp.Diff([]*int{new(100), new(0), new(100)}, limits); diff != "" {
			t.Errorf("merged and aliased limits (-want +got):\n%s", diff)
		}

		p := tables[1].SelectPermissions[0].Permission
		if p.Limit != nil || p.InvalidLimit != "limit: expected an integer or null, got number" {
			t.Errorf("included table limit: %+v; want a fraction diagnostic", p)
		}
	}
}

func TestSelectPermissionLimitYAMLAlignedGrants(t *testing.T) {
	t.Parallel()

	reader := func(limit *int) metadata.SelectPermission {
		return metadata.SelectPermission{
			Role: "reader",
			Permission: metadata.SelectPermissionConfig{
				Columns: []string{"id"}, Filter: map[string]any{}, Limit: limit,
			},
		}
	}

	// The typed decoder picks the last source. Aligned roles alone cannot
	// authorize replacing its cap with the first source's limit.
	const (
		header = `- name: default
  kind: postgres
  tables:
`
		aligned = header + `    - <<:
        - table: {%s}
          select_permissions:
            - {role: reader, permission: {columns: [id], filter: %s%s}}
        - table: {name: items, schema: public}
          select_permissions:
            - {role: reader, permission: {columns: [id], filter: {}, limit: 0}}
`
		identity = "name: items, schema: public"
		owner    = "{owner_id: {_eq: X-Hasura-User-Id}}"
	)

	for _, tt := range []struct {
		name, table, filter, limit string
		want                       *int
	}{
		{"other filter omits cap", identity, owner, "", new(0)},
		{"other filter clears cap", identity, owner, ", limit: null", new(0)},
		{"other filter raises cap", identity, owner, ", limit: 5", new(0)},
		{"other table omits cap", "name: other, schema: public", "{}", "", new(0)},
		{"other schema omits cap", "name: items, schema: other", "{}", "", new(0)},
		{"same grant omits cap", identity, "{}", "", nil},
		{"same grant raises cap", identity, "{}", ", limit: 5", new(5)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assertMergedGrants(
				t,
				fmt.Sprintf(aligned, tt.table, tt.filter, tt.limit),
				map[string][]metadata.SelectPermission{
					"items": {reader(tt.want)},
				},
			)
		})
	}

	t.Run("table schema alias", func(t *testing.T) {
		t.Parallel()

		const tables = header + `    - table: {name: first, schema: &schema public}
      select_permissions:
        - {role: reader, permission: {columns: [id], filter: {}}}
    - table: {name: items, schema: *schema}
      select_permissions:
        - {role: reader, permission: {columns: [id], filter: {}, limit: !!int "010"}}
`
		assertMergedGrants(t, tables, map[string][]metadata.SelectPermission{
			"first": {reader(nil)},
			"items": {reader(new(8))},
		})
	})
}

// Merge-key sequences resolve the limit like Hasura's CLI: entries apply in
// document order, and a merge takes the first merged mapping's limit, so a merge
// after an explicit limit overrides it.
func TestSelectPermissionLimitYAMLMergeSequences(t *testing.T) {
	t.Parallel()

	const source = `- name: default
  kind: postgres
  tables:
    - table: {schema: public, name: items}
      select_permissions:
        - role: first
          permission: &first {columns: [id], filter: {}, limit: 1}
        - role: second
          permission: &second {columns: [id], filter: {}, limit: 2}
        - role: first_wins
          permission: {<<: [*first, *second]}
        - role: reversed
          permission: {<<: [*second, *first]}
        - role: explicit
          permission: {<<: [*first, *second], limit: 3}
        - role: merge_after_explicit
          permission: {limit: 4, <<: *second}
        - role: sequence_after_explicit
          permission: {limit: 4, <<: [*first, *second]}
        - role: skips_unlimited
          permission: {<<: [{columns: [id], filter: {}}, *second]}
        - role: unlimited
          permission: {<<: [{columns: [id], filter: {}}]}
    - &shared
      table: {schema: public, name: shared}
      select_permissions:
        - role: reversed
          permission: {<<: [*second, *first]}
    - <<: [*shared]
      table: {schema: public, name: copied}
`

	type grants = []metadata.SelectPermission

	grant := func(role string, limit *int) metadata.SelectPermission {
		return metadata.SelectPermission{Role: role, Permission: metadata.SelectPermissionConfig{
			Columns: []string{"id"}, Filter: map[string]any{}, Limit: limit,
		}}
	}

	assertMergedGrants(t, source, map[string]grants{
		"items": {
			grant("first", new(1)),
			grant("second", new(2)),
			grant("first_wins", new(1)),
			grant(
				"reversed",
				new(2),
			),
			grant("explicit", new(3)),
			grant("merge_after_explicit", new(2)),
			grant(
				"sequence_after_explicit",
				new(1),
			),
			grant("skips_unlimited", new(2)),
			grant("unlimited", nil),
		},
		"shared": {grant("reversed", new(2))},
		"copied": {grant("reversed", new(2))},
	})

	const (
		header = `- name: default
  kind: postgres
  tables:
`
		whole = header + `    - table: {name: items, schema: public}
      select_permissions:
        - &reader
          role: reader
          permission: {columns: [id], filter: {}}
    - table: {name: archived, schema: public}
      select_permissions:
        - <<: [{permission: {columns: [%s], filter: {}, limit: 0}}, *reader]
`
		sibling = `        - {role: other, permission: {columns: [id], filter: {}, limit: 1}}
`
	)

	reader, denied := grant("reader", nil), grant("reader", new(0))

	other, editor := grant("other", new(1)), grant("editor", nil)
	for _, tt := range []struct {
		name, column, extra string
		want                grants
	}{
		{"whole permission", "id", "", grants{denied}},
		{"capped sibling", "id", sibling, grants{denied, other}},
		{"different columns", "title", "", grants{denied}},
		{"different columns with capped sibling", "title", sibling, grants{denied, other}},
		{"duplicate roles", "id", "        - *reader\n", grants{denied, reader}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assertMergedGrants(t, fmt.Sprintf(whole, tt.column)+tt.extra, map[string]grants{
				"items": {reader}, "archived": tt.want,
			})
		})
	}

	const (
		lists = `    - &tight
      table: {name: t1, schema: public}
      select_permissions:
        - {role: reader, permission: {columns: [id], filter: {}, limit: 0}}
        - {role: editor, permission: {columns: [id], filter: {}}}
    - &normal
      table: {name: t2, schema: public}
      select_permissions:
%s    - <<: [*tight, *normal]
      table: {name: t3, schema: public}
`
		read = `        - {role: reader, permission: {columns: [id], filter: {}}}
`
		edit = `        - {role: editor, permission: {columns: [id], filter: {}}}
`
		restricted = `        - {role: editor, permission: {columns: [id], filter: {id: {_lt: 5}}, limit: 2}}
`
		filteredRead = `        - {role: reader, permission: {columns: [id], filter: {id: {_lt: 5}}}}
`
	)

	filtered := grant("editor", new(2))
	filtered.Permission.Filter = map[string]any{"id": map[string]any{"_lt": int64(5)}}

	uncappedReader, cappedReader := grant("reader", nil), grant("reader", new(0))
	uncappedReader.Permission.Filter = filtered.Permission.Filter
	cappedReader.Permission.Filter = filtered.Permission.Filter

	for _, tt := range []struct {
		name, normal  string
		before, after grants
	}{
		{"same order", read + edit, grants{reader, editor}, grants{denied, editor}},
		{"reordered", edit + read, grants{editor, reader}, grants{editor, denied}},
		{"different sibling filter", restricted + read, grants{filtered, reader}, grants{filtered, denied}},
		{"same order, different filter", filteredRead + edit, grants{uncappedReader, editor}, grants{cappedReader, editor}},
		{"reordered, different filter", edit + filteredRead, grants{editor, uncappedReader}, grants{editor, cappedReader}},
		{"shorter", read, grants{reader}, grants{denied}},
		{"longer", sibling + read + edit, grants{other, reader, editor}, grants{other, denied, editor}},
		{"absent role", sibling + edit, grants{other, editor}, grants{other, editor}},
		{"duplicate decoded", read + read, grants{reader, reader}, grants{reader, reader}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assertMergedGrants(t, fmt.Sprintf(header+lists, tt.normal), map[string]grants{
				"t1": {denied, editor}, "t2": tt.before, "t3": tt.after,
			})
		})
	}

	const defaults = header + `    - table: {name: defaults, schema: public}
      select_permissions:
        - role: reader
          permission: &base {columns: [id], filter: &f {}}
`

	t.Run("reordered with shared filter", func(t *testing.T) {
		t.Parallel()

		aliased := strings.ReplaceAll(fmt.Sprintf(lists, edit+read), "filter: {}", "filter: *f")
		assertMergedGrants(t, defaults+aliased, map[string]grants{
			"defaults": {
				reader,
			},
			"t1": {denied, editor},
			"t2": {editor, reader},
			"t3": {editor, denied},
		})
	})

	const aliasedWhole = defaults + `    - table: {name: archived, schema: public}
      select_permissions:
        - <<: [{permission: {%s, limit: 0}}, {role: reader, permission: {columns: [id], filter: %s}}]
        - {role: editor, permission: {columns: [id], filter: &f {id: {_lt: 5}}}}
`

	filteredEditor := filtered
	filteredEditor.Permission.Limit = nil
	filteredReader := filteredEditor
	filteredReader.Role = "reader"
	filteredReader.Permission.Limit = new(0)

	for _, tt := range []struct {
		name, winning, decodedFilter string
		want                         metadata.SelectPermission
	}{
		{"aliased filter", "columns: [id], filter: *f", "{}", denied},
		{"merged base", "<<: *base", "{}", denied},
		{"first merged columns win", "<<: [*base, {columns: [title]}]", "{}", denied},
		{"different merged columns", "<<: [{columns: [title]}, *base]", "{}", denied},
		{"different scalar type", `<<: *base, filter: {id: {_lt: "5"}}`, "{id: {_lt: 5}}", filteredReader},
		{"different extension", "<<: *base, backend_only: true", "{}", denied},
		{"filter redefined after use", "columns: [id], filter: *f", "{id: {_lt: 5}}", filteredReader},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assertMergedGrants(
				t,
				fmt.Sprintf(aliasedWhole, tt.winning, tt.decodedFilter),
				map[string]grants{
					"defaults": {reader}, "archived": {tt.want, filteredEditor},
				},
			)
		})
	}

	// A matching grant takes the winning limit, not the smaller one. Other
	// grants keep the original limit even if the winning role has a zero cap.
	const (
		body = `- name: default
  kind: postgres
  tables:
    - <<:
        - table: {%s}
          select_permissions: [%s]
        - table: {name: items, schema: public}
          select_permissions:
            - {role: editor, permission: {columns: [id], filter: {}}}
            - {role: reader, permission: {columns: [id], filter: {}, limit: 2}}
`
		items = "name: items, schema: public"
		tight = `{role: reader, permission: {columns: [id], filter: {}, limit: 0}}`
	)
	for _, tt := range []struct {
		name, table, winning string
		want                 int
	}{
		{"higher cap", items, `{role: reader, permission: {columns: [id], filter: {}, limit: 5}}`, 5},
		{"different name", "name: other, schema: public", tight, 2},
		{"different schema", "name: items, schema: other", tight, 2},
		{"duplicate winner", items, tight + ", " + tight, 2},
		{"missing role key", items, `{permission: {columns: [id], filter: {}, limit: 0}}`, 2},
		{"filter", items, `{role: reader, permission: {columns: [id], filter: {id: {_lt: 5}}, limit: 0}}`, 2},
		{"columns", items, `{role: reader, permission: {columns: [title], filter: {}, limit: 0}}`, 2},
		{"computed", items, `{role: reader, permission: {columns: [id], filter: {}, computed_fields: [score], limit: 0}}`, 2},
		{"aggregation", items, `{role: reader, permission: {columns: [id], filter: {}, allow_aggregations: true, limit: 0}}`, 2},
		{"query roots", items, `{role: reader, permission: {columns: [id], filter: {}, query_root_fields: [], limit: 0}}`, 2},
		{"subscription roots", items, `{role: reader, permission: {columns: [id], filter: {}, subscription_root_fields: [], limit: 0}}`, 2},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assertMergedGrants(t, fmt.Sprintf(body, tt.table, tt.winning), map[string]grants{
				"items": {grant("reader", new(tt.want)), editor},
			})
		})
	}
}

func assertMergedGrants(t *testing.T, body string, want map[string][]metadata.SelectPermission) {
	t.Helper()

	m, snapshot := loadSelectLimitYAML(t, body, nil)

	fromSnapshot, err := metadata.FromHasuraJSON(snapshot)
	if err != nil {
		t.Fatalf("FromHasuraJSON: %v", err)
	}

	byRole := cmpopts.SortSlices(
		func(a, b metadata.SelectPermission) bool { return a.Role < b.Role },
	)
	for name, loaded := range map[string]*metadata.Metadata{"initial": m, "snapshot": fromSnapshot} {
		got := map[string][]metadata.SelectPermission{}
		for _, table := range loaded.Databases[0].Tables {
			if table.Table.Schema != "public" {
				t.Errorf("%s: unexpected table schema: %s", name, table.Table.Schema)
			}

			got[table.Table.Name] = table.SelectPermissions
		}

		if diff := cmp.Diff(want, got, byRole); diff != "" {
			t.Errorf("%s merged grants (-want +got):\n%s", name, diff)
		}
	}
}

func loadSelectLimitYAML(
	t *testing.T,
	body string,
	includes map[string]string,
) (*metadata.Metadata, []byte) {
	t.Helper()

	dir := t.TempDir()
	write := func(name, contents string) {
		t.Helper()

		path := filepath.Join(dir, "databases", name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("databases.yaml", body)

	for name, contents := range includes {
		write(name, contents)
	}

	src := source.NewFileMetadataSource(filepath.Join(dir, "metadata.yaml"))
	defer src.Close()

	m, err := src.InitialLoad(t.Context())
	if err != nil {
		t.Fatalf("InitialLoad: %v", err)
	}

	snapshot, _ := src.HasuraSnapshotJSON()

	return m, snapshot
}

func assertSelectLimitSnapshot(
	t *testing.T,
	snapshot []byte,
	raw string,
	want *int,
	wantKind string,
) {
	t.Helper()

	limit := ""
	if raw != "" {
		limit = `"limit":` + raw + ","
	}

	wantPermission := `"permission":{"columns":["id"],"filter":{},` + limit + `"backend_only":true}`
	if !strings.Contains(string(snapshot), wantPermission) {
		t.Errorf("Hasura snapshot = %s; want %s", snapshot, wantPermission)
	}

	m, err := metadata.FromHasuraJSON(snapshot)
	if err != nil {
		t.Fatalf("FromHasuraJSON (snapshot): %v", err)
	}

	assertSelectLimit(t, m, want, wantKind)
}

func assertSelectLimit(t *testing.T, m *metadata.Metadata, want *int, wantKind string) {
	t.Helper()

	permission := m.Databases[0].Tables[0].SelectPermissions[0].Permission
	if diff := cmp.Diff(want, permission.Limit); diff != "" {
		t.Errorf("limit (-want +got):\n%s", diff)
	}

	var reason string
	if wantKind != "" {
		reason = "limit: expected an integer or null, got " + wantKind
	}

	if permission.InvalidLimit != reason {
		t.Errorf("invalid limit reason = %q; want %q", permission.InvalidLimit, reason)
	}
}

func assertSelectLimitTOML(t *testing.T, m *metadata.Metadata, want *int, wantKind string) {
	t.Helper()

	encoded, err := metadata.MarshalTOML(m)
	if wantKind != "" {
		wantErr := `source "default" table "items" role "reader": limit: expected an integer or null, got ` + wantKind
		if err == nil || !strings.Contains(err.Error(), wantErr) || encoded != nil {
			t.Fatalf("TOML export = %q, %v; want %s and no output", encoded, err, wantErr)
		}

		return
	}

	if err != nil {
		t.Fatalf("MarshalTOML: %v", err)
	}

	if strings.Contains(string(encoded), "limit =") != (want != nil) {
		t.Errorf("TOML limit presence does not match native limit: %s", encoded)
	}

	got, err := loadSelectLimitTOML(t, encoded)
	if err != nil {
		t.Fatalf("FromDetect (exported TOML): %v", err)
	}

	assertSelectLimit(t, got, want, "")
}

func TestSelectPermissionLimitRejectsTOMLTypeMismatch(t *testing.T) {
	t.Parallel()

	const header = `[[databases]]
name = "default"
kind = "postgres"
[[databases.tables]]
table = {name = "items", schema = "public"}
[[databases.tables.select_permissions]]
role = "reader"
[databases.tables.select_permissions.permission]
columns = ["id"]
filter = {}
`

	tests := []struct{ name, line string }{
		{"string", `limit = "10"`},
		{"fraction", "limit = 1.5"},
		{"whole float", "limit = 10.0"},
		{"boolean", "limit = true"},
		{"array", "limit = [10]"},
		{"inline table", "limit = {}"},
		{"empty table", "[databases.tables.select_permissions.permission.limit]"},
		{"time", "limit = 10:00:00"},
		{"date", "limit = 2026-01-02"},
		{"local datetime", "limit = 2026-01-02T10:00:00"},
		{"offset datetime", "limit = 2026-01-02T10:00:00Z"},
		{"mixed case", "LiMiT = 10:00:00"},
		// go-toml lowercases the key, which differs from EqualFold for dotted I.
		{"quoted key", `"L\u0130MIT" = 10:00:00`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			path := filepath.Join(t.TempDir(), "metadata.toml")
			if err := os.WriteFile(path, []byte(header+tt.line+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}

			const want = `parsing TOML metadata: source "default" table "public.items" role "reader": limit: expected an integer`

			_, err := metadata.FromDetect(t.Context(), path)
			if err == nil || err.Error() != want {
				t.Errorf("FromDetect: got %v, want %s", err, want)
			}

			_, _, err = metadata.FromDetectWithHasura(t.Context(), path)
			if err == nil || err.Error() != want {
				t.Errorf("FromDetectWithHasura: got %v, want %s", err, want)
			}

			src := source.NewFileMetadataSource(path)
			defer src.Close()

			if _, err := src.InitialLoad(
				t.Context(),
			); err == nil ||
				!strings.HasSuffix(err.Error(), want) {
				t.Errorf("InitialLoad: got %v, want %s", err, want)
			}
		})
	}
}

func loadSelectLimitTOML(t *testing.T, encoded []byte) (*metadata.Metadata, error) {
	t.Helper()

	path := filepath.Join(t.TempDir(), "metadata.toml")
	if err := os.WriteFile(path, encoded, 0o600); err != nil {
		t.Fatal(err)
	}

	m, err := metadata.FromDetect(t.Context(), path)
	if err != nil {
		return nil, fmt.Errorf("loading TOML: %w", err)
	}

	return m, nil
}

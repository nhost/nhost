package controller_test

import (
	"net/http"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/nhost/nhost/services/constellation/controller"
	"github.com/nhost/nhost/services/constellation/internal/lib/testdb"
	"github.com/nhost/nhost/services/constellation/metadata"
)

const selectRowLimitParentDDL = `
CREATE TABLE parents (id integer primary key, key text);
INSERT INTO parents VALUES (1,'team-eng'),(2,'team-hr'),(3,'team-eng'),(4,NULL);`

const selectRowLimitKidSeed = `
INSERT INTO kids VALUES
  ('team-eng','team-eng','eng-2',1),('team-eng',NULL,'eng-1',1),
  ('team-hr','team-hr','hr-2',1),('team-hr',NULL,'hr-1',1),
  ('team-hr',NULL,'hr-hidden',0),
  ('TEAM-ENG',NULL,'variant-2',1),('Team-Eng',NULL,'variant-1',1);`

//nolint:tparallel,paralleltest // Reuse one controller and target pool per collation.
func TestSelectRowLimitRemoteRelationships(t *testing.T) {
	t.Parallel()

	source := testdb.SQLitePath(t, selectRowLimitParentDDL)
	for _, tc := range []struct {
		name, kind, schema, setup, collation string
	}{
		{"sqlite", "sqlite", "", "", " COLLATE NOCASE"},
		{"postgres", "postgres", "public", "", ""},
		{
			"postgres_ci", "postgres", "public",
			`CREATE COLLATION ci (provider = icu, locale = 'und-u-ks-level2', deterministic = false);`,
			" COLLATE ci",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ddl := tc.setup + `CREATE TABLE kids (key text` + tc.collation + `, object_key text unique,
				name text primary key, visible integer);`

			var target string
			if tc.kind == "sqlite" {
				target = testdb.SQLitePath(t, ddl, selectRowLimitKidSeed)
			} else {
				target = testdb.NewPostgres(t, ddl, selectRowLimitKidSeed).
					Config().
					ConnConfig.ConnString()
			}

			var requests atomic.Int64

			server := computedTeamServer(t, &requests)
			t.Cleanup(server.Close)

			md := bindingSelectRowLimitMetadata(source, target, tc.kind, tc.schema, server.URL)

			ctrl, err := newComputedController(t, md, false)
			if err != nil {
				t.Fatal(err)
			}

			if got := ctrl.Inconsistencies(); len(got) > 0 {
				t.Fatalf("unexpected inconsistencies: %+v", got)
			}

			checkSelectRowLimitRemoteResponses(t, newTestRouter(t, ctrl))
		})
	}
}

func bindingSelectRowLimitMetadata(
	source, target, kind, schema, remoteURL string,
) *metadata.Metadata {
	md := selectRowLimitRoutingMetadata(source, target, kind, schema)
	parents := &md.Databases[0].Tables[0]
	parents.RemoteRelationships[0].Definition.ToSource.FieldMapping["key"] = "object_key"
	zeroParent := parents.SelectPermissions[0]
	zeroParent.Role = "zero"
	parents.SelectPermissions = append(parents.SelectPermissions, zeroParent)

	kids := &md.Databases[1].Tables[0]
	for i := range kids.SelectPermissions {
		kids.SelectPermissions[i].Permission.Columns = []string{"key", "name", "object_key"}
	}

	kids.SelectPermissions[1].Permission.Limit = new(1)
	zeroKid := kids.SelectPermissions[1]
	zeroKid.Role = "zero"
	zeroKid.Permission.Limit = new(0)
	kids.SelectPermissions = append(kids.SelectPermissions, zeroKid)

	team := metadata.RemoteSchemaTypeRemoteRelationship{TypeName: "Team"}
	for _, rel := range parents.RemoteRelationships {
		to := rel.Definition.ToSource
		team.Relationships = append(team.Relationships, metadata.RemoteSchemaRelationshipDef{
			Name: rel.Name, Definition: metadata.RemoteSchemaRelationshipDefinition{
				ToSource: &metadata.RemoteSchemaToSourceRelationship{
					FieldMapping:     map[string]string{"id": to.FieldMapping["key"]},
					RelationshipType: to.RelationshipType, Source: to.Source,
					Table: metadata.RemoteSchemaTableRef{Schema: schema, Name: to.Table.Name},
				},
			},
		})
	}

	remote := metadata.RemoteSchemaMetadata{
		Name:                "teams",
		Definition:          metadata.RemoteSchemaDefinition{URL: metadata.EnvString(remoteURL)},
		RemoteRelationships: []metadata.RemoteSchemaTypeRemoteRelationship{team},
	}
	for _, role := range []string{"uncapped", "capped", "zero"} {
		remote.Permissions = append(remote.Permissions, metadata.RemoteSchemaPermission{
			Role: role, Definition: metadata.RemoteSchemaPermissionDef{Schema: computedTeamSchema},
		})
	}

	md.RemoteSchemas = []metadata.RemoteSchemaMetadata{remote}

	return md
}

func checkSelectRowLimitRemoteResponses(t *testing.T, router http.Handler) {
	t.Helper()

	const (
		remoteSelection = `{ object { name } array { name } }`
		selection       = `{ object { name } array(order_by:{name:desc}) { name } }`
	)
	for _, tc := range []struct {
		role    string
		eng, hr []string
	}{
		{"capped", []string{"eng-2"}, []string{"hr-2"}},
		{"zero", []string{}, []string{}},
		{"uncapped", []string{"eng-2", "eng-1"}, []string{"hr-2", "hr-1"}},
		{metadata.RoleAdmin, []string{"eng-2", "eng-1"}, []string{"hr-hidden", "hr-2", "hr-1"}},
	} {
		t.Run(tc.role, func(t *testing.T) {
			eng, hr := remoteLimitParent("eng-2", tc.eng), remoteLimitParent("hr-2", tc.hr)
			want := map[string]any{
				"parents": []any{eng, hr, eng, map[string]any{"object": nil, "array": nil}},
				"one":     []any{eng},
			}

			got := nullableOrderByResponse(t, router, tc.role, controller.GraphQLRequest{Query: `{
				parents(order_by:{id:asc}) ` + selection + `
				one:parents(where:{id:{_eq:1}}) ` + selection + `
				eng:team(id:"team-eng") ` + remoteSelection + `
				hr:team(id:"team-hr") ` + remoteSelection + `
			}`})
			if got.Errors != nil {
				t.Fatalf("unexpected errors: %+v", got.Errors)
			}

			data := mustTeamMap(t, got.Data)

			engNames, hrNames := tc.eng, tc.hr
			if tc.role == "capped" {
				// Remote-schema relationship fields have no order_by argument.
				engNames, hrNames = []string{"eng-1", "eng-2"}, []string{"hr-1", "hr-2"}
			}

			checkRemoteSchemaLimitParent(t, data["eng"], "eng-2", engNames, len(tc.eng))
			checkRemoteSchemaLimitParent(t, data["hr"], "hr-2", hrNames, len(tc.hr))
			delete(data, "eng")
			delete(data, "hr")

			if diff := cmp.Diff(want, data); diff != "" {
				t.Errorf("results (-want +got):\n%s", diff)
			}
		})
	}
}

func remoteLimitParent(object string, array []string) map[string]any {
	rows := make([]any, len(array))
	for i, name := range array {
		rows[i] = map[string]any{"name": name}
	}

	return map[string]any{"object": map[string]any{"name": object}, "array": rows}
}

func checkRemoteSchemaLimitParent(
	t *testing.T,
	data any,
	object string,
	allowed []string,
	wantCount int,
) {
	t.Helper()

	parent := mustTeamMap(t, data)
	if diff := cmp.Diff(map[string]any{"name": object}, parent["object"]); diff != "" {
		t.Errorf("remote object (-want +got):\n%s", diff)
	}

	rows := mustTeamList(t, parent["array"])
	if len(rows) != wantCount {
		t.Fatalf("remote array = %v, want %d rows", rows, wantCount)
	}

	seen := make(map[string]bool, len(rows))
	for _, row := range rows {
		name, _ := mustTeamMap(t, row)["name"].(string)
		if !slices.Contains(allowed, name) || seen[name] {
			t.Errorf("unexpected or repeated remote item %q in %v", name, rows)
		}

		seen[name] = true
	}
}

const selectRowLimitWindowKids = `INSERT INTO kids VALUES
  ('TEAM-ENG','A',1),('team-eng','B',1),('team-eng','C',1),('team-hr','D',1);`

// A cap must page like the client's own limit, even when target keys differ
// from the parent's only by case: capped and uncapped roles get the same rows
// for the same effective window, alone, with a duplicate key, and in a batch.
func TestSelectRowLimitRemoteWindow(t *testing.T) {
	t.Parallel()

	source := testdb.SQLitePath(t, selectRowLimitParentDDL)
	for _, tt := range []struct {
		kind, schema string
		newTarget    func(*testing.T) string
	}{
		{"sqlite", "", func(t *testing.T) string {
			t.Helper()

			return testdb.SQLitePath(t, `CREATE TABLE kids (
				key text COLLATE NOCASE, name text primary key, visible integer);`,
				selectRowLimitWindowKids)
		}},
		{"postgres", "public", func(t *testing.T) string {
			t.Helper()

			return testdb.NewPostgres(t, `
				CREATE COLLATION ci (provider = icu, locale = 'und-u-ks-level2', deterministic = false);
				CREATE TABLE kids (key text COLLATE ci, name text primary key, visible integer);`,
				selectRowLimitWindowKids,
			).Config().ConnConfig.ConnString()
		}},
	} {
		t.Run(tt.kind, func(t *testing.T) {
			t.Parallel()

			md := selectRowLimitRoutingMetadata(source, tt.newTarget(t), tt.kind, tt.schema)
			md.Databases[1].Tables[0].SelectPermissions[1].Permission.Limit = new(1)
			router := selectLimitRemoteRouter(t, md)

			page := func(window string) string {
				return `{
					one: parents(where:{id:{_eq:1}}) { ...page }
					duplicate: parents(where:{id:{_in:[1,3]}}) { ...page }
					batch: parents(where:{id:{_in:[1,2]}},order_by:{id:asc}) { ...page }
				} fragment page on parents { array(order_by:{name:asc}, ` + window + `) { name } }`
			}
			array := func(names ...string) map[string]any {
				rows := make([]any, len(names))
				for i, name := range names {
					rows[i] = map[string]any{"name": name}
				}

				return map[string]any{"array": rows}
			}

			// TEAM-ENG sorts first. Alone, it fills a one-row window and is then
			// dropped for not matching the parent's key; a batch keeps it.
			firstPage := map[string]any{
				"one": []any{array()}, "duplicate": []any{array(), array()},
				"batch": []any{array("A"), array("D")},
			}

			secondPage := map[string]any{
				"one": []any{array("B")}, "duplicate": []any{array("B"), array("B")},
				"batch": []any{array("B"), array()},
			}
			for _, tc := range []struct {
				capped, uncapped string
				want             map[string]any
			}{
				{"limit:5", "limit:1", firstPage},
				{"offset:1, limit:5", "offset:1, limit:1", secondPage},
				{"offset:1", "offset:1, limit:1", secondPage},
			} {
				t.Run(tc.capped, func(t *testing.T) {
					t.Parallel()

					checkRemoteLimitData(t, router, "capped", page(tc.capped), tc.want)
					checkRemoteLimitData(t, router, "uncapped", page(tc.uncapped), tc.want)
				})
			}
		})
	}
}

func TestSelectRowLimitRemoteWindowSQLite(t *testing.T) {
	t.Parallel()

	source := testdb.SQLitePath(t, selectRowLimitParentDDL)
	target := testdb.SQLitePath(t, `CREATE TABLE kids (
		key text COLLATE NOCASE, name text primary key, visible integer);
		INSERT INTO kids VALUES ('TEAM-ENG','A',1),('team-eng','B',1);`)
	md := selectRowLimitRoutingMetadata(source, target, "sqlite", "")
	md.Databases[1].Tables[0].SelectPermissions[1].Permission.Limit = new(1)
	router := selectLimitRemoteRouter(t, md)

	const query = `query Page($n:Int=1) {
		parents(where:{id:{_in:[1]}}) { ...page }
		duplicate: parents(where:{id:{_in:[1,3]}}) { ...page }
	} fragment page on parents {
		plain: array(order_by:{name:asc}) { name }
		nullable: array(order_by:{name:asc},limit:null) { name }
		offset: array(order_by:{name:asc},offset:null) { name }
		variable: array(order_by:{name:asc},limit:$n) { name }
	}`

	exact := []any{map[string]any{"name": "B"}}
	for _, tt := range []struct {
		name, role   string
		variables    map[string]any
		wantVariable []any
	}{
		{"null overrides default", "capped", map[string]any{"n": nil}, exact},
		{"default pages before stitching", "capped", nil, []any{}},
		{"zero", "capped", map[string]any{"n": 0}, []any{}},
		{"uncapped", "uncapped", map[string]any{"n": nil}, exact},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := nullableOrderByResponse(t, router, tt.role, controller.GraphQLRequest{
				Query: query, Variables: tt.variables,
			})
			if got.Errors != nil {
				t.Fatalf("unexpected errors: %+v", got.Errors)
			}

			page := map[string]any{
				"plain": exact, "nullable": exact, "offset": exact, "variable": tt.wantVariable,
			}

			want := map[string]any{"parents": []any{page}, "duplicate": []any{page, page}}
			if diff := cmp.Diff(want, got.Data); diff != "" {
				t.Errorf("results (-want +got):\n%s", diff)
			}
		})
	}

	invalid := nullableOrderByResponse(t, router, "capped", controller.GraphQLRequest{
		Query: `{ parents(where:{id:{_eq:1}}) { array(limit:-1) { name } } }`,
	})

	errs := mustTeamList(t, invalid.Errors)
	if len(errs) != 1 || invalid.Data != nil ||
		mustTeamMap(t, mustTeamMap(t, errs[0])["extensions"])["code"] != "validation-failed" {
		t.Fatalf("expected negative limit validation error, got %+v", invalid)
	}
}

func TestSelectRowLimitRemoteRenamedJSON(t *testing.T) {
	t.Parallel()

	missing := map[string]any{"id": float64(1), "object": nil, "array": []any{}}

	match := map[string]any{"name": "match"}
	for _, tt := range []struct {
		name   string
		limit  int
		filter map[string]any
		object any
		array  []any
	}{
		{"one", 1, map[string]any{}, match, []any{match}},
		{"zero exempts only object", 0, map[string]any{}, match, []any{}},
		{"object still filtered", 0, map[string]any{"name": map[string]any{"_neq": "match"}}, nil, []any{}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			source := testdb.SQLitePath(t, `CREATE TABLE parents (id integer primary key, key text);
				INSERT INTO parents VALUES (1,'team-eng'),(2,'other');`)
			target := testdb.SQLitePath(t, `CREATE TABLE kids (key JSON, name text primary key);
				INSERT INTO kids VALUES ('"other"','match');`)
			md := selectRowLimitRoutingMetadata(source, target, "sqlite", "")
			md.Databases[1].Customization = metadata.Customization{}
			kids := &md.Databases[1].Tables[0]
			kids.Configuration.CustomName = "Kid"

			kids.Configuration.CustomRootFields.Select = "kids"
			for i := range kids.SelectPermissions {
				kids.SelectPermissions[i].Permission.Filter = tt.filter
			}

			kids.SelectPermissions[1].Permission.Limit = new(tt.limit)
			router := selectLimitRemoteRouter(t, md)

			const single = `{ parents(where:{id:{_in:[1]}}) { id object { name } array { name } } }`
			for _, role := range []string{"uncapped", "capped"} {
				checkRemoteLimitData(
					t,
					router,
					role,
					single,
					map[string]any{"parents": []any{missing}},
				)
			}

			checkRemoteLimitData(t, router, "capped",
				`{ parents(order_by:{id:asc}) { id object { name } array { name } } }`,
				map[string]any{"parents": []any{
					missing,
					map[string]any{"id": float64(2), "object": tt.object, "array": tt.array},
				}})
		})
	}
}

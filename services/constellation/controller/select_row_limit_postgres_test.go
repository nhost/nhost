package controller_test

import (
	"net/http"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/nhost/nhost/services/constellation/controller"
	"github.com/nhost/nhost/services/constellation/internal/lib/testdb"
	"github.com/nhost/nhost/services/constellation/metadata"
)

func postgresLimitMetadata(source, target string) *metadata.Metadata {
	md := selectRowLimitRoutingMetadata(source, target, "postgres", "public")
	md.Databases[0].Kind = "postgres"
	md.Databases[0].Tables[0].Table.Schema = "public"
	md.Databases[1].Customization = metadata.Customization{}
	md.Databases[1].Tables[0].SelectPermissions[1].Permission.Limit = new(1)

	return md
}

func selectLimitRemoteRouter(t *testing.T, md *metadata.Metadata) http.Handler {
	t.Helper()

	ctrl, err := newComputedController(t, md, false)
	if err != nil {
		t.Fatal(err)
	}

	if inc := ctrl.Inconsistencies(); len(inc) > 0 {
		t.Fatalf("unexpected inconsistencies: %+v", inc)
	}

	return newTestRouter(t, ctrl)
}

func checkRemoteLimitData(
	t *testing.T,
	router http.Handler,
	role, query string,
	want map[string]any,
) {
	t.Helper()

	got := nullableOrderByResponse(t, router, role, controller.GraphQLRequest{Query: query})
	if got.Errors != nil {
		t.Fatalf("role %s: unexpected errors: %+v", role, got.Errors)
	}

	if diff := cmp.Diff(want, got.Data); diff != "" {
		t.Errorf("role %s: results (-want +got):\n%s", role, diff)
	}
}

//nolint:paralleltest,tparallel // Run one source and target pair at a time within the testdb budget.
func TestSelectRowLimitProjectedKeys(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name, parent, earlier, valid string
	}{
		{"interval", `interval '1 month'`, `interval '30 days'`, `interval '1 month'`},
		{"bpchar", `'A'::char(2)`, `'A'::char(3)`, `'A'::char(2)`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := testdb.NewPostgres(
				t,
				`CREATE VIEW parents AS SELECT 1 AS id, `+tc.parent+` AS key;`,
			)
			target := testdb.NewPostgres(t, `CREATE VIEW kids AS
				SELECT `+tc.earlier+` AS key, 'earlier'::text AS name, 1 AS visible
				UNION ALL SELECT `+tc.valid+`, 'valid', 1;`)
			md := postgresLimitMetadata(source.Config().ConnString(), target.Config().ConnString())
			router := selectLimitRemoteRouter(t, md)

			want := map[string]any{"parents": []any{map[string]any{
				"array": []any{map[string]any{"name": "valid"}},
			}}}
			for _, role := range []string{"uncapped", "capped"} {
				checkRemoteLimitData(t, router, role,
					`{ parents { array(order_by:{name:asc}) { name } } }`, want)
			}
		})
	}
}

func TestSelectRowLimitRemotePage(t *testing.T) {
	t.Parallel()

	source := testdb.SQLitePath(t, selectRowLimitParentDDL)
	target := testdb.NewPostgres(t, `
		CREATE COLLATION ci (provider = icu, locale = 'und-u-ks-level2', deterministic = false);
		CREATE TABLE kids (key text COLLATE ci, name text primary key, visible integer);
		INSERT INTO kids VALUES ('TEAM-ENG','A',1),('team-eng','B',1),('team-eng','C',1),('team-hr','D',1);`)
	md := selectRowLimitRoutingMetadata(source, target.Config().ConnString(), "postgres", "public")
	router := selectLimitRemoteRouter(t, md)

	const query = `{
		one: parents(where:{id:{_eq:1}}) { ...page }
		duplicate: parents(where:{id:{_in:[1,3]}}) { ...page }
		batch: parents(where:{id:{_in:[1,2]}},order_by:{id:asc}) { ...page }
	} fragment page on parents { array(order_by:{name:asc}, offset:1, limit:1) { name } }`

	eng := map[string]any{"array": []any{map[string]any{"name": "B"}}}

	want := map[string]any{
		"one": []any{eng}, "duplicate": []any{eng, eng},
		"batch": []any{eng, map[string]any{"array": []any{}}},
	}
	for _, role := range []string{"uncapped", "capped"} {
		checkRemoteLimitData(t, router, role, query, want)
	}
}

//nolint:paralleltest,tparallel // Each PostGIS case uses two databases and their controller pools.
func TestSelectRowLimitSpatialKeys(t *testing.T) {
	t.Parallel()

	for _, typ := range []string{"geometry", "geography"} {
		t.Run(typ, func(t *testing.T) {
			source := testdb.NewPostgres(t, `CREATE EXTENSION IF NOT EXISTS postgis;
				CREATE TABLE parents (id integer primary key, key `+typ+`(Point,4326)
					DEFAULT ST_SetSRID(ST_Point(1,2),4326));
				INSERT INTO parents VALUES (1,DEFAULT),(2,ST_SetSRID(ST_Point(3,4),4326));`)
			target := testdb.NewPostgres(t, `CREATE EXTENSION IF NOT EXISTS postgis;
				CREATE TABLE kids (key `+typ+`(Point,4326), name text primary key, visible integer);
				INSERT INTO kids VALUES (ST_SetSRID(ST_Point(1,2),4326),'first',1),
					(ST_SetSRID(ST_Point(3,4),4326),'second',1),
					(ST_SetSRID(ST_Point(1,2),4326),'excluded',0);`)
			md := postgresLimitMetadata(source.Config().ConnString(), target.Config().ConnString())
			parents := &md.Databases[0].Tables[0]

			parents.InsertPermissions = []metadata.InsertPermission{
				{
					Role:       "capped",
					Permission: metadata.InsertPermissionConfig{Columns: []string{"id"}},
				},
			}
			zeroParent := parents.SelectPermissions[1]
			zeroParent.Role = "zero"
			parents.SelectPermissions = append(parents.SelectPermissions, zeroParent)

			kids := &md.Databases[1].Tables[0]
			zeroKid := kids.SelectPermissions[1]
			zeroKid.Role = "zero"
			zeroKid.Permission.Limit = new(0)
			kids.SelectPermissions = append(kids.SelectPermissions, zeroKid)

			router := selectLimitRemoteRouter(t, md)
			checkSpatialLimitReads(t, router)
			checkRemoteLimitData(t, router, "capped", `mutation {
				insert_parents(objects:[{id:11}]) { returning { object { name } array { name } } }
			}`, map[string]any{"insert_parents": map[string]any{
				"returning": []any{remoteLimitParent("first", []string{"first"})},
			}})

			invalid := nullableOrderByResponse(
				t,
				router,
				"capped",
				controller.GraphQLRequest{Query: `mutation {
				insert_parents(objects:[{id:12}]) { returning { array(limit:-1) { name } } }
			}`},
			)
			if invalid.Errors == nil {
				t.Fatal("expected invalid remote pagination to fail before the insert")
			}

			var ids []int32

			row := source.QueryRow(
				t.Context(),
				"SELECT array_agg(id ORDER BY id) FROM parents WHERE id >= 11",
			)
			if err := row.Scan(&ids); err != nil {
				t.Fatal(err)
			}

			if diff := cmp.Diff([]int32{11}, ids); diff != "" {
				t.Errorf("committed parents (-want +got):\n%s", diff)
			}
		})
	}
}

func checkSpatialLimitReads(t *testing.T, router http.Handler) {
	t.Helper()

	const query = `{
		one: parents(where:{id:{_eq:1}}) { object { name } array { name } }
		batch: parents(order_by:{id:asc}) { object { name } array(order_by:{name:asc}) { name } }
	}`
	for _, tc := range []struct {
		role          string
		first, second []string
	}{
		{"uncapped", []string{"first"}, []string{"second"}},
		{"capped", []string{"first"}, []string{"second"}},
		{"zero", []string{}, []string{}},
	} {
		first := remoteLimitParent("first", tc.first)
		second := remoteLimitParent("second", tc.second)
		checkRemoteLimitData(t, router, tc.role, query, map[string]any{
			"one": []any{first}, "batch": []any{first, second},
		})
	}
}

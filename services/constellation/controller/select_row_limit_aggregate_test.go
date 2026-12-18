package controller_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/nhost/nhost/services/constellation/controller"
	"github.com/nhost/nhost/services/constellation/internal/lib/testdb"
	"github.com/nhost/nhost/services/constellation/metadata"
)

//nolint:tparallel // Run role/window cases serially against the shared controller and its pools.
func TestSelectRowLimitRemoteAggregates(t *testing.T) {
	t.Parallel()

	source := testdb.SQLitePath(t, `
		CREATE TABLE parents (id integer primary key, key text);
		INSERT INTO parents VALUES (1,'eng'),(2,'hr'),(3,'missing');`)

	target := testdb.NewPostgres(t, `
		CREATE TABLE kids (key text, name text primary key, visible integer, __cs_rn integer DEFAULT 100);
		INSERT INTO kids (key,name,visible) VALUES ('eng','eng-1',1),('eng','eng-2',1),('eng','eng-3',1),
		                        ('hr','hr-1',1),('hr','hr-2',1),('hr','hr-hidden',0);`,
	).Config().ConnConfig.ConnString()

	md := selectRowLimitRoutingMetadata(source, target, "postgres", "public")
	md.Databases[0].Tables[0].InsertPermissions = []metadata.InsertPermission{
		{
			Role:       "capped",
			Permission: metadata.InsertPermissionConfig{Columns: []string{"id", "key"}},
		},
	}
	kids := &md.Databases[1].Tables[0]
	// The projected SQL column must not hide the generated row number.
	kids.Configuration.ColumnConfig = map[string]metadata.ColumnConfig{
		"__cs_rn": {CustomName: "row_hint"},
	}
	perms := kids.SelectPermissions
	perms[0].Permission.AllowAggregations = true
	perms[1].Permission.AllowAggregations = true
	perms[1].Permission.Limit = new(1)

	ctrl, err := newComputedController(t, md, false)
	if err != nil {
		t.Fatal(err)
	}

	if got := ctrl.Inconsistencies(); len(got) > 0 {
		t.Fatalf("unexpected inconsistencies: %+v", got)
	}

	router := newTestRouter(t, ctrl)
	checkRemoteAggregateLimits(t, router)
	checkRemoteAggregateLimitPrevalidation(t, router)
}

func checkRemoteAggregateLimits(t *testing.T, router http.Handler) {
	t.Helper()

	for _, tt := range []struct {
		name, role, window string
		eng, hr            map[string]any
	}{
		{"cap only", "capped", "", remoteLimitAggregate(3, "eng-3"), remoteLimitAggregate(2, "hr-2")},
		{"offset and limit", "capped", ",offset:1,limit:3", remoteLimitAggregate(2, "eng-2"), remoteLimitAggregate(1, "hr-1")},
		{"offset past end", "capped", ",offset:2", remoteLimitAggregate(1, "eng-1"), remoteLimitAggregate(0)},
		{"uncapped", "uncapped", "", remoteLimitAggregate(3, "eng-3", "eng-2", "eng-1"), remoteLimitAggregate(2, "hr-2", "hr-1")},
		{"admin", metadata.RoleAdmin, "", remoteLimitAggregate(3, "eng-3", "eng-2", "eng-1"), remoteLimitAggregate(3, "hr-hidden", "hr-2", "hr-1")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := nullableOrderByResponse(
				t,
				router,
				tt.role,
				controller.GraphQLRequest{Query: fmt.Sprintf(`{
				parents(order_by:{id:asc}) { array_aggregate(order_by:{name:desc}%s) {
					... on Tkids_aggregate { aggregate { count } sample:nodes { name } }
				} }
			}`, tt.window)},
			)
			if got.Errors != nil {
				t.Fatalf("unexpected errors: %+v", got.Errors)
			}

			want := map[string]any{"parents": []any{
				map[string]any{"array_aggregate": tt.eng},
				map[string]any{"array_aggregate": tt.hr},
				map[string]any{"array_aggregate": remoteLimitAggregate(0)},
			}}
			if diff := cmp.Diff(want, got.Data); diff != "" {
				t.Errorf("results (-want +got):\n%s", diff)
			}
		})
	}
}

func remoteLimitAggregate(count float64, names ...string) map[string]any {
	nodes := make([]any, len(names))
	for i, name := range names {
		nodes[i] = map[string]any{"name": name}
	}

	return map[string]any{"aggregate": map[string]any{"count": count}, "sample": nodes}
}

func checkRemoteAggregateLimitPrevalidation(t *testing.T, router http.Handler) {
	t.Helper()

	got := nullableOrderByResponse(t, router, "capped", controller.GraphQLRequest{Query: `mutation {
		insert_parents(objects:[{id:10,key:"eng"}]) { returning {
			array_aggregate(limit:-1) { nodes { name } }
		} }
	}`})

	errs := mustTeamList(t, got.Errors)
	if len(errs) != 1 || got.Data != nil {
		t.Fatalf("expected a prevalidation error, got %+v", got)
	}

	extensions := mustTeamMap(t, mustTeamMap(t, errs[0])["extensions"])
	if extensions["code"] != "validation-failed" || !strings.Contains(
		fmt.Sprint(extensions["path"]), "returning.selectionSet.array_aggregate.args.limit",
	) {
		t.Fatalf("expected limit validation at the remote selection, got %+v", errs)
	}
}

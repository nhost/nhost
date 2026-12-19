package sql_test

import (
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"errors"
	"log/slog"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/vektah/gqlparser/v2"

	"github.com/nhost/nhost/services/constellation/connector/schemamerge"
	"github.com/nhost/nhost/services/constellation/internal/lib/testdb"
	"github.com/nhost/nhost/services/constellation/metadata"
)

const columnComparisonInsertDDL = `
CREATE TABLE public.clubs (
	id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
	saas_lifecycle_status text NOT NULL
);
CREATE TABLE public.waters (
	id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
	club_id uuid NOT NULL REFERENCES public.clubs(id)
);
CREATE TABLE public.club_stocking_plans (
	id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
	club_id uuid NOT NULL REFERENCES public.clubs(id),
	water_id uuid NOT NULL REFERENCES public.waters(id)
);
INSERT INTO public.clubs (id, saas_lifecycle_status) VALUES
	('00000000-0000-0000-0000-000000000001', 'active'),
	('00000000-0000-0000-0000-000000000002', 'test'),
	('00000000-0000-0000-0000-000000000003', 'archived');
INSERT INTO public.waters (id, club_id) VALUES
	('10000000-0000-0000-0000-000000000001', '00000000-0000-0000-0000-000000000001'),
	('10000000-0000-0000-0000-000000000002', '00000000-0000-0000-0000-000000000002'),
	('10000000-0000-0000-0000-000000000003', '00000000-0000-0000-0000-000000000003');
`

const columnComparisonInsertMetadata = `{
	"version": 3,
	"sources": [{
		"name": "default",
		"kind": "postgres",
		"tables": [
			{"table": {"schema": "public", "name": "clubs"}},
			{"table": {"schema": "public", "name": "waters"}},
			{
				"table": {"schema": "public", "name": "club_stocking_plans"},
				"object_relationships": [
					{"name": "water", "using": {"foreign_key_constraint_on": "water_id"}},
					{"name": "club", "using": {"foreign_key_constraint_on": "club_id"}}
				],
				"select_permissions": [{
					"role": "user",
					"permission": {"columns": ["id"], "filter": {}}
				}],
				"insert_permissions": [{
					"role": "user",
					"permission": {
						"columns": ["club_id", "water_id"],
						"check": {
							"_and": [
								{"water": {"club_id": {"_ceq": ["$", "club_id"]}}},
								{"club": {"saas_lifecycle_status": {"_in": ["test", "active"]}}}
							]
						}
					}
				}]
			}
		]
	}]
}`

//nolint:tparallel // Run the cases serially against one database fixture.
func TestColumnComparisonInsertCheck(t *testing.T) {
	t.Parallel()

	db := testdb.NewPostgres(t, columnComparisonInsertDDL)

	md, err := metadata.FromHasuraJSON([]byte(columnComparisonInsertMetadata))
	if err != nil {
		t.Fatal(err)
	}

	conn, inc := permissionConnector(t, &md.Databases[0], db.Config().ConnString())
	if inconsistencies := inc.Snapshot(); len(inconsistencies) != 0 {
		t.Fatalf("unexpected metadata inconsistencies: %+v", inconsistencies)
	}

	schemas, err := conn.GetSchema()
	if err != nil {
		t.Fatal(err)
	}

	_, schema, err := schemamerge.BuildValidatedSchema(schemas["user"], "user")
	if err != nil {
		t.Fatal(err)
	}

	doc, errs := gqlparser.LoadQueryWithRules(schema, `
		mutation($clubID: uuid!, $waterID: uuid!) {
			insert_club_stocking_plans(objects: [{club_id: $clubID, water_id: $waterID}]) {
				affected_rows
			}
		}
	`, nil)
	if errs != nil {
		t.Fatal(errs)
	}

	tests := []struct {
		name, clubID, waterID string
		wantRows              int
	}{
		{
			"active club",
			"00000000-0000-0000-0000-000000000001",
			"10000000-0000-0000-0000-000000000001",
			1,
		},
		{
			"test club",
			"00000000-0000-0000-0000-000000000002",
			"10000000-0000-0000-0000-000000000002",
			1,
		},
		{
			"water belongs to a different club",
			"00000000-0000-0000-0000-000000000001",
			"10000000-0000-0000-0000-000000000002",
			0,
		},
		{
			"archived club",
			"00000000-0000-0000-0000-000000000003",
			"10000000-0000-0000-0000-000000000003",
			0,
		},
	}

	//nolint:paralleltest // The cases share the database and connector.
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			variables := map[string]any{"clubID": tt.clubID, "waterID": tt.waterID}
			result, err := conn.Execute(t.Context(), doc.Operations[0], doc.Fragments,
				variables, "user", nil, slog.New(slog.DiscardHandler))

			assertColumnComparisonInsert(t, result["insert_club_stocking_plans"], err, tt.wantRows)

			var stored int
			if err := db.QueryRow(t.Context(), `
				SELECT count(*) FROM public.club_stocking_plans WHERE club_id = $1 AND water_id = $2
			`, tt.clubID, tt.waterID).Scan(&stored); err != nil {
				t.Fatal(err)
			}

			if stored != tt.wantRows {
				t.Errorf("stored rows = %d, want %d", stored, tt.wantRows)
			}
		})
	}
}

func assertColumnComparisonInsert(t *testing.T, data any, err error, wantRows int) {
	t.Helper()

	if wantRows == 0 {
		pgErr, ok := errors.AsType[*pgconn.PgError](err)
		if !ok || pgErr.Code != "ZZ901" {
			t.Fatalf("insert error = %v, want permission denial ZZ901", err)
		}

		return
	}

	if err != nil {
		t.Fatal(err)
	}

	raw, ok := data.(jsontext.Value)
	if !ok {
		t.Fatalf("insert result type = %T, want jsontext.Value", data)
	}

	var result struct {
		AffectedRows int `json:"affected_rows"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}

	if result.AffectedRows != wantRows {
		t.Errorf("affected_rows = %d, want %d", result.AffectedRows, wantRows)
	}
}

package sql_test

import (
	"slices"
	"testing"

	csql "github.com/nhost/nhost/services/constellation/connector/sql"
	"github.com/nhost/nhost/services/constellation/connector/sql/postgres"
	"github.com/nhost/nhost/services/constellation/internal/lib/testdb"
	"github.com/nhost/nhost/services/constellation/metadata"
)

const uniqueIndexSchemaDDL = `
CREATE TABLE public.apps (
    id uuid PRIMARY KEY,
    subdomain text UNIQUE,
    parent_app_id uuid,
    branch_source_type text,
    branch_source_id text,
    github_repository_id bigint
);
CREATE UNIQUE INDEX apps_parent_app_id_branch_source_repo_uniq
    ON public.apps (parent_app_id, branch_source_type, branch_source_id, github_repository_id)
    WHERE (parent_app_id IS NOT NULL);
CREATE INDEX apps_branch_source_idx ON public.apps (branch_source_id);

CREATE TABLE public.labels (name text);
CREATE UNIQUE INDEX labels_lower_name_uniq ON public.labels (lower(name));
`

func TestPostgresSchemaIncludesStandaloneUniqueIndexes(t *testing.T) {
	t.Parallel()

	seed := testdb.NewPostgres(t, uniqueIndexSchemaDDL)

	pool, err := postgres.Open(t.Context(), seed.Config().ConnConfig.ConnString())
	if err != nil {
		t.Fatalf("open PostgreSQL pool: %v", err)
	}

	driver := postgres.NewClient(pool)
	t.Cleanup(driver.Close)

	conn, err := csql.NewConnector(t.Context(), driver, &metadata.DatabaseMetadata{
		Name: "default",
		Kind: "postgres",
		Tables: []metadata.TableMetadata{
			{Table: metadata.TableSource{Schema: "public", Name: "apps"}},
			{Table: metadata.TableSource{Schema: "public", Name: "labels"}},
		},
	}, nil, nil)
	if err != nil {
		t.Fatalf("build connector: %v", err)
	}

	schemas, err := conn.GetSchema()
	if err != nil {
		t.Fatalf("get connector schema: %v", err)
	}

	if schemas["admin"] == nil {
		t.Fatal("missing admin schema")
	}

	defs := schemas["admin"].ToAST().Definitions
	tests := []struct {
		table string
		want  []string
	}{
		{
			table: "apps",
			want: []string{
				"apps_parent_app_id_branch_source_repo_uniq", "apps_pkey", "apps_subdomain_key",
			},
		},
		{table: "labels", want: []string{"labels_lower_name_uniq"}},
	}

	for _, tt := range tests {
		t.Run(tt.table, func(t *testing.T) {
			t.Parallel()

			enum := defs.ForName(tt.table + "_constraint")
			if enum == nil {
				t.Fatalf("missing %s_constraint enum", tt.table)
			}

			names := make([]string, 0, len(enum.EnumValues))
			for _, value := range enum.EnumValues {
				names = append(names, value.Name)
			}

			slices.Sort(names)

			if !slices.Equal(names, tt.want) {
				t.Errorf("%s_constraint = %v, want %v", tt.table, names, tt.want)
			}
		})
	}
}

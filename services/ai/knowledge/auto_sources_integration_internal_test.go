//go:build integration

package knowledge

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/uuid"
	"github.com/nhost/nhost/services/ai/autoai/embeddings"
	"github.com/nhost/nhost/services/ai/hasura"
	"github.com/nhost/nhost/services/ai/knowledge/knowledgetest"
)

// Point only the inventory at this test's disposable source. Neither the
// worker configuration nor any other ai table is tracked on that source.
type fixtureInventory struct {
	admin  *hasura.Client
	source string
}

func (f fixtureInventory) AutoEmbeddingSources(
	ctx context.Context,
	_ string,
) ([]hasura.EmbeddingSource, error) {
	sources, err := f.admin.AutoEmbeddingSources(ctx, f.source)
	if err != nil {
		return nil, fmt.Errorf("loading fixture source: %w", err)
	}

	return sources, nil
}

const movieSchema = `CREATE EXTENSION vector;
CREATE EXTENSION citext;
CREATE SCHEMA ai;
CREATE TABLE ai.auto_embeddings_configuration(
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(), schema_name text DEFAULT 'public',
  table_name text, column_name text DEFAULT 'embedding', query text, mutation text,
  provider text DEFAULT 'local', model text DEFAULT 'demo', dimensions integer DEFAULT 3);
CREATE TABLE films(movie_id integer PRIMARY KEY, title text, synopsis text, embedding vector(3), outdated boolean,
  country char(2), rating double precision, popularity real, runtime smallint, genre citext);
CREATE TABLE composite(movie_id integer, title text, embedding vector(3), PRIMARY KEY(movie_id,title));
CREATE TABLE plain(movie_id integer PRIMARY KEY, title text, embedding text);
INSERT INTO ai.auto_embeddings_configuration(table_name, query, mutation)
SELECT t, 'query Work { rows:filmList(where:{stale:{_eq:true}}){
  id:movieID label:title plot country rating popularity runtime genre }}',
 'mutation Save($id:Int!, $embeddings:vector){saveFilm(pk_columns:{movieID:$id},_set:{features:$embeddings}){__typename}}'
FROM unnest(ARRAY['films','composite','plain']) t;`

//nolint:paralleltest // Ordered role changes and inventory reconciliation on a disposable Hasura source.
func TestKnowledgeAutoSources(t *testing.T) {
	f := knowledgetest.New(t)
	admin := hasura.NewClient(
		&http.Client{Timeout: inventoryTimeout},
		knowledgetest.GraphQLURL,
		nil,
		hasura.WithAdminSecret(f.AdminHeaders().Get("X-Hasura-Admin-Secret")),
	)
	inventory := fixtureInventory{admin: admin, source: f.Source}

	if _, err := f.DB.ExecContext(t.Context(), movieSchema); err != nil {
		t.Fatal(err)
	}

	table := map[string]string{"schema": "public", "name": "films"}
	f.Metadata(t, "pg_track_table", map[string]any{
		"source": f.Source, "table": table, "configuration": map[string]any{
			"custom_name": "Film",
			"custom_root_fields": map[string]string{
				"select":       "filmList",
				"update_by_pk": "saveFilm",
			},
			"column_config": map[string]any{
				"movie_id": map[string]string{
					"custom_name": "movieID",
				},
				"synopsis": map[string]string{"custom_name": "plot"},
				"embedding": map[string]string{
					"custom_name": "features",
				},
				"outdated": map[string]string{"custom_name": "stale"},
			},
		},
	})

	for _, name := range []string{"composite", "plain"} {
		f.Metadata(
			t,
			"pg_track_table",
			map[string]any{
				"source": f.Source,
				"table":  map[string]string{"name": name, "schema": "public"},
			},
		)
	}

	filmColumns := []string{
		"movie_id",
		"title",
		"synopsis",
		"embedding",
		"country",
		"rating",
		"popularity",
		"runtime",
		"genre",
	}
	for role, columns := range map[string][]string{
		"all":     append(filmColumns, "outdated"),
		"limited": {"movie_id", "title", "embedding", "outdated"},
		"nokey":   {"title", "synopsis", "embedding", "outdated"},
		"nostale": filmColumns,
		"text":    {"movie_id", "title", "synopsis"},
	} {
		f.Metadata(t, "pg_create_select_permission", map[string]any{
			"source": f.Source, "table": table, "role": f.Source + role,
			"permission": map[string]any{"columns": columns, "filter": map[string]any{}},
		})
	}

	client, err := newGraphQLClient(knowledgetest.GraphQLURL)
	if err != nil {
		t.Fatal(err)
	}

	s := &Service{client: client}
	logger := slog.New(slog.DiscardHandler)
	refresh := func(want int) {
		t.Helper()
		s.auto.refresh(t.Context(), inventory, logger)

		snapshot := s.auto.current.Load()
		if !snapshot.ready || len(snapshot.sources) != want {
			t.Fatalf(
				"mapped %d sources, want %d (ready=%t)",
				len(snapshot.sources),
				want,
				snapshot.ready,
			)
		}
	}

	rows, err := inventory.AutoEmbeddingSources(t.Context(), f.Source)
	if err != nil || len(rows) != 1 || rows[0].Vector != "features" || rows[0].Key != "movieID" ||
		rows[0].Outdated != "stale" {
		t.Fatalf("expected one tracked single-key vector table, got %d: %v", len(rows), err)
	}

	refresh(1)

	inputs := []embeddings.Input{
		{Name: "title", Alias: "label", Scalar: "String"},
		{Name: "plot", Alias: "plot", Scalar: "String"},
		{Name: "country", Alias: "country", Scalar: "bpchar"},
		{Name: "rating", Alias: "rating", Scalar: "float8"},
		{Name: "popularity", Alias: "popularity", Scalar: "Float"},
		{Name: "runtime", Alias: "runtime", Scalar: "smallint"},
		{Name: "genre", Alias: "genre", Scalar: "citext"},
	}
	check := func(role string, want []embeddings.Input, vector bool) {
		t.Helper()

		caps, err := s.discover(
			t.Context(),
			f.JWT(t, uuid.NewString(), f.Source+role),
			autoEmbeddings,
		)
		if err != nil {
			t.Fatal(err)
		}

		if caps.autoErr != nil {
			t.Fatal(caps.autoErr)
		}

		if len(want) == 0 && len(caps.auto) == 0 {
			return
		}

		if len(caps.auto) != 1 || caps.auto[0].keyType != "Int" ||
			(caps.auto[0].vector != nil) != vector {
			t.Fatalf(
				"unexpected capabilities for %s (%d projections, want vector %t)",
				role,
				len(caps.auto),
				vector,
			)
		}

		if diff := cmp.Diff(want, caps.auto[0].inputs); diff != "" {
			t.Fatalf("%s inputs (-want +got):\n%s", role, diff)
		}
	}
	check("limited", inputs[:1], false)
	check("text", inputs[:2], false)
	check("nostale", inputs, false)
	check("nokey", nil, false)
	check("absent", nil, false)
	check("all", inputs, true)

	f.Metadata(
		t,
		"pg_drop_select_permission",
		map[string]any{"source": f.Source, "table": table, "role": f.Source + "all"},
	)
	check("all", nil, false)

	for _, change := range []struct {
		sql  string
		want int
	}{
		{`UPDATE ai.auto_embeddings_configuration SET dimensions=4`, 0},
		{`UPDATE ai.auto_embeddings_configuration SET dimensions=NULL`, 1},
		{`UPDATE ai.auto_embeddings_configuration SET query='{ filmList { id:movieID missing } }'`, 0},
		{`UPDATE ai.auto_embeddings_configuration SET query='{ filmList { id:movieID title } }'`, 1},
		{`DELETE FROM ai.auto_embeddings_configuration`, 0},
	} {
		if _, err := f.DB.ExecContext(t.Context(), change.sql); err != nil {
			t.Fatal(err)
		}

		refresh(change.want)
	}

	if _, err := f.DB.ExecContext(
		t.Context(),
		`INSERT INTO ai.auto_embeddings_configuration(table_name, query, mutation)
VALUES ('films','{filmList{id:movieID title}}','mutation Save($id:Int!, $embeddings:vector){
  saveFilm(pk_columns:{movieID:$id},_set:{features:$embeddings}){__typename}}')`,
	); err != nil {
		t.Fatal(err)
	}

	refresh(1)
	f.Metadata(
		t,
		"pg_untrack_table",
		map[string]any{"source": f.Source, "table": table, "cascade": true},
	)
	refresh(0)
}

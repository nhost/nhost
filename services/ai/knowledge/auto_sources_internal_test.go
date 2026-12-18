package knowledge

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/nhost/nhost/services/ai/hasura"
)

type inventoryFunc func() ([]hasura.EmbeddingSource, error)

func (f inventoryFunc) AutoEmbeddingSources(
	context.Context,
	string,
) ([]hasura.EmbeddingSource, error) {
	return f()
}

func TestAutoCatalogReadiness(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		load inventoryFunc
		want error
	}{
		{"uninitialized", nil, errGraphQLUnavailable},
		{"native only", func() ([]hasura.EmbeddingSource, error) { return nil, nil }, nil},
		{"unsupported worker", func() ([]hasura.EmbeddingSource, error) {
			return []hasura.EmbeddingSource{{Query: "invalid"}}, nil
		}, nil},
		{"inventory outage", func() ([]hasura.EmbeddingSource, error) {
			return nil, context.DeadlineExceeded
		}, errGraphQLUnavailable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var s Service
			if tt.load != nil {
				s.auto.refresh(t.Context(), tt.load, slog.New(slog.DiscardHandler))
			}

			var sc schema

			got, err := s.discoverAuto(t.Context(), nil, &sc)
			if len(got) != 0 || !errors.Is(err, tt.want) {
				t.Fatalf("got %d projections and %v, want none and %v", len(got), err, tt.want)
			}
		})
	}
}

func TestAutoCatalogReplacement(t *testing.T) {
	t.Parallel()

	src := hasura.EmbeddingSource{
		Object:     "movies",
		List:       "movies",
		UpdateByPK: "updateMovie",
		Key:        "id",
		Vector:     "vector",
		Columns: map[string]string{
			"id":      "uuid",
			"title":   "String",
			"summary": "String",
			"vector":  "vector",
		},
		Query:    `{movies{id title}}`,
		Mutation: `mutation($id:uuid!, $embeddings:vector){updateMovie(pk_columns:{id:$id},_set:{vector:$embeddings}){id}}`,
	}

	var catalog autoCatalog

	load := func(want string, fetch inventoryFunc) {
		t.Helper()
		catalog.refresh(t.Context(), fetch, slog.New(slog.DiscardHandler))

		rows := catalog.current.Load().sources
		if want == "" && len(rows) == 0 {
			return
		}

		if len(rows) != 1 || len(rows[0].inputs) != 1 || rows[0].inputs[0].Name != want {
			t.Fatal("unexpected or stale projection")
		}
	}

	var failure error

	inventory := func() ([]hasura.EmbeddingSource, error) { return []hasura.EmbeddingSource{src}, failure }
	load("title", inventory)

	src.Query = `{movies{id summary}}`

	load("summary", inventory)

	src.Query = `{movies{id missing}}`

	load("", inventory)

	src.Query = `{movies{id title}}`

	load("title", inventory)

	failure = context.DeadlineExceeded

	load("", inventory)

	failure = nil

	load("title", inventory)
	load("", func() ([]hasura.EmbeddingSource, error) {
		// Simulate a webhook arriving after the read but before publication.
		catalog.current.Store(new(autoSnapshot))
		return inventory()
	})
	load("title", inventory)
	load("", func() ([]hasura.EmbeddingSource, error) { return nil, nil })
}

func TestAutoCallerDiscovery(t *testing.T) {
	t.Parallel()

	const (
		roots = `{"__schema":{"queryType":{"fields":[{"name":"movies",
"type":{"kind":"LIST","ofType":{"name":"Film","kind":"OBJECT"}},"args":[
{"name":"limit","type":{"name":"Int","kind":"SCALAR"}},
{"name":"where","type":{"name":"Film_bool_exp","kind":"INPUT_OBJECT"}},
{"name":"order_by","type":{"kind":"LIST","ofType":{"name":"Film_order_by","kind":"INPUT_OBJECT"}}}
]}]}},"direction":{"enumValues":[{"name":"asc"}]}}`
		columns = `{"data":{
"c0":{"fields":[{"name":"movieID","type":{"name":"uuid","kind":"SCALAR"}},
{"name":"title","type":{"name":"String","kind":"SCALAR"}},
{"name":"vector","type":{"name":"vector","kind":"SCALAR"}}]},
"f0":{"inputFields":[{"name":"movieID","type":{"name":"uuid_comparison_exp","kind":"INPUT_OBJECT"}}]},
"o0":{"inputFields":[{"name":"movieID","type":{"name":"order_by","kind":"ENUM"}}]},
"k0":{"inputFields":[{"name":"_eq","type":{"name":"uuid","kind":"SCALAR"}},
{"name":"_gt","type":{"name":"uuid","kind":"SCALAR"}}]}}}`
	)

	var sc schema
	if err := json.Unmarshal([]byte(roots), &sc); err != nil {
		t.Fatal(err)
	}

	var s Service
	s.auto.refresh(t.Context(), inventoryFunc(func() ([]hasura.EmbeddingSource, error) {
		return []hasura.EmbeddingSource{
			{
				Object:     "Film",
				List:       "movies",
				Key:        "movieID",
				Vector:     "vector",
				UpdateByPK: "saveFilm",
				Columns: map[string]string{
					"movieID": "uuid",
					"title":   "String",
					"plot":    "String",
					"vector":  "vector",
				},
				Provider: "private_provider",
				Model:    "private_model",
				Query:    `query private_job{movies(where:{title:{_eq:"private_literal"}}){id:movieID private_alias:title plot}}`,
				Mutation: `mutation($id:uuid!, $embeddings:vector){saveFilm(pk_columns:{movieID:$id},_set:{vector:$embeddings}){__typename}}`,
			},
		}, nil
	}), slog.New(slog.DiscardHandler))

	s.client = &graphqlClient{
		endpoint: "http://hasura",
		http: doFunc(func(r *http.Request) (*http.Response, error) {
			body, err := io.ReadAll(r.Body)
			if err != nil || !strings.Contains(string(body), "KnowledgeColumns") ||
				strings.Contains(string(body), "private_") ||
				strings.Contains(string(body), "saveFilm") ||
				r.Header.Get("Authorization") != "Bearer caller" ||
				r.Header.Get("X-Hasura-Admin-Secret") != "" {
				t.Error("unsafe caller discovery")
			}

			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(columns)),
			}, nil
		}),
	}

	visible, err := s.discoverAuto(
		t.Context(),
		http.Header{"Authorization": {"Bearer caller"}},
		&sc,
	)
	if err != nil || len(visible) != 1 || visible[0].vector != nil || len(visible[0].inputs) != 1 ||
		visible[0].inputs[0].Name != "title" {
		t.Fatal("expected only the readable title, no vector derived from hidden text")
	}

	full := s.auto.current.Load().sources[0]
	if full.vector == nil || len(full.inputs) != 2 {
		t.Fatal("caller permissions modified shared catalog")
	}
}

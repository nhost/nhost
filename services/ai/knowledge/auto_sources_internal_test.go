package knowledge

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"slices"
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
]}]}},"direction":{"enumValues":[{"name":"asc"}]},
"text":{"inputFields":[{"name":"_ilike","type":{"name":"String","kind":"SCALAR"}}]}}`
		columns = `{"data":{
"c0":{"fields":[{"name":"movieID","type":{"name":"uuid","kind":"SCALAR"}},
{"name":"title","type":{"name":"String","kind":"SCALAR"}},
{"name":"vector","type":{"name":"vector","kind":"SCALAR"}}]},
"f0":{"inputFields":[{"name":"movieID","type":{"name":"uuid_comparison_exp","kind":"INPUT_OBJECT"}},
{"name":"title","type":{"name":"String_comparison_exp","kind":"INPUT_OBJECT"}},
{"name":"plot","type":{"name":"String_comparison_exp","kind":"INPUT_OBJECT"}},
{"name":"_or","type":{"kind":"LIST","ofType":{"name":"Film_bool_exp","kind":"INPUT_OBJECT"}}}]},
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

	// Missing _ilike disables only the prefilter, not readable text.
	tests := []struct {
		operators fields
		ilike     []string
	}{
		{sc.Text.Inputs, []string{"title"}},
		{nil, nil},
	}
	for _, tt := range tests {
		sc.Text.Inputs = tt.operators

		visible, err := s.discoverAuto(
			t.Context(),
			http.Header{"Authorization": {"Bearer caller"}},
			&sc,
		)
		if err != nil || len(visible) != 1 || visible[0].vector != nil ||
			len(visible[0].inputs) != 1 ||
			visible[0].inputs[0].Name != "title" ||
			!slices.Equal(visible[0].ilike, tt.ilike) ||
			visible[0].excludeKeys {
			t.Fatalf("expected only the readable title with filter fields %v", tt.ilike)
		}
	}

	full := s.auto.current.Load().sources[0]
	if full.vector == nil || len(full.inputs) != 2 || len(full.ilike) != 0 {
		t.Fatal("caller permissions modified shared catalog")
	}

	// Filtering out auto-embeddings must avoid even the column discovery call.
	var columnsRead int

	s.client.http = doFunc(func(r *http.Request) (*http.Response, error) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}

		switch {
		case strings.Contains(string(body), "KnowledgeSchema"):
			return autoResponse(`{"data":` + roots + `}`), nil
		case strings.Contains(string(body), "KnowledgeColumns"):
			columnsRead++
			return autoResponse(columns), nil
		case strings.Contains(string(body), "KnowledgeRows"):
			s.InvalidateAutoEmbeddings()

			return autoResponse(
				`{"data":{"rows":[{"movieID":"10000000-0000-0000-0000-000000000001","title":"refund"}]}}`,
			), nil
		default:
			t.Fatal("unexpected operation")
			return nil, errInvalid
		}
	})

	q := searchRequest{Query: "refund", Sources: []string{memory}, Limit: 1}
	if got, err := s.search(t.Context(), nil, q); err != nil || got.Partial || columnsRead != 0 {
		t.Fatal("auto discovery for native-only filter")
	}

	q.Sources = []string{autoEmbeddings}
	for range 2 {
		if got, err := s.search(
			t.Context(),
			nil,
			q,
		); got != nil || !errors.Is(err, errGraphQLUnavailable) ||
			columnsRead != 1 {
			t.Fatal("retired or missing inventory treated as available")
		}
	}
}

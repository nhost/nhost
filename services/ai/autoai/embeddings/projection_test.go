package embeddings_test

import (
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/nhost/nhost/services/ai/autoai/embeddings"
	"github.com/nhost/nhost/services/ai/hasura"
)

// The demo's GetOutdatedMovies and UpdateEmbeddingsMovie operations include
// fields in the predicate that are deliberately absent from the model input.
const movies = `query GetOutdatedMovies {
  movies(where: {_or: [{embeddings: {_is_null: true}}, {outdated: {_eq: true}},]}) {
    id name genre overview crew
  }
}`

const updateMovie = `mutation UpdateEmbeddingsMovie($id: uuid!, $embeddings: vector,) {
  updateMovie(pk_columns: {id: $id}, _set: {embeddings: $embeddings,}) { __typename }
}`

func TestProjection(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name, query, mutation string
		want                  []embeddings.Input
	}{
		{"movies", movies, updateMovie, []embeddings.Input{
			{Name: "name", Alias: "name", Scalar: "String"},
			{Name: "genre", Alias: "genre", Scalar: "String"},
			{Name: "overview", Alias: "overview", Scalar: "String"},
			{Name: "crew", Alias: "crew", Scalar: "String"},
		}},
		{
			"aliases and exact update", `query { batch:movies(limit:5) { id plot:overview } }`,
			`mutation ($id:uuid!, $embeddings:vector!) { saved:updateMovies(where:{id:{_eq:$id}},
			_set:{embeddings:$embeddings, outdated:false}) { affected_rows } }`,
			[]embeddings.Input{{Name: "overview", Alias: "plot", Scalar: "String"}},
		},
		{"repeated filter", `{movies(where:{},where:{}){id name}}`, updateMovie, nil},
		{"unbound variable", `{movies(where:{id:{_eq:$id}}){id name}}`, updateMovie, nil},
		{"wrong arguments", `{movies(id:1){id name}}`, updateMovie, nil},
		{"missing query", "", updateMovie, nil},
		{"missing mutation", movies, "", nil},
		{"syntax", `{ movies { id name }`, updateMovie, nil},
		{"mutation syntax", movies, `mutation {...`, nil},
		{"operation type", `subscription {movies{id name}}`, updateMovie, nil},
		{"multiple operations", movies + ` query More {movies{id name}}`, updateMovie, nil},
		{"multiple roots", `{movies{id name} other:movies{id crew}}`, updateMovie, nil},
		{"wrong root alias", `{movies:other{id name}}`, updateMovie, nil},
		{"ambiguous alias", `{movies{id name name:crew}}`, updateMovie, nil},
		{"missing key", `{movies{name}}`, updateMovie, nil},
		{"wrong key", `{movies{id:name crew}}`, updateMovie, nil},
		{"missing input", `{movies{id}}`, updateMovie, nil},
		{"unknown column", `{movies{id name gone}}`, updateMovie, nil},
		{"vector in input", `{movies{id name embeddings}}`, updateMovie, nil},
		{"nested", `{movies{id name cast{actor}}}`, updateMovie, nil},
		{"arguments", `{movies{id name(path:"x")}}`, updateMovie, nil},
		{"directive", `{movies{id name @skip(if:true)}}`, updateMovie, nil},
		{"fragment", `{movies{id ...F}} fragment F on movies {name}`, updateMovie, nil},
		{
			"different mutation",
			movies,
			strings.Replace(updateMovie, "updateMovie(", "other(", 1),
			nil,
		},
		{
			"different target",
			movies,
			strings.Replace(updateMovie, "embeddings: $", "other: $", 1),
			nil,
		},
		{"wrong key type", movies, strings.Replace(updateMovie, "uuid!", "String!", 1), nil},
		{"literal id", movies, strings.Replace(updateMovie, "id: $id", `id: "fixed"`, 1), nil},
		{"write many", movies, `mutation ($id:uuid!, $embeddings:vector!) {
			updateMovies(where:{id:{_gt:$id}}, _set:{embeddings:$embeddings}) { affected_rows } }`, nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			src := hasura.EmbeddingSource{
				Object:     "movies",
				List:       "movies",
				Key:        "id",
				Vector:     "embeddings",
				Outdated:   "outdated",
				UpdateByPK: "updateMovie",
				Update:     "updateMovies",
				Query:      tt.query,
				Mutation:   tt.mutation,
				Columns: map[string]string{
					"id": "uuid", "name": "String", "genre": "String", "overview": "String",
					"crew": "String", "embeddings": "vector", "outdated": "Boolean",
				},
			}
			if diff := cmp.Diff(tt.want, embeddings.Projection(src)); diff != "" {
				t.Errorf("projection (-want +got):\n%s", diff)
			}
		})
	}
}

package autoai_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/nhost/nhost/services/ai/autoai"
	"github.com/nhost/nhost/services/ai/hasura"
)

// The standalone GraphQL function retains its original signature and SQL
// limit. Knowledge must not repurpose this endpoint for caller-first ranking.
func TestKnowledgeEmbeddingLegacySearch(t *testing.T) {
	t.Parallel()

	var deployed, tracked atomic.Bool

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/query":
			var req hasura.SQLRequest
			if json.NewDecoder(r.Body).Decode(&req) != nil || req.Type != "run_sql" ||
				!strings.Contains(
					req.Args.SQL,
					"public.ai_search_movies(query text, amount integer, maxDistance float DEFAULT 1.0)",
				) ||
				!strings.Contains(
					req.Args.SQL,
					"ORDER BY t.features <=> emb::vector\n            LIMIT amount",
				) {
				t.Error("legacy SQL contract changed")
			}

			deployed.Store(true)
		case "/v1/metadata":
			var req hasura.TrackFunctionRequest
			if json.NewDecoder(r.Body).Decode(&req) != nil || req.Type != "pg_track_function" ||
				req.Args.Configuration == nil ||
				req.Args.Configuration.CustomRootFields.Function != "aiSearchMovies" {
				t.Error("legacy root changed")
			}

			tracked.Store(true)
		default:
			t.Error("unexpected Hasura request")
		}

		if _, err := io.WriteString(w, `{}`); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(server.Close)
	ai := autoai.NewAutoAI(
		hasura.NewClient(server.Client(), server.URL+"/v1/graphql", nil),
		"http://test.invalid",
		"",
	)

	config := hasura.AiAutoEmbeddingsConfigurationFragment{
		Name:       "movies",
		SchemaName: "public",
		TableName:  "movies",
		ColumnName: "features",
	}
	if err := ai.DeploySearchFunctionality(
		t.Context(),
		&config,
		[]hasura.PKInformation{{ColumnName: "id", DataType: "uuid"}},
		slog.New(slog.DiscardHandler),
	); err != nil || !deployed.Load() ||
		!tracked.Load() {
		t.Fatal("legacy function not deployed")
	}
}

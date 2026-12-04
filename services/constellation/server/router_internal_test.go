package server

import (
	"encoding/json/jsontext"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/nhost/nhost/services/constellation/connector"
	"github.com/nhost/nhost/services/constellation/connector/memconnector"
	"github.com/nhost/nhost/services/constellation/controller"
	"github.com/nhost/nhost/services/constellation/controller/middleware"
	"github.com/nhost/nhost/services/constellation/graph"
)

func TestPlaygroundRequestTarget(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name, target, requestURI, endpoint string
	}{
		{"origin form", "/", "/prefix%25/?ignored=1", "/prefix%25/v1/graphql"},
		{"absolute form", "/", "http://example.com/prefix%25?ignored=1", "/prefix%25/v1/graphql"},
		{"no request URI", "/prefix%25/", "", "/prefix%25/v1/graphql"},
		{"script delimiters", "/", `/quotes"'</script>/`, "/quotes%22%27%3C/script%3E/v1/graphql"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodGet, tt.target, nil)
			c.Request.RequestURI = tt.requestURI
			playgroundHandler(c)

			page := rec.Body.String()
			if want := `location.host + "` + tt.endpoint + `";`; !strings.Contains(page, want) {
				t.Errorf("playground page did not contain JavaScript ending in %q", want)
			}

			if strings.Contains(page, `/quotes"'</script>`) {
				t.Error("playground embedded unescaped request path in the script")
			}
		})
	}
}

const routerTestAdminSecret = "router-test-admin-secret"

// newRouterTestController builds a real *controller.Controller backed by an
// in-memory connector that serves the canned `users` query. This lets a
// POST /v1/graphql request reach the controller's GraphQL handler and produce
// a real `{"data":...}` response, so the assertion that the per-route OpenAPI
// validator does NOT block /v1/graphql is exercised against the production
// handler — not a stub that would 200 regardless.
func newRouterTestController(t *testing.T) *controller.Controller {
	t.Helper()

	usersResponse := jsontext.Value(`[{"id":"1","name":"Alice"}]`)

	conn, err := memconnector.New(
		[]*graph.ObjectType{
			memconnector.Object(
				"User",
				memconnector.ID("id"),
				memconnector.String("name"),
			),
		},
		[]memconnector.QueryDef{
			memconnector.Query(
				"users",
				graph.NewNonNullListType(graph.NewNonNullType("User")),
				usersResponse,
			),
		},
	)
	if err != nil {
		t.Fatalf("memconnector.New: %v", err)
	}

	ctrl, err := controller.NewFromConnectors(
		routerTestAdminSecret,
		map[string]connector.Connector{"mem": conn},
		nil,
		slog.New(slog.DiscardHandler),
	)
	if err != nil {
		t.Fatalf("controller.NewFromConnectors: %v", err)
	}

	return ctrl
}

func buildRealServeRouter(t *testing.T, proxy http.Handler) *gin.Engine {
	t.Helper()
	ctrl := newRouterTestController(t)
	t.Cleanup(func() { ctrl.Close(t.Context()) })

	router, err := getRouter(t.Context(), Config{
		AdminSecret:                      routerTestAdminSecret,
		CORSAllowedOrigins:               []string{"https://app.example.com"},
		GraphQLRequestBodyLimitBytes:     controller.DefaultMaxGraphQLRequestBodyBytes,
		HasuraProxyRequestBodyLimitBytes: 1024,
	}, ctrl, middleware.NewNoOpJWTAuthenticator(), proxy, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("getRouter: %v", err)
	}

	return router
}

// TestGetRouter_GraphQLNotBlockedByValidator is the regression guarding the
// invariant that the
// embedded OpenAPI spec INCLUDES POST/GET /v1/graphql (with a required
// GraphQLRequest body), yet because getRouter mounts /v1/graphql directly on
// the gin engine — outside the RegisterHandlersWithOptions validator wrapper —
// the per-route validator must never reject a /v1/graphql request. A
// representative GraphQL body must reach the controller handler and return a
// real {"data":...} response. If anyone ever mounts the validator engine-wide,
// this fails loudly in the standard unit run instead of only in gated
// integration tests.
func TestGetRouter_GraphQLNotBlockedByValidator(t *testing.T) {
	t.Parallel()

	router := buildRealServeRouter(t, nil)

	for _, path := range []string{"/v1/graphql", "/v1"} {
		t.Run(path, func(t *testing.T) {
			t.Parallel()

			req := httptest.NewRequest(
				http.MethodPost, path,
				strings.NewReader(`{"query":"{ users { id name } }"}`),
			)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-Hasura-Admin-Secret", routerTestAdminSecret)

			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf(
					"POST %s rejected (validator must not gate it): status = %d, body = %s",
					path, rec.Code, rec.Body.String(),
				)
			}

			if !strings.Contains(rec.Body.String(), `"data"`) {
				t.Errorf(
					"POST %s did not reach the GraphQL handler: body = %s",
					path, rec.Body.String(),
				)
			}
		})
	}
}

// TestGetRouter_MetadataGatedByValidator is the other half of the invariant:
// POST /v1/metadata IS registered through RegisterHandlersWithOptions, so it
// runs through CaptureRawBody + validatorMW + NewAuthFunc. An unauthenticated
// request must be rejected by the auth function (401) rather than reaching the
// metadata handler. This proves the validator/auth wiring is actually
// installed by getRouter on the generated routes.
func TestGetRouter_MetadataGatedByValidator(t *testing.T) {
	t.Parallel()

	router := buildRealServeRouter(t, nil)

	req := httptest.NewRequest(
		http.MethodPost, "/v1/metadata",
		strings.NewReader(`{"type":"export_metadata","args":{}}`),
	)
	req.Header.Set("Content-Type", "application/json")
	// No admin secret, no JWT: the AdminSecret security scheme must reject this.

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf(
			"unauthenticated POST /v1/metadata must be gated by the validator/auth path: "+
				"status = %d, body = %s",
			rec.Code, rec.Body.String(),
		)
	}
}

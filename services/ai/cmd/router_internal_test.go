package cmd

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/go-cmp/cmp"
	"github.com/gqlgo/gqlgenc/clientv2"
	"github.com/nhost/nhost/services/ai/hasura"
	"github.com/nhost/nhost/services/ai/knowledge"
)

var (
	errTestHasuraUnavailable = errors.New("hasura unavailable")
	errTestDeploymentFailed  = errors.New("deployment failed")
	errTestOpenAIUnavailable = errors.New("OpenAI unavailable")
)

type route struct {
	method string
	path   string
}

type agentHandlersStub struct {
	handleStreamMessage func(*gin.Context)
	handleApproveTools  func(*gin.Context)
}

func (s *agentHandlersStub) HandleStreamMessage(c *gin.Context) {
	if s.handleStreamMessage != nil {
		s.handleStreamMessage(c)
	}
}

func (s *agentHandlersStub) HandleApproveTools(c *gin.Context) {
	if s.handleApproveTools != nil {
		s.handleApproveTools(c)
	}
}

type embeddingsGeneratorFunc func(
	ctx context.Context,
	input, embeddingsModel string,
	dimensions *int64,
) ([]float64, error)

func (f embeddingsGeneratorFunc) EmbeddingsGenerate(
	ctx context.Context,
	input, embeddingsModel string,
	dimensions *int64,
) ([]float64, error) {
	return f(ctx, input, embeddingsModel, dimensions)
}

type autoEmbeddingsConfigurationGetterFunc func(
	ctx context.Context,
	id string,
	interceptors ...clientv2.RequestInterceptor,
) (*hasura.GetAiAutoEmbeddingsConfiguration, error)

func (f autoEmbeddingsConfigurationGetterFunc) GetAiAutoEmbeddingsConfiguration(
	ctx context.Context,
	id string,
	interceptors ...clientv2.RequestInterceptor,
) (*hasura.GetAiAutoEmbeddingsConfiguration, error) {
	return f(ctx, id, interceptors...)
}

type autoEmbeddingsSynchronizerFunc func(
	ctx context.Context,
	config *hasura.AiAutoEmbeddingsConfigurationFragment,
	remove bool,
	logger *slog.Logger,
) error

func (f autoEmbeddingsSynchronizerFunc) SynchAutoEmbeddingsConfiguration(
	ctx context.Context,
	config *hasura.AiAutoEmbeddingsConfigurationFragment,
	remove bool,
	logger *slog.Logger,
) error {
	return f(ctx, config, remove, logger)
}

func newAutoEmbeddingsUpsertWebhookHandler(
	t *testing.T,
	wantID string,
	synchronizeErr error,
) *webhookHandler {
	t.Helper()

	config := &hasura.AiAutoEmbeddingsConfigurationFragment{
		ID:         wantID,
		Name:       "configuration",
		SchemaName: "public",
		TableName:  "documents",
		ColumnName: "embedding",
		Model:      "model",
		Query:      nil,
		Mutation:   nil,
		LastRun:    nil,
	}
	getterCalls := 0
	synchronizerCalls := 0
	t.Cleanup(func() {
		if getterCalls != 1 {
			t.Errorf("configuration getter calls = %d, want 1", getterCalls)
		}

		if synchronizerCalls != 1 {
			t.Errorf("configuration synchronizer calls = %d, want 1", synchronizerCalls)
		}
	})

	return &webhookHandler{
		autoAI: autoEmbeddingsSynchronizerFunc(func(
			_ context.Context,
			gotConfig *hasura.AiAutoEmbeddingsConfigurationFragment,
			remove bool,
			logger *slog.Logger,
		) error {
			synchronizerCalls++

			if diff := cmp.Diff(config, gotConfig); diff != "" {
				t.Errorf("configuration mismatch (-want +got):\n%s", diff)
			}

			if remove {
				t.Error("remove = true, want false")
			}

			if logger == nil {
				t.Error("logger is nil")
			}

			return synchronizeErr
		}),
		embeddings: nil,
		hasura: autoEmbeddingsConfigurationGetterFunc(func(
			_ context.Context,
			id string,
			interceptors ...clientv2.RequestInterceptor,
		) (*hasura.GetAiAutoEmbeddingsConfiguration, error) {
			getterCalls++

			if id != wantID {
				t.Errorf("configuration ID = %q, want %q", id, wantID)
			}

			if len(interceptors) != 0 {
				t.Errorf("interceptors = %d, want 0", len(interceptors))
			}

			return &hasura.GetAiAutoEmbeddingsConfiguration{
				AiAutoEmbeddingsConfiguration: config,
			}, nil
		}),
	}
}

// newEmbeddingsWebhookHandler registers only the "openai" generator, which
// expects the query "hello", the model "model" and wantDimensions.
func newEmbeddingsWebhookHandler(
	t *testing.T,
	wantDimensions *int64,
	embeddings []float64,
	generateErr error,
	wantCalls int,
) *webhookHandler {
	t.Helper()

	calls := 0
	t.Cleanup(func() {
		if calls != wantCalls {
			t.Errorf("embeddings generator calls = %d, want %d", calls, wantCalls)
		}
	})

	return &webhookHandler{
		autoAI: nil,
		embeddings: map[string]embeddingsGenerator{
			"openai": embeddingsGeneratorFunc(func(
				_ context.Context,
				input, model string,
				dimensions *int64,
			) ([]float64, error) {
				calls++

				if input != "hello" || model != "model" || !cmp.Equal(dimensions, wantDimensions) {
					t.Errorf(
						"request = %q/%q/%v, want hello/model/%v",
						input, model, dimensions, wantDimensions,
					)
				}

				return embeddings, generateErr
			}),
		},
		hasura: nil,
	}
}

func TestSetupRouterRoutes(t *testing.T) {
	t.Parallel()

	router := setupRouter(
		"/v1",
		"test-version",
		"test-secret",
		[]string{"*"},
		&webhookHandler{},
		&agentHandlersStub{},
		nil,
		slog.New(slog.DiscardHandler),
	)

	got := make([]route, 0, len(router.Routes()))
	for _, routeInfo := range router.Routes() {
		got = append(got, route{method: routeInfo.Method, path: routeInfo.Path})
	}

	slices.SortFunc(got, func(a, b route) int {
		if result := strings.Compare(a.path, b.path); result != 0 {
			return result
		}

		return strings.Compare(a.method, b.method)
	})

	want := []route{
		{method: http.MethodGet, path: "/healthz"},
		{method: http.MethodPost, path: "/v1/agents/sessions/:sessionID/approve-tools"},
		{method: http.MethodPost, path: "/v1/agents/sessions/:sessionID/messages"},
		{method: http.MethodPost, path: "/v1/knowledge/read"},
		{method: http.MethodPost, path: "/v1/knowledge/search"},
		{method: http.MethodGet, path: "/v1/version"},
		{method: http.MethodPost, path: "/v1/webhooks/auto-embeddings-configuration"},
		{method: http.MethodPost, path: "/v1/webhooks/generate-embeddings"},
	}

	if diff := cmp.Diff(want, got, cmp.AllowUnexported(route{})); diff != "" {
		t.Errorf("routes mismatch (-want +got):\n%s", diff)
	}
}

func TestSetupRouterAgentRoutes(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name          string
		path          string
		wantHandler   string
		wantSessionID string
	}{
		{
			name:          "stream message",
			path:          "/v1/agents/sessions/message-session/messages",
			wantHandler:   "stream message",
			wantSessionID: "message-session",
		},
		{
			name:          "approve tools",
			path:          "/v1/agents/sessions/approval-session/approve-tools",
			wantHandler:   "approve tools",
			wantSessionID: "approval-session",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			gotHandler := ""
			gotSessionID := ""
			agentHandlers := &agentHandlersStub{
				handleStreamMessage: func(c *gin.Context) {
					gotHandler = "stream message"
					gotSessionID = c.Param("sessionID")
					c.Status(http.StatusNoContent)
				},
				handleApproveTools: func(c *gin.Context) {
					gotHandler = "approve tools"
					gotSessionID = c.Param("sessionID")
					c.Status(http.StatusNoContent)
				},
			}
			router := setupRouter(
				"/v1",
				"test-version",
				"test-secret",
				[]string{"*"},
				&webhookHandler{},
				agentHandlers,
				nil,
				slog.New(slog.DiscardHandler),
			)

			request := httptest.NewRequest(http.MethodPost, testCase.path, nil)
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)

			if response.Code != http.StatusNoContent {
				t.Errorf("status = %d, want %d", response.Code, http.StatusNoContent)
			}

			if gotHandler != testCase.wantHandler {
				t.Errorf("handler = %q, want %q", gotHandler, testCase.wantHandler)
			}

			if gotSessionID != testCase.wantSessionID {
				t.Errorf("session ID = %q, want %q", gotSessionID, testCase.wantSessionID)
			}
		})
	}
}

//nolint:maintidx // One declarative table keeps all shared router response assertions consistent.
func TestSetupRouterResponses(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name       string
		method     string
		path       string
		body       string
		secret     string
		webhooks   func(*testing.T) *webhookHandler
		wantStatus int
		wantBody   string
	}{
		{
			name:       "health",
			method:     http.MethodGet,
			path:       "/healthz",
			body:       "",
			secret:     "",
			webhooks:   nil,
			wantStatus: http.StatusOK,
			wantBody:   `{"healthz":"ok"}`,
		},
		{
			name:       "malformed auto embeddings webhook JSON",
			method:     http.MethodPost,
			path:       "/v1/webhooks/auto-embeddings-configuration",
			body:       `{"event":`,
			secret:     "test-secret",
			webhooks:   nil,
			wantStatus: http.StatusBadRequest,
			wantBody:   `{"error":"unexpected EOF"}`,
		},
		{
			name:       "unknown auto embeddings operation",
			method:     http.MethodPost,
			path:       "/v1/webhooks/auto-embeddings-configuration",
			body:       `{"event":{"op":"UNKNOWN"}}`,
			secret:     "test-secret",
			webhooks:   nil,
			wantStatus: http.StatusBadRequest,
			wantBody: `{"error":"unknown auto-embeddings event operation: ` +
				`\"UNKNOWN\""}`,
		},
		{
			name:   "insert auto embeddings configuration",
			method: http.MethodPost,
			path:   "/v1/webhooks/auto-embeddings-configuration",
			body:   `{"event":{"op":"INSERT","data":{"new":{"id":"insert-id"}}}}`,
			secret: "test-secret",
			webhooks: func(t *testing.T) *webhookHandler {
				t.Helper()

				return newAutoEmbeddingsUpsertWebhookHandler(t, "insert-id", nil)
			},
			wantStatus: http.StatusOK,
			wantBody:   `{"message":"ok"}`,
		},
		{
			name:   "update auto embeddings configuration",
			method: http.MethodPost,
			path:   "/v1/webhooks/auto-embeddings-configuration",
			body:   `{"event":{"op":"UPDATE","data":{"new":{"id":"update-id"}}}}`,
			secret: "test-secret",
			webhooks: func(t *testing.T) *webhookHandler {
				t.Helper()

				return newAutoEmbeddingsUpsertWebhookHandler(t, "update-id", nil)
			},
			wantStatus: http.StatusOK,
			wantBody:   `{"message":"ok"}`,
		},
		{
			name:   "delete auto embeddings configuration",
			method: http.MethodPost,
			path:   "/v1/webhooks/auto-embeddings-configuration",
			body: `{"event":{"op":"DELETE","data":{"old":{` +
				`"id":"delete-id","name":"articles","model":"model",` +
				`"schema_name":"public","table_name":"articles",` +
				`"column_name":"embedding"}}}}`,
			secret: "test-secret",
			webhooks: func(t *testing.T) *webhookHandler {
				t.Helper()

				calls := 0
				t.Cleanup(func() {
					if calls != 1 {
						t.Errorf("configuration synchronizer calls = %d, want 1", calls)
					}
				})

				return &webhookHandler{
					autoAI: autoEmbeddingsSynchronizerFunc(func(
						_ context.Context,
						gotConfig *hasura.AiAutoEmbeddingsConfigurationFragment,
						remove bool,
						logger *slog.Logger,
					) error {
						calls++

						wantConfig := &hasura.AiAutoEmbeddingsConfigurationFragment{
							ID:         "delete-id",
							Name:       "articles",
							SchemaName: "public",
							TableName:  "articles",
							ColumnName: "embedding",
							Model:      "model",
							Query:      nil,
							Mutation:   nil,
							LastRun:    nil,
						}
						if diff := cmp.Diff(wantConfig, gotConfig); diff != "" {
							t.Errorf("configuration mismatch (-want +got):\n%s", diff)
						}

						if !remove {
							t.Error("remove = false, want true")
						}

						if logger == nil {
							t.Error("logger is nil")
						}

						return nil
					}),
					embeddings: nil,
					hasura:     nil,
				}
			},
			wantStatus: http.StatusOK,
			wantBody:   `{"message":"ok"}`,
		},
		{
			name:   "configuration getter failure",
			method: http.MethodPost,
			path:   "/v1/webhooks/auto-embeddings-configuration",
			body:   `{"event":{"op":"INSERT","data":{"new":{"id":"id"}}}}`,
			secret: "test-secret",
			webhooks: func(t *testing.T) *webhookHandler {
				t.Helper()

				calls := 0
				t.Cleanup(func() {
					if calls != 1 {
						t.Errorf("configuration getter calls = %d, want 1", calls)
					}
				})

				return &webhookHandler{
					autoAI:     nil,
					embeddings: nil,
					hasura: autoEmbeddingsConfigurationGetterFunc(func(
						_ context.Context,
						id string,
						interceptors ...clientv2.RequestInterceptor,
					) (*hasura.GetAiAutoEmbeddingsConfiguration, error) {
						calls++

						if id != "id" {
							t.Errorf("configuration ID = %q, want id", id)
						}

						if len(interceptors) != 0 {
							t.Errorf("interceptors = %d, want 0", len(interceptors))
						}

						return nil, errTestHasuraUnavailable
					}),
				}
			},
			wantStatus: http.StatusInternalServerError,
			wantBody: `{"error":"getting auto embeddings configuration: ` +
				`hasura unavailable"}`,
		},
		{
			name:   "configuration synchronizer failure",
			method: http.MethodPost,
			path:   "/v1/webhooks/auto-embeddings-configuration",
			body:   `{"event":{"op":"UPDATE","data":{"new":{"id":"id"}}}}`,
			secret: "test-secret",
			webhooks: func(t *testing.T) *webhookHandler {
				t.Helper()

				return newAutoEmbeddingsUpsertWebhookHandler(
					t,
					"id",
					errTestDeploymentFailed,
				)
			},
			wantStatus: http.StatusInternalServerError,
			wantBody: `{"error":"synchronizing auto embeddings configuration: ` +
				`deployment failed"}`,
		},
		{
			name:   "generate embeddings",
			method: http.MethodPost,
			path:   "/v1/webhooks/generate-embeddings",
			body:   `{"query":"hello","provider":"openai","model":"model","dimensions":1536}`,
			secret: "test-secret",
			webhooks: func(t *testing.T) *webhookHandler {
				t.Helper()

				return newEmbeddingsWebhookHandler(
					t, new(int64(1536)), []float64{0.25, 0.5}, nil, 1,
				)
			},
			wantStatus: http.StatusOK,
			wantBody:   `{"embeddings":[0.25,0.5]}`,
		},
		{
			name:   "embeddings generator failure",
			method: http.MethodPost,
			path:   "/v1/webhooks/generate-embeddings",
			body:   `{"query":"hello","provider":"openai","model":"model","dimensions":null}`,
			secret: "test-secret",
			webhooks: func(t *testing.T) *webhookHandler {
				t.Helper()

				return newEmbeddingsWebhookHandler(t, nil, nil, errTestOpenAIUnavailable, 1)
			},
			wantStatus: http.StatusInternalServerError,
			wantBody:   `{"error":"generating embeddings: OpenAI unavailable"}`,
		},
		{
			name:   "search function deployed before providers uses openai",
			method: http.MethodPost,
			path:   "/v1/webhooks/generate-embeddings",
			body:   `{"query":"hello","model":"model"}`,
			secret: "test-secret",
			webhooks: func(t *testing.T) *webhookHandler {
				t.Helper()

				return newEmbeddingsWebhookHandler(t, nil, []float64{0.25}, nil, 1)
			},
			wantStatus: http.StatusOK,
			wantBody:   `{"embeddings":[0.25]}`,
		},
		{
			name:   "generate embeddings with unconfigured provider",
			method: http.MethodPost,
			path:   "/v1/webhooks/generate-embeddings",
			body:   `{"query":"hello","provider":"voyage","model":"model"}`,
			secret: "test-secret",
			webhooks: func(t *testing.T) *webhookHandler {
				t.Helper()

				return newEmbeddingsWebhookHandler(t, nil, nil, nil, 0)
			},
			wantStatus: http.StatusUnprocessableEntity,
			wantBody:   `{"error":"embedding provider is not configured: \"voyage\""}`,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			webhooks := &webhookHandler{}
			if testCase.webhooks != nil {
				webhooks = testCase.webhooks(t)
			}

			invalidations := 0
			webhooks.invalidate = func() { invalidations++ }

			router := setupRouter(
				"/v1",
				"test-version",
				"test-secret",
				[]string{"*"},
				webhooks,
				&agentHandlersStub{},
				nil,
				slog.New(slog.DiscardHandler),
			)

			request := httptest.NewRequest(
				testCase.method,
				testCase.path,
				strings.NewReader(testCase.body),
			)
			if testCase.secret != "" {
				request.Header.Set("X-AI-Webhook-Secret", testCase.secret)
			}

			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)

			if response.Code != testCase.wantStatus {
				t.Errorf("status = %d, want %d", response.Code, testCase.wantStatus)
			}

			// Even failed lookups/deployments must retire the old mapping.
			wantInvalidations := 0
			if testCase.path == "/v1/webhooks/auto-embeddings-configuration" &&
				testCase.webhooks != nil {
				wantInvalidations = 1
			}

			if invalidations != wantInvalidations {
				t.Errorf("invalidations = %d, want %d", invalidations, wantInvalidations)
			}

			if got := response.Body.String(); got != testCase.wantBody {
				t.Errorf("body = %q, want %q", got, testCase.wantBody)
			}
		})
	}
}

func TestNeedsWebhookSecret(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name       string
		secret     string
		wantStatus int
	}{
		{name: "accepted", secret: "test-secret", wantStatus: http.StatusNoContent},
		{name: "rejected", secret: "wrong-secret", wantStatus: http.StatusUnauthorized},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			router := gin.New()
			router.Use(needsWebhookSecret("test-secret"))
			router.POST("/webhook", func(c *gin.Context) {
				c.Status(http.StatusNoContent)
			})

			request := httptest.NewRequest(http.MethodPost, "/webhook", nil)
			request.Header.Set("X-AI-Webhook-Secret", testCase.secret)

			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)

			if response.Code != testCase.wantStatus {
				t.Errorf("status = %d, want %d", response.Code, testCase.wantStatus)
			}
		})
	}
}

func TestKnowledgeRoutes(t *testing.T) {
	t.Parallel()

	const origin = "https://example.test"

	svc, err := knowledge.NewService("http://hasura.invalid/graphql", nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	router := setupRouter("/prefix", "test", "unused", []string{origin}, &webhookHandler{},
		&agentHandlersStub{}, svc, slog.New(slog.DiscardHandler))

	tests := []struct {
		name, method, path, origin string
		status                     int
	}{
		{"search", http.MethodPost, "/prefix/knowledge/search", origin, 400},
		{"read", http.MethodPost, "/prefix/knowledge/read", origin, 400},
		{"wrong prefix", http.MethodPost, "/v1/knowledge/search", origin, 404},
		{"search preflight", http.MethodOptions, "/prefix/knowledge/search", origin, 204},
		{"read preflight", http.MethodOptions, "/prefix/knowledge/read", origin, 204},
		{"denied origin", http.MethodPost, "/prefix/knowledge/read", "https://other.test", 403},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			req := httptest.NewRequest(tt.method, tt.path, strings.NewReader("{}"))
			req.Header.Set("Origin", tt.origin)
			req.Header.Set("Access-Control-Request-Method", http.MethodPost)
			req.Header.Set(
				"Access-Control-Request-Headers",
				"authorization,content-type,x-hasura-role",
			)

			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)

			if w.Code != tt.status {
				t.Fatalf("status %d, want %d", w.Code, tt.status)
			}

			if tt.method == http.MethodOptions {
				allowed := strings.ToLower(w.Header().Get("Access-Control-Allow-Headers"))
				if w.Header().Get("Access-Control-Allow-Origin") != origin ||
					!strings.Contains(w.Header().Get("Access-Control-Allow-Methods"), "POST") ||
					!strings.Contains(
						allowed,
						"authorization",
					) || !strings.Contains(allowed, "x-hasura-role") || !strings.Contains(allowed, "content-type") {
					t.Errorf("preflight headers: %v", w.Header())
				}
			}
		})
	}
}

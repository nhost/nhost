package agents

import (
	"context"
	"database/sql"
	"maps"
	"net/http"
	"time"

	"github.com/gqlgo/gqlgenc/clientv2"
	"github.com/nhost/nhost/services/ai/agents/provider"
	"github.com/nhost/nhost/services/ai/hasura"
	"github.com/nhost/nhost/services/ai/knowledge"
)

// ToolConfig holds service dependencies for the built-in tools.
type ToolConfig struct {
	Knowledge *knowledge.Service
	BraveKey  string
	TavilyKey string
}

// agentSessionGetter abstracts the Hasura call used for authorization.
type agentSessionGetter interface {
	GetAgentSession(
		ctx context.Context,
		id string,
		interceptors ...clientv2.RequestInterceptor,
	) (*hasura.GetAgentSession, error)
}

// hasuraClient abstracts the Hasura calls used by the agent service. *hasura.Client
// satisfies this interface; tests may substitute a mock.
//
//go:generate mockgen -package mock -destination mock/client.go --source=agents.go hasuraClient
type hasuraClient interface {
	GetAgent(
		ctx context.Context,
		id string,
		interceptors ...clientv2.RequestInterceptor,
	) (*hasura.GetAgent, error)
	GetAgentSession(
		ctx context.Context,
		id string,
		interceptors ...clientv2.RequestInterceptor,
	) (*hasura.GetAgentSession, error)
	GetAgentMessages(
		ctx context.Context,
		where hasura.AiAgentMessagesBoolExp,
		limit *int64,
		direction hasura.OrderBy,
		interceptors ...clientv2.RequestInterceptor,
	) (*hasura.GetAgentMessages, error)
	GetContextCheckpoint(
		ctx context.Context,
		sessionID string,
		interceptors ...clientv2.RequestInterceptor,
	) (*hasura.GetContextCheckpoint, error)
	SaveContextCheckpoint(
		ctx context.Context,
		checkpoint hasura.AiAgentContextCheckpointsInsertInput,
		interceptors ...clientv2.RequestInterceptor,
	) (*hasura.SaveContextCheckpoint, error)
	InsertAgentMessages(
		ctx context.Context,
		objects []*hasura.AiAgentMessagesInsertInput,
		interceptors ...clientv2.RequestInterceptor,
	) (*hasura.InsertAgentMessages, error)
}

type sessionLocker func(ctx context.Context, sessionID string) (func(), error)

// Service is the main agents service.
type Service struct {
	hasura        hasuraClient
	hasuraAuth    agentSessionGetter
	db            *sql.DB
	pending       pendingDB
	webhookSecret string
	providers     provider.Registry
	tools         ToolConfig
	baseURL       string
	adminSecret   string
	graphqlURL    string
	lockSession   sessionLocker
}

// NewService creates a new agents service. db is used for per-session advisory
// locking. pending must be a separate bounded pool for short writes while all
// lock connections may be in use. The caller owns both pools.
// An empty provider registry is valid: routes remain available
// and resolvable sessions return "provider not available" until their provider
// is configured.
func NewService(
	hc *hasura.Client,
	db, pending *sql.DB,
	webhookSecret string,
	providers provider.Registry,
	tools ToolConfig,
	baseURL string,
	adminSecret string,
	hasuraURL string,
) *Service {
	authClient := hasura.NewClient(
		&http.Client{}, //nolint:exhaustruct
		hasuraURL,
		&clientv2.Options{
			ParseDataAlongWithErrors:   false,
			EncodeNilSliceAsEmptyArray: false,
		},
	)

	svc := &Service{
		hasura:        hc,
		hasuraAuth:    authClient,
		db:            db,
		pending:       nil,
		webhookSecret: webhookSecret,
		providers:     maps.Clone(providers),
		tools:         tools,
		baseURL:       baseURL,
		adminSecret:   adminSecret,
		graphqlURL:    hasuraURL,
		lockSession:   nil,
	}
	if pending != nil && pending != db {
		svc.pending = pending
	}

	return svc
}

// Agent represents an agent configuration.
type Agent struct {
	ID            string         `json:"id"`
	Name          string         `json:"name"`
	Description   string         `json:"description"`
	Instructions  string         `json:"instructions"`
	Provider      string         `json:"provider"`
	Model         string         `json:"model"`
	ContextConfig map[string]any `json:"context_config"`
	ToolsConfig   map[string]any `json:"tools_config"`
	CreatedAt     time.Time      `json:"created_at"`
	UpdatedAt     time.Time      `json:"updated_at"`
}

// Session represents an agent session.
type Session struct {
	ID        string    `json:"id"`
	AgentID   string    `json:"agent_id"`
	UserID    string    `json:"user_id"`
	CreatedAt time.Time `json:"created_at"`
}

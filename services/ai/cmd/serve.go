package cmd

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/gqlgo/gqlgenc/clientv2"
	_ "github.com/lib/pq" // postgres driver for database/sql
	"github.com/nhost/nhost/services/ai/agents"
	agentprovider "github.com/nhost/nhost/services/ai/agents/provider"
	"github.com/nhost/nhost/services/ai/autoai"
	"github.com/nhost/nhost/services/ai/autoai/embeddings"
	"github.com/nhost/nhost/services/ai/hasura"
	"github.com/nhost/nhost/services/ai/knowledge"
	"github.com/nhost/nhost/services/ai/knowledge/index"
	"github.com/nhost/nhost/services/ai/migrations"
	"github.com/urfave/cli/v2"
)

const (
	flagPathPrefix               = "path-prefix"
	flagBind                     = "bind"
	flagDebug                    = "debug"
	flagLogFormatJSON            = "log-format-json"
	flagAllowCORSOrigin          = "allow-cors-origin"
	flagNhostGraphqlURL          = "nhost-graphql-url"
	flagHasuraGraphqlAdminSecret = "hasura-graphql-admin-secret" //nolint: gosec
	flagOpenAIKey                = "openai-key"
	flagOpenAIOrg                = "openai-org"
	flagPostgresConnection       = "postgres"
	flagAIWebhookSecret          = "ai-webhook-secret" //nolint:gosec // CLI flag name, not a credential.
	flagAIBaseURL                = "ai-base-url"
	flagSynchPeriod              = "synch-period"
	flagAgentProviders           = "agent-providers"
	flagEmbeddingProviders       = "embedding-providers"
	flagKnowledgeEmbedding       = "knowledge-embedding"
	flagKnowledgeStorageURL      = "knowledge-storage-url"
	flagBraveKey                 = "brave-key"
	flagTavilyKey                = "tavily-key"
)

var errMissingWebhookSecret = errors.New("AI_WEBHOOK_SECRET is required")

const (
	maxOpenConns    = 10
	maxIdleConns    = 5
	connMaxLifetime = 1 * time.Minute
)

func CommandServe() *cli.Command { //nolint:funlen
	return &cli.Command{ //nolint: exhaustruct
		Name:  "serve",
		Usage: "Serve the application",
		Flags: []cli.Flag{
			&cli.StringFlag{ //nolint: exhaustruct
				Name:     flagPathPrefix,
				Usage:    "prefix for all routes",
				Value:    "/v1",
				Category: "server",
			},
			&cli.StringFlag{ //nolint: exhaustruct
				Name:     flagBind,
				Usage:    "bind address",
				Value:    ":8090",
				Category: "server",
			},
			&cli.BoolFlag{ //nolint: exhaustruct
				Name:     flagDebug,
				Usage:    "enable debug logging",
				Category: "general",
				EnvVars:  []string{"DEBUG"},
			},
			&cli.BoolFlag{ //nolint: exhaustruct
				Name:     flagLogFormatJSON,
				Usage:    "format logs in JSON",
				Category: "general",
			},
			&cli.StringSliceFlag{ //nolint: exhaustruct
				Name:     flagAllowCORSOrigin,
				Usage:    "Allow CORS from these origins",
				Value:    cli.NewStringSlice("*"),
				Category: "server",
			},
			&cli.StringFlag{ //nolint: exhaustruct
				Name:     flagNhostGraphqlURL,
				Usage:    "URL of the nhost graphql server",
				Value:    "https://local.hasura.nhost.run/v1/graphql",
				Category: "nhost",
				EnvVars:  []string{"NHOST_GRAPHQL_URL"},
			},
			&cli.StringFlag{ //nolint: exhaustruct
				Name:     flagHasuraGraphqlAdminSecret,
				Usage:    "secret for the hasura graphql admin user",
				Value:    "nhost-admin-secret",
				Category: "nhost",
				EnvVars:  []string{"HASURA_GRAPHQL_ADMIN_SECRET"},
			},
			&cli.StringFlag{ //nolint: exhaustruct
				Name:     flagOpenAIKey,
				Usage:    "OpenAI API key for auto-embeddings only",
				Value:    "",
				Category: "auto-embeddings",
				EnvVars:  []string{"OPENAI_API_KEY"},
			},
			&cli.StringFlag{ //nolint: exhaustruct
				Name:     flagOpenAIOrg,
				Usage:    "OpenAI organization for auto-embeddings only",
				Value:    "",
				Category: "auto-embeddings",
				EnvVars:  []string{"OPENAI_ORG"},
			},
			&cli.StringFlag{ //nolint: exhaustruct
				Name:     flagEmbeddingProviders,
				Usage:    "JSON array of embedding provider declarations",
				Value:    "",
				Category: "auto-embeddings",
				EnvVars:  []string{"EMBEDDING_PROVIDERS"},
			},
			&cli.StringFlag{ //nolint:exhaustruct // Optional flag, disabled by default.
				Name:     flagKnowledgeEmbedding,
				Usage:    "JSON object selecting a Knowledge embedding provider, model and dimensions",
				Category: "ai",
				EnvVars:  []string{"KNOWLEDGE_EMBEDDING"},
			},
			&cli.StringFlag{ //nolint:exhaustruct // Optional flag, disabled by default.
				Name:     flagKnowledgeStorageURL,
				Usage:    "Trusted Storage API base URL for Knowledge file indexing and retrieval",
				Category: "ai",
				EnvVars:  []string{"KNOWLEDGE_STORAGE_URL"},
			},
			&cli.StringFlag{ //nolint:exhaustruct,gosec // local dev default connection string
				Name:     flagPostgresConnection,
				Usage:    "Postgres connection string",
				Value:    "postgres://postgres:postgres@localhost:5432/local?sslmode=disable",
				Category: "postgres",
				EnvVars:  []string{"POSTGRES_CONNECTION"},
			},
			&cli.StringFlag{ //nolint: exhaustruct
				Name:     flagAIWebhookSecret,
				Usage:    "AI secret used in webhooks (required)",
				Value:    "",
				Category: "ai",
				EnvVars:  []string{"AI_WEBHOOK_SECRET"},
			},
			&cli.StringFlag{ //nolint: exhaustruct
				Name:     flagAIBaseURL,
				Usage:    "AI URL to use when generating webhooks",
				Value:    "http://localhost:8090",
				Category: "ai",
				EnvVars:  []string{"AI_BASE_URL"},
			},
			&cli.DurationFlag{ //nolint: exhaustruct
				Name:     flagSynchPeriod,
				Usage:    "Period to synch the auto embeddings",
				Value:    1 * time.Minute,
				Category: "ai",
				EnvVars:  []string{"SYNCH_PERIOD"},
			},
			&cli.StringFlag{ //nolint: exhaustruct
				Name:     flagAgentProviders,
				Usage:    "JSON array of configured agent provider declarations",
				Value:    "",
				Category: "agents",
				EnvVars:  []string{"AGENT_PROVIDERS"},
			},
			&cli.StringFlag{ //nolint: exhaustruct
				Name:     flagBraveKey,
				Usage:    "Brave Search API key",
				Value:    "",
				Category: "agents",
				EnvVars:  []string{"BRAVE_API_KEY"},
			},
			&cli.StringFlag{ //nolint: exhaustruct
				Name:     flagTavilyKey,
				Usage:    "Tavily Search API key",
				Value:    "",
				Category: "agents",
				EnvVars:  []string{"TAVILY_API_KEY"},
			},
		},
		Action: serve,
	}
}

func applyMigrations(
	cCtx *cli.Context,
	nhost *hasura.Client,
	postgresURL string,
	logger *slog.Logger,
) error {
	logger.InfoContext(cCtx.Context, "Applying postgres migrations")

	if err := migrations.ApplyPostgresMigration(cCtx.Context, postgresURL, logger); err != nil {
		return fmt.Errorf("failed to apply postgres migrations: %w", err)
	}

	logger.InfoContext(cCtx.Context, "Migrations applied")

	logger.InfoContext(cCtx.Context, "Applying hasura migrations")

	if err := migrations.ApplyHasuraMetadata(
		cCtx.Context,
		nhost,
		cCtx.String(flagAIBaseURL),
		logger,
	); err != nil {
		return fmt.Errorf("failed to apply hasura migrations: %w", err)
	}

	logger.InfoContext(cCtx.Context, "Migrations applied")

	return nil
}

func getHasuraClient(cCtx *cli.Context) *hasura.Client {
	return hasura.NewClient(
		&http.Client{}, //nolint:exhaustruct
		cCtx.String(flagNhostGraphqlURL),
		&clientv2.Options{
			ParseDataAlongWithErrors:   false,
			EncodeNilSliceAsEmptyArray: false,
		},
		hasura.WithAdminSecret(cCtx.String(flagHasuraGraphqlAdminSecret)),
	)
}

func openPostgres(pgConnStr string) (*sql.DB, error) {
	db, err := sql.Open("postgres", pgConnStr)
	if err != nil {
		return nil, fmt.Errorf("problem opening postgres connection: %w", err)
	}

	db.SetMaxOpenConns(maxOpenConns)
	db.SetMaxIdleConns(maxIdleConns)
	db.SetConnMaxLifetime(connMaxLifetime)

	return db, nil
}

func serve(cCtx *cli.Context) error { //nolint:funlen
	logger := getLogger(cCtx.Bool(flagDebug), cCtx.Bool(flagLogFormatJSON))
	logger.InfoContext(cCtx.Context, cCtx.App.Name+" v"+cCtx.App.Version)
	logFlags(logger, cCtx)

	agentProviders, providerTypes, err := buildAgentProviders(cCtx.Context, cCtx)
	if err != nil {
		logger.ErrorContext(
			cCtx.Context,
			"failed to configure agent providers",
			slog.String("error", err.Error()),
		)

		return err
	}

	logAgentProviderSummary(cCtx.Context, logger, providerTypes)

	// Embedding providers by the name stored in each configuration's provider column.
	searchProviders, err := buildEmbeddingProviders(
		cCtx.Context,
		logger,
		cCtx.String(flagEmbeddingProviders),
		cCtx.String(flagOpenAIKey),
		cCtx.String(flagOpenAIOrg),
	)
	if err != nil {
		logger.ErrorContext(
			cCtx.Context,
			"failed to configure embedding providers",
			slog.String("error", err.Error()),
		)

		return fmt.Errorf("configure embedding providers: %w", err)
	}

	workerProviders := make(map[string]embeddings.EmbeddingsGenerator, len(searchProviders))
	for name, provider := range searchProviders {
		workerProviders[name] = provider
	}

	// An empty secret would accept webhook requests that send no secret at all.
	if cCtx.String(flagAIWebhookSecret) == "" {
		logger.ErrorContext(cCtx.Context, errMissingWebhookSecret.Error())

		return errMissingWebhookSecret
	}

	managed, indexDB, err := buildKnowledgeIndex(cCtx, searchProviders)
	if err != nil {
		return fmt.Errorf("configuring Knowledge index: %w", err)
	}

	if indexDB != nil {
		defer indexDB.Close()
	}

	knowledgeService, err := knowledge.NewService(
		cCtx.String(flagNhostGraphqlURL),
		managed,
		workerProviders,
	)
	if err != nil {
		return fmt.Errorf("initializing Knowledge: %w", err)
	}

	files, fileDB, err := buildKnowledgeFiles(cCtx)
	if err != nil {
		return fmt.Errorf("configuring Knowledge file index: %w", err)
	}

	if fileDB != nil {
		defer fileDB.Close()

		knowledgeService.SetFileReader(files.Reader())
	}

	hc := getHasuraClient(cCtx)
	autoAI := autoai.NewAutoAI(
		hc,
		cCtx.String(flagAIBaseURL),
		cCtx.String(flagAIWebhookSecret),
	)

	db, err := openPostgres(cCtx.String(flagPostgresConnection))
	if err != nil {
		return err
	}
	defer db.Close()

	// Session locks can pin every connection until after the final SSE write.
	pendingDB, err := openPostgres(cCtx.String(flagPostgresConnection))
	if err != nil {
		return fmt.Errorf("opening agent approval pool: %w", err)
	}
	defer pendingDB.Close()

	agentService := agents.NewService(
		hc,
		db,
		pendingDB,
		cCtx.String(flagAIWebhookSecret),
		agentProviders,
		buildAgentToolConfig(cCtx, knowledgeService),
		cCtx.String(flagAIBaseURL),
		cCtx.String(flagHasuraGraphqlAdminSecret),
		cCtx.String(flagNhostGraphqlURL),
	)

	if err := applyMigrations(
		cCtx,
		hc,
		cCtx.String(flagPostgresConnection),
		logger,
	); err != nil {
		return fmt.Errorf("failed to apply migrations: %w", err)
	}

	ctx, cancel := context.WithCancel(cCtx.Context)
	defer cancel()

	go func() {
		defer cancel()

		router := getRouter( //nolint:contextcheck
			cCtx,
			autoAI,
			searchProviders,
			hc,
			agentService,
			knowledgeService,
			logger,
		)
		logger.InfoContext(ctx, "starting server")

		if err := router.Run(cCtx.String(flagBind)); err != nil {
			logger.ErrorContext(ctx, "failed to run gin", slog.String("error", err.Error()))
		}
	}()

	if err := autoAI.Start(ctx, logger); err != nil {
		return fmt.Errorf("synchronizing auto embeddings configuration: %w", err)
	}

	var workers sync.WaitGroup
	workers.Go(func() { knowledgeService.WatchAutoEmbeddings(ctx, hc, logger) })

	startKnowledgeIndexes(ctx, logger, &workers, managed, files)

	logger.InfoContext(ctx, "starting auto embeddings process")
	pool := embeddings.New(
		cCtx.Duration(flagSynchPeriod),
		hc,
		workerProviders,
		logger.With("component", "autoai.auto_embeddings_process"),
	)

	go func() {
		pool.Run(ctx)
		cancel()
	}()

	<-ctx.Done()
	workers.Wait()

	return nil
}

func buildKnowledgeFiles(cCtx *cli.Context) (*index.Files, *sql.DB, error) {
	endpoint := cCtx.String(flagKnowledgeStorageURL)
	if endpoint == "" {
		return nil, nil, nil
	}

	db, err := openPostgres(cCtx.String(flagPostgresConnection))
	if err != nil {
		return nil, nil, fmt.Errorf("opening file index pool: %w", err)
	}

	const connections = 4 // Reconciliation, one downloader and bounded caller verification.
	db.SetMaxOpenConns(connections)
	db.SetMaxIdleConns(connections)

	files, err := index.NewFiles(db, endpoint, cCtx.String(flagHasuraGraphqlAdminSecret))
	if err != nil {
		return nil, nil, fmt.Errorf("initializing worker: %w", errors.Join(err, db.Close()))
	}

	return files, db, nil
}

func startKnowledgeIndexes(
	ctx context.Context,
	logger *slog.Logger,
	workers *sync.WaitGroup,
	managed *index.Index,
	files *index.Files,
) {
	if managed != nil {
		workers.Go(func() { managed.Run(ctx, logger) })
	}

	if files != nil {
		workers.Go(func() { files.Run(ctx, logger) })
	}
}

// buildAgentProviders creates all configured provider clients once at service
// startup from the sole agent-provider configuration contract.
func buildAgentProviders(
	ctx context.Context,
	cCtx *cli.Context,
) (agentprovider.Registry, map[string]string, error) {
	registry, typesByName, err := agentprovider.BuildConfiguredProviders(
		ctx,
		cCtx.String(flagAgentProviders),
	)
	if err != nil {
		return nil, nil, fmt.Errorf("configure agent providers: %w", err)
	}

	return registry, typesByName, nil
}

type configuredAgentProviderSummary struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

func logAgentProviderSummary(
	ctx context.Context,
	logger *slog.Logger,
	typesByName map[string]string,
) {
	names := slices.Sorted(maps.Keys(typesByName))

	summary := make([]configuredAgentProviderSummary, 0, len(names))
	for _, name := range names {
		summary = append(summary, configuredAgentProviderSummary{
			Name: name,
			Type: typesByName[name],
		})
	}

	logger.InfoContext(
		ctx,
		"configured agent providers",
		slog.Int("count", len(summary)),
		slog.Any("providers", summary),
	)
}

func buildAgentToolConfig(cCtx *cli.Context, service *knowledge.Service) agents.ToolConfig {
	return agents.ToolConfig{
		Knowledge: service,
		BraveKey:  cCtx.String(flagBraveKey),
		TavilyKey: cCtx.String(flagTavilyKey),
	}
}

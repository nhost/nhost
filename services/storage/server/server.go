// Package server assembles Storage's HTTP handler and background cleanup.
package server

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/nhost/nhost/internal/lib/serve"
	"github.com/nhost/nhost/services/storage/controller"
	"github.com/nhost/nhost/services/storage/image"
	"github.com/nhost/nhost/services/storage/metadata"
	"github.com/nhost/nhost/services/storage/migrations"
	"github.com/nhost/nhost/services/storage/storage"
)

// Config contains the resolved Storage settings, independent of its listener.
// API routes use BasePath followed by APIRootPrefix, cleaned and without a
// trailing slash. Presigned URLs use PublicURL as provided followed by the
// same canonical API prefix, without adding BasePath.
type Config struct {
	// BasePath prefixes every route, including /healthz, but not public links.
	// The engine sets it to "/storage". Standalone Storage leaves it empty.
	BasePath                 string
	PublicURL                string
	APIRootPrefix            string
	HasuraEndpoint           string
	HasuraMetadata           bool
	HasuraAdminSecret        string
	HasuraDBName             string
	S3Endpoint               string
	S3AccessKey              string
	S3SecretKey              string
	S3Region                 string
	S3Bucket                 string
	S3RootFolder             string
	S3DisableHTTPS           bool
	PostgresMigrations       bool
	PostgresMigrationsSource string
	CDNCacheControl          bool
	FastlyService            string
	FastlyKey                string
	CORSAllowOrigins         []string
	CORSAllowCredentials     bool
	ClamavServer             string
	ImageTransformerWorkers  int
	ImageTransformerMaxDim   int
	ImageTransformerMaxBlur  float64
}

// Definition builds Storage's router and cleanup worker.
func Definition(cfg Config) serve.Definition {
	return serve.Definition{
		Name:     "storage",
		Patterns: nil,
		Timeouts: nil,
		Build: func(ctx context.Context, logger *slog.Logger) (*serve.Service, error) {
			return build(ctx, cfg, logger)
		},
	}
}

func build(ctx context.Context, cfg Config, logger *slog.Logger) (*serve.Service, error) {
	// The routes are built first, and only once: a malformed API root prefix
	// fails here, before AWS configuration, migrations, Hasura metadata or
	// libvips can do any work.
	router, validator, prefix, err := newRouter(ctx, cfg, logger)
	if err != nil {
		return nil, fmt.Errorf("building HTTP routes: %w", err)
	}

	content, err := getContentStorage(ctx, cfg, logger)
	if err != nil {
		return nil, fmt.Errorf("configuring content storage: %w", err)
	}

	// The ClamAV client only parses its address, so a bad one fails before
	// either migration runs.
	av, err := getAv(cfg.ClamavServer)
	if err != nil {
		return nil, fmt.Errorf("configuring antivirus: %w", err)
	}

	if err := applyMigrations(ctx, cfg, logger); err != nil {
		return nil, err
	}

	md := metadata.NewHasura(cfg.HasuraEndpoint + "/graphql")

	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("before starting image transformer: %w", err)
	}

	// libvips lives until process exit: an HTTP request can still be using
	// it after the runner's bounded drain, and libvips cannot restart.
	transformer := newImageTransformer(ctx, cfg, logger)
	ctrl := controller.New(
		cfg.PublicURL, prefix, cfg.HasuraAdminSecret,
		md, content, transformer, av, logger,
	)
	registerHandlers(router, ctrl, cfg.BasePath+prefix, validator)

	return &serve.Service{
		Handler: router,
		Background: func(ctx context.Context) error {
			ctrl.RunCleanup(ctx)

			return nil
		},
		Close: nil,
	}, nil
}

func newImageTransformer(ctx context.Context, cfg Config, logger *slog.Logger) *image.Transformer {
	workers := cfg.ImageTransformerWorkers
	if workers <= 0 {
		workers = image.DefaultWorkers()
		logger.InfoContext(
			ctx,
			"calculating number of image transformer workers based on GOMAXPROCS",
			slog.Int("workers", workers),
		)
	}

	return image.NewTransformer(workers, cfg.ImageTransformerMaxDim, cfg.ImageTransformerMaxBlur)
}

func getContentStorage(
	ctx context.Context,
	settings Config,
	logger *slog.Logger,
) (*storage.S3, error) {
	var (
		cfg aws.Config
		err error
	)

	region := settings.S3Region
	if region == "" {
		region = "no-region"
	}

	if settings.S3AccessKey != "" && settings.S3SecretKey != "" {
		logger.InfoContext(ctx, "Using static aws credentials")

		cfg, err = config.LoadDefaultConfig(
			ctx,
			config.WithRegion(region),
			config.WithCredentialsProvider(
				credentials.NewStaticCredentialsProvider(
					settings.S3AccessKey,
					settings.S3SecretKey,
					"",
				),
			),
		)
	} else {
		logger.InfoContext(ctx, "Using default configuration for aws credentials")

		cfg, err = config.LoadDefaultConfig(ctx, config.WithRegion(region))
	}

	if err != nil {
		return nil, fmt.Errorf("loading AWS configuration: %w", err)
	}

	client := s3.NewFromConfig(
		cfg,
		func(o *s3.Options) {
			o.BaseEndpoint = aws.String(settings.S3Endpoint)
			o.UsePathStyle = true
			o.EndpointOptions.DisableHTTPS = settings.S3DisableHTTPS
		},
	)
	st := storage.NewS3(
		client,
		settings.S3Bucket,
		settings.S3RootFolder,
		settings.S3Endpoint,
		logger,
	)

	return st, nil
}

func applyMigrations(
	ctx context.Context,
	cfg Config,
	logger *slog.Logger,
) error {
	if cfg.PostgresMigrations {
		logger.InfoContext(ctx, "applying postgres migrations")

		if err := migrations.ApplyPostgresMigration(
			ctx,
			cfg.PostgresMigrationsSource,
			logger,
		); err != nil {
			return fmt.Errorf("problem applying postgres migrations: %w", err)
		}
	}

	if cfg.HasuraMetadata {
		logger.InfoContext(ctx, "applying hasura metadata")

		if err := migrations.ApplyHasuraMetadata(
			ctx, cfg.HasuraEndpoint, cfg.HasuraAdminSecret, cfg.HasuraDBName, logger,
		); err != nil {
			return fmt.Errorf("problem applying hasura metadata: %w", err)
		}
	}

	return nil
}

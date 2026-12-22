package cmd

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/nhost/nhost/internal/lib/clienv"
	serveutil "github.com/nhost/nhost/internal/lib/serve"
	"github.com/nhost/nhost/services/storage/image"
	"github.com/nhost/nhost/services/storage/server"
	"github.com/urfave/cli/v3"
)

const (
	shutdownTimeout = 30 * time.Second
)

const (
	flagDebug                    = "debug"
	flagLogFormatTEXT            = "log-format-text"
	flagPublicURL                = "public-url"
	flagAPIRootPrefix            = "api-root-prefix"
	flagBind                     = "bind"
	flagHasuraEndpoint           = "hasura-endpoint"
	flagHasuraMetadata           = "hasura-metadata"
	flagHasuraAdminSecret        = "hasura-graphql-admin-secret" //nolint: gosec
	flagS3Endpoint               = "s3-endpoint"
	flagS3AccessKey              = "s3-access-key"
	flagS3SecretKey              = "s3-secret-key" //nolint: gosec
	flagS3Region                 = "s3-region"
	flagS3Bucket                 = "s3-bucket"
	flagS3RootFolder             = "s3-root-folder"
	flagS3DisableHTTPS           = "s3-disable-https"
	flagPostgresMigrations       = "postgres-migrations"
	flagPostgresMigrationsSource = "postgres-migrations-source"
	flagFastlyService            = "fastly-service"
	flagFastlyKey                = "fastly-key"
	flagCorsAllowOrigins         = "cors-allow-origins"
	flagCorsAllowCredentials     = "cors-allow-credentials" //nolint: gosec
	flagClamavServer             = "clamav-server"
	flagHasuraDBName             = "hasura-db-name"
	flagCDNCacheControl          = "cdn-cache-control"
	flagPprofBind                = "pprof-bind"
	flagImageTransformerWorkers  = "image-transformer-workers"
	flagImageTransformerMaxDim   = "image-transformer-max-dimension"
	flagImageTransformerMaxBlur  = "image-transformer-max-blur-sigma"
)

// CommandServe returns the flags and action used to start the Storage server.
func CommandServe() *cli.Command {
	return commandServe("")
}

func commandServe(prefix string) *cli.Command { //nolint:funlen
	return &cli.Command{ //nolint:exhaustruct
		Name:  "serve",
		Usage: "Start storage server",
		Flags: []cli.Flag{
			&cli.BoolFlag{ //nolint:exhaustruct
				Name:     flagDebug,
				Usage:    "enable debug messages",
				Category: "general",
				Sources:  cli.EnvVars(prefix + "DEBUG"),
			},
			&cli.BoolFlag{ //nolint: exhaustruct
				Name:     flagLogFormatTEXT,
				Usage:    "format logs in plain text",
				Category: "general",
				Value:    false,
				Sources:  cli.EnvVars(prefix + "LOG_FORMAT_TEXT"),
			},
			&cli.StringFlag{ //nolint:exhaustruct
				Name:     flagPublicURL,
				Usage:    "public URL of the service",
				Value:    "http://localhost:8000",
				Category: "server",
				Sources:  cli.EnvVars(prefix + "PUBLIC_URL"),
			},
			&cli.StringFlag{ //nolint:exhaustruct
				Name:     flagAPIRootPrefix,
				Usage:    "API root prefix",
				Value:    "/v1",
				Category: "server",
				Sources:  cli.EnvVars(prefix + "API_ROOT_PREFIX"),
			},
			&cli.StringFlag{ //nolint:exhaustruct
				Name:     flagBind,
				Usage:    "bind the service to this address",
				Value:    ":8000",
				Category: "server",
				Sources:  cli.EnvVars(prefix + "BIND"),
			},
			&cli.StringFlag{ //nolint:exhaustruct
				Name:     flagHasuraEndpoint,
				Usage:    "Use this endpoint when connecting using graphql as metadata storage",
				Category: "hasura",
				Sources:  cli.EnvVars(prefix + "HASURA_ENDPOINT"),
			},
			&cli.BoolFlag{ //nolint:exhaustruct
				Name:     flagHasuraMetadata,
				Usage:    "Apply Hasura's metadata",
				Category: "hasura",
				Sources:  cli.EnvVars(prefix + "HASURA_METADATA"),
			},
			&cli.StringFlag{ //nolint:exhaustruct
				Name:     flagHasuraAdminSecret,
				Usage:    "Hasura admin secret",
				Category: "hasura",
				Sources: cli.EnvVars(
					prefix+"HASURA_GRAPHQL_ADMIN_SECRET",
					prefix+"HASURA_GRAPHQL_ADMIN_SECRET",
				),
			},
			&cli.StringFlag{ //nolint:exhaustruct
				Name:     flagHasuraDBName,
				Usage:    "Hasura database name",
				Value:    "default",
				Category: "hasura",
				Sources:  cli.EnvVars(prefix + "HASURA_DB_NAME"),
			},
			&cli.StringFlag{ //nolint:exhaustruct
				Name:     flagS3Endpoint,
				Usage:    "S3 Endpoint",
				Category: "s3",
				Sources:  cli.EnvVars(prefix + "S3_ENDPOINT"),
			},
			&cli.StringFlag{ //nolint:exhaustruct
				Name:     flagS3AccessKey,
				Usage:    "S3 Access key",
				Category: "s3",
				Sources:  cli.EnvVars(prefix + "S3_ACCESS_KEY"),
			},
			&cli.StringFlag{ //nolint:exhaustruct
				Name:     flagS3SecretKey,
				Usage:    "S3 Secret key",
				Category: "s3",
				Sources:  cli.EnvVars(prefix + "S3_SECRET_KEY"),
			},
			&cli.StringFlag{ //nolint:exhaustruct
				Name:     flagS3Region,
				Usage:    "S3 region",
				Value:    "no-region",
				Category: "s3",
				Sources:  cli.EnvVars(prefix + "S3_REGION"),
			},
			&cli.StringFlag{ //nolint:exhaustruct
				Name:     flagS3Bucket,
				Usage:    "S3 bucket",
				Category: "s3",
				Sources:  cli.EnvVars(prefix + "S3_BUCKET"),
			},
			&cli.StringFlag{ //nolint:exhaustruct
				Name:     flagS3RootFolder,
				Usage:    "All buckets will be created inside this root",
				Category: "s3",
				Sources:  cli.EnvVars(prefix + "S3_ROOT_FOLDER"),
			},
			&cli.BoolFlag{ //nolint:exhaustruct
				Name:     flagS3DisableHTTPS,
				Usage:    "Disable HTTPS for S3",
				Category: "s3",
				Sources:  cli.EnvVars(prefix + "S3_DISABLE_HTTPS"),
			},
			&cli.BoolFlag{ //nolint:exhaustruct
				Name:     flagPostgresMigrations,
				Usage:    "Apply Postgres migrations",
				Category: "postgres",
				Sources:  cli.EnvVars(prefix + "POSTGRES_MIGRATIONS"),
			},
			&cli.StringFlag{ //nolint:exhaustruct
				Name:     flagPostgresMigrationsSource,
				Usage:    "postgres connection, i.e. postgres://user@pass:localhost:5432/mydb",
				Category: "postgres",
				Required: true,
				Sources:  cli.EnvVars(prefix + "POSTGRES_MIGRATIONS_SOURCE"),
			},
			&cli.BoolFlag{ //nolint:exhaustruct
				Name:     flagCDNCacheControl,
				Usage:    "Enable CDN-Cache-Control header middleware",
				Category: "cdn",
				Sources:  cli.EnvVars(prefix + "CDN_CACHE_CONTROL"),
			},
			&cli.StringFlag{ //nolint:exhaustruct
				Name:     flagFastlyService,
				Usage:    "Enable Fastly middleware and enable automated purges",
				Category: "cdn",
				Sources:  cli.EnvVars(prefix + "FASTLY_SERVICE"),
			},
			&cli.StringFlag{ //nolint:exhaustruct
				Name:     flagFastlyKey,
				Usage:    "Fastly CDN Key to authenticate purges",
				Category: "cdn",
				Sources:  cli.EnvVars(prefix + "FASTLY_KEY"),
			},
			&cli.StringSliceFlag{ //nolint:exhaustruct
				Name:     flagCorsAllowOrigins,
				Usage:    "CORS allow origins",
				Value:    []string{"*"},
				Category: "cors",
				Sources:  cli.EnvVars(prefix + "CORS_ALLOW_ORIGINS"),
			},
			&cli.BoolFlag{ //nolint:exhaustruct
				Name:     flagCorsAllowCredentials,
				Usage:    "CORS allow credentials",
				Category: "cors",
				Sources:  cli.EnvVars(prefix + "CORS_ALLOW_CREDENTIALS"),
			},
			&cli.StringFlag{ //nolint:exhaustruct
				Name:     flagClamavServer,
				Usage:    "If set, use ClamAV to scan files. Example: tcp://clamavd:3310",
				Category: "antivirus",
				Sources:  cli.EnvVars(prefix + "CLAMAV_SERVER"),
			},
			&cli.StringFlag{ //nolint:exhaustruct
				Name:     flagPprofBind,
				Usage:    "If set, bind pprof and vips debug endpoints to this address. Example: :6060",
				Category: "debug",
				Sources:  cli.EnvVars(prefix + "BIND_PPROF"),
			},
			&cli.IntFlag{ //nolint:exhaustruct
				Name:     flagImageTransformerWorkers,
				Usage:    "number of concurrent image transformation workers (0 = 2 * GOMAXPROCS)",
				Value:    0,
				Category: "server",
				Sources:  cli.EnvVars(prefix + "IMAGE_TRANSFORMER_WORKERS"),
			},
			&cli.IntFlag{ //nolint:exhaustruct
				Name: flagImageTransformerMaxDim,
				Usage: "maximum width or height, in pixels, an image may be " +
					"resized to; bounds libvips memory use per request",
				Value:    image.DefaultMaxImageDimension,
				Category: "server",
				Sources:  cli.EnvVars(prefix + "IMAGE_TRANSFORMER_MAX_DIMENSION"),
			},
			&cli.FloatFlag{ //nolint:exhaustruct
				Name:     flagImageTransformerMaxBlur,
				Usage:    "maximum Gaussian blur sigma that may be applied to an image",
				Value:    image.DefaultMaxBlurSigma,
				Category: "server",
				Sources:  cli.EnvVars(prefix + "IMAGE_TRANSFORMER_MAX_BLUR_SIGMA"),
			},
		},
		Action: serve,
	}
}

func serve(ctx context.Context, cmd *cli.Command) error {
	logger := getLogger(cmd.Bool(flagDebug), cmd.Bool(flagLogFormatTEXT))
	logger.InfoContext(ctx, cmd.Root().Name+" v"+cmd.Root().Version)
	logFlags(ctx, logger, cmd)

	definition := server.Definition(serviceConfig(cmd))
	definition.Patterns = []string{"/"}

	if addr := cmd.String(flagPprofBind); addr != "" {
		definition = withProfiling(definition, addr)
	}

	httpServer := &http.Server{ //nolint:exhaustruct // Other settings use net/http defaults.
		Addr:              cmd.String(flagBind),
		ReadHeaderTimeout: readHeaderTimeout,
	}
	if err := serveutil.Run(ctx, httpServer, serveutil.Options{
		Logger: logger, ShutdownTimeout: shutdownTimeout, CleanupReserve: 0,
		Expire: func() { os.Exit(1) },
	}, definition); err != nil {
		return fmt.Errorf("serving Storage: %w", err)
	}

	return nil
}

// ConfigFromEnv loads Storage's service settings and reports which variables supplied them.
// The engine supplies the Hasura URL and admin secret.
func ConfigFromEnv(ctx context.Context) (server.Config, []string, error) {
	command := commandServe("STORAGE_")
	for _, flag := range command.Flags {
		if f, ok := flag.(*cli.StringFlag); ok && f.Name == flagPostgresMigrationsSource {
			f.Sources = cli.EnvVars("STORAGE_MIGRATIONS_DATABASE_URL")
		}
	}

	cfg, names, err := clienv.Config(ctx, command, func(cmd *cli.Command) (server.Config, error) {
		return serviceConfig(cmd), nil
	}, flagBind, flagDebug, flagLogFormatTEXT, flagPprofBind, flagHasuraEndpoint, flagHasuraAdminSecret)
	if err != nil {
		return cfg, nil, fmt.Errorf("loading Storage config: %w", err)
	}

	return cfg, names, nil
}

func serviceConfig(cmd *cli.Command) server.Config {
	return server.Config{
		BasePath:                 "",
		PublicURL:                cmd.String(flagPublicURL),
		APIRootPrefix:            cmd.String(flagAPIRootPrefix),
		HasuraEndpoint:           cmd.String(flagHasuraEndpoint),
		HasuraMetadata:           cmd.Bool(flagHasuraMetadata),
		HasuraAdminSecret:        cmd.String(flagHasuraAdminSecret),
		HasuraDBName:             cmd.String(flagHasuraDBName),
		S3Endpoint:               cmd.String(flagS3Endpoint),
		S3AccessKey:              cmd.String(flagS3AccessKey),
		S3SecretKey:              cmd.String(flagS3SecretKey),
		S3Region:                 cmd.String(flagS3Region),
		S3Bucket:                 cmd.String(flagS3Bucket),
		S3RootFolder:             cmd.String(flagS3RootFolder),
		S3DisableHTTPS:           cmd.Bool(flagS3DisableHTTPS),
		PostgresMigrations:       cmd.Bool(flagPostgresMigrations),
		PostgresMigrationsSource: cmd.String(flagPostgresMigrationsSource),
		CDNCacheControl:          cmd.Bool(flagCDNCacheControl),
		FastlyService:            cmd.String(flagFastlyService),
		FastlyKey:                cmd.String(flagFastlyKey),
		CORSAllowOrigins:         cmd.StringSlice(flagCorsAllowOrigins),
		CORSAllowCredentials:     cmd.Bool(flagCorsAllowCredentials),
		ClamavServer:             cmd.String(flagClamavServer),
		ImageTransformerWorkers:  cmd.Int(flagImageTransformerWorkers),
		ImageTransformerMaxDim:   cmd.Int(flagImageTransformerMaxDim),
		ImageTransformerMaxBlur:  cmd.Float(flagImageTransformerMaxBlur),
	}
}

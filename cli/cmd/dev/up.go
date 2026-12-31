package dev

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/nhost/be/services/mimir/model"
	"github.com/nhost/nhost/cli/clienv"
	"github.com/nhost/nhost/cli/cmd/config"
	"github.com/nhost/nhost/cli/cmd/run"
	"github.com/nhost/nhost/cli/cmd/software"
	"github.com/nhost/nhost/cli/dockercompose"
	"github.com/nhost/nhost/cli/project/env"
	"github.com/urfave/cli/v3"
	"golang.org/x/term"
)

func deptr[T any](t *T) T { //nolint:ireturn
	if t == nil {
		return *new(T)
	}

	return *t
}

const (
	flagHTTPPort              = "http-port"
	flagDisableTLS            = "disable-tls"
	flagPostgresPort          = "postgres-port"
	flagApplySeeds            = "apply-seeds"
	flagAuthPort              = "auth-port"
	flagStoragePort           = "storage-port"
	flagsFunctionsPort        = "functions-port"
	flagsHasuraPort           = "hasura-port"
	flagsHasuraConsolePort    = "hasura-console-port"
	flagDashboardVersion      = "dashboard-version"
	flagFunctionsVersion      = "functions-version"
	flagConfigserverImage     = "configserver-image"
	flagRunService            = "run-service"
	flagRunServiceVolume      = "run-service-volume"
	flagRunServiceHealthCheck = "run-service-healthcheck"
	flagDownOnError           = "down-on-error"
	flagCACertificates        = "ca-certificates"
	flagUser                  = "user"
)

const (
	defaultHTTPPort              = 443
	defaultPostgresPort          = 5432
	defaultFunctionsVersion      = "2.3.3"
	runServiceWaitTimeoutSeconds = 180
)

func CommandUp() *cli.Command { //nolint:funlen
	return &cli.Command{ //nolint:exhaustruct
		Name:    "up",
		Aliases: []string{},
		Usage:   "Start local development environment",
		Action:  commandUp,
		Flags: []cli.Flag{
			&cli.UintFlag{ //nolint:exhaustruct
				Name:    flagHTTPPort,
				Usage:   "HTTP port to listen on",
				Value:   defaultHTTPPort,
				Sources: cli.EnvVars("NHOST_HTTP_PORT"),
			},
			&cli.BoolFlag{ //nolint:exhaustruct
				Name:    flagDisableTLS,
				Usage:   "Disable TLS",
				Value:   false,
				Sources: cli.EnvVars("NHOST_DISABLE_TLS"),
			},
			&cli.UintFlag{ //nolint:exhaustruct
				Name:    flagPostgresPort,
				Usage:   "Postgres port to listen on",
				Value:   defaultPostgresPort,
				Sources: cli.EnvVars("NHOST_POSTGRES_PORT"),
			},
			&cli.BoolFlag{ //nolint:exhaustruct
				Name:    flagApplySeeds,
				Usage:   "Apply seeds. If the .nhost folder does not exist, seeds will be applied regardless of this flag",
				Value:   false,
				Sources: cli.EnvVars("NHOST_APPLY_SEEDS"),
			},
			&cli.UintFlag{ //nolint:exhaustruct
				Name:  flagAuthPort,
				Usage: "If specified, expose auth on this port. Not recommended",
				Value: 0,
			},
			&cli.UintFlag{ //nolint:exhaustruct
				Name:  flagStoragePort,
				Usage: "If specified, expose storage on this port. Not recommended",
				Value: 0,
			},
			&cli.UintFlag{ //nolint:exhaustruct
				Name:  flagsFunctionsPort,
				Usage: "If specified, expose functions on this port. Not recommended",
				Value: 0,
			},
			&cli.UintFlag{ //nolint:exhaustruct
				Name:  flagsHasuraPort,
				Usage: "If specified, expose hasura on this port. Not recommended",
				Value: 0,
			},
			&cli.UintFlag{ //nolint:exhaustruct
				Name:  flagsHasuraConsolePort,
				Usage: "If specified, expose hasura console on this port. Not recommended",
				Value: 0,
			},
			&cli.StringFlag{ //nolint:exhaustruct
				Name:    flagDashboardVersion,
				Usage:   "Dashboard version to use",
				Value:   "nhost/dashboard:3.18.0",
				Sources: cli.EnvVars("NHOST_DASHBOARD_VERSION"),
			},
			&cli.StringFlag{ //nolint:exhaustruct
				Name:    flagFunctionsVersion,
				Usage:   "Functions version to use",
				Value:   defaultFunctionsVersion,
				Sources: cli.EnvVars("NHOST_FUNCTIONS_VERSION"),
			},
			&cli.StringFlag{ //nolint:exhaustruct
				Name:    flagConfigserverImage,
				Hidden:  true,
				Value:   "",
				Sources: cli.EnvVars("NHOST_CONFIGSERVER_IMAGE"),
			},
			&cli.StringSliceFlag{ //nolint:exhaustruct
				Name:    flagRunService,
				Usage:   "Run service to add to the development environment. Can be passed multiple times. Comma-separated values are also accepted. Format: /path/to/run-service.toml[:overlay_name]", //nolint:lll
				Sources: cli.EnvVars("NHOST_RUN_SERVICE"),
			},
			&cli.StringSliceFlag{ //nolint:exhaustruct
				Name:    flagRunServiceVolume,
				Usage:   "Mount a local directory into a run service container. Format: service-name=/local/path:/container/path. Can be passed multiple times", //nolint:lll
				Sources: cli.EnvVars("NHOST_RUN_SERVICE_VOLUME"),
			},
			&cli.StringFlag{ //nolint:exhaustruct
				Name:    flagRunServiceHealthCheck,
				Usage:   `Local health checks as a JSON object mapping Run service names to command arrays, e.g. {"ai":["ai","healthcheck"]}`, //nolint:lll
				Sources: cli.EnvVars("NHOST_RUN_SERVICE_HEALTHCHECK"),
			},
			&cli.BoolFlag{ //nolint:exhaustruct
				Name:    flagDownOnError,
				Usage:   "Skip confirmation",
				Sources: cli.EnvVars("NHOST_YES"),
			},
			&cli.StringFlag{ //nolint:exhaustruct
				Name:    flagCACertificates,
				Usage:   "Mounts and overrides path to CA certificates in the containers",
				Sources: cli.EnvVars("NHOST_CA_CERTIFICATES"),
			},
			&cli.StringFlag{ //nolint:exhaustruct
				Name: flagUser,
				Usage: "User to run containers that write into bind mounts as. 'auto' maps " +
					"them to your uid:gid on Linux with a local rootful docker daemon, " +
					"'none' keeps the images' default user, or pass an explicit uid:gid",
				Value:   dockercompose.HostUserAuto,
				Sources: cli.EnvVars("NHOST_DOCKER_USER"),
			},
		},
		Commands: []*cli.Command{
			CommandCloud(),
		},
	}
}

func commandUp(ctx context.Context, cmd *cli.Command) error {
	ce := clienv.FromCLI(cmd)

	// projname to be root directory

	if !clienv.PathExists(ce.Path.NhostToml()) {
		return errors.New( //nolint:err113
			"no nhost project found, please run `nhost init` or `nhost config pull`",
		)
	}

	if !clienv.PathExists(ce.Path.Secrets()) {
		return errors.New( //nolint:err113
			"no secrets found, please run `nhost init` or `nhost config pull`",
		)
	}

	configserverImage := cmd.String(flagConfigserverImage)
	if configserverImage == "" {
		configserverImage = "nhost/cli:" + cmd.Root().Version
	}

	applySeeds := cmd.Bool(flagApplySeeds) || !clienv.PathExists(ce.Path.DotNhostFolder())

	hostUser, err := dockercompose.ResolveHostUser(ctx, cmd.String(flagUser))
	if err != nil {
		return fmt.Errorf("failed to resolve --%s: %w", flagUser, err)
	}

	healthChecks, err := parseRunServiceHealthChecks(cmd.String(flagRunServiceHealthCheck))
	if err != nil {
		return err
	}

	return Up(
		ctx,
		ce,
		cmd.Root().Version,
		cmd.Uint(flagHTTPPort),
		!cmd.Bool(flagDisableTLS),
		cmd.Uint(flagPostgresPort),
		applySeeds,
		dockercompose.ExposePorts{
			Auth:      cmd.Uint(flagAuthPort),
			Storage:   cmd.Uint(flagStoragePort),
			Graphql:   cmd.Uint(flagsHasuraPort),
			Console:   cmd.Uint(flagsHasuraConsolePort),
			Functions: cmd.Uint(flagsFunctionsPort),
		},
		cmd.String(flagDashboardVersion),
		cmd.String(flagFunctionsVersion),
		configserverImage,
		cmd.String(flagCACertificates),
		hostUser,
		cmd.StringSlice(flagRunService),
		cmd.StringSlice(flagRunServiceVolume),
		healthChecks,
		cmd.Bool(flagDownOnError),
	)
}

func migrations(
	ctx context.Context,
	ce *clienv.CliEnv,
	dc *dockercompose.DockerCompose,
	endpoint string,
	applySeeds bool,
) error {
	if clienv.PathExists(filepath.Join(ce.Path.NhostFolder(), "migrations", "default")) {
		ce.Infoln("Applying migrations...")

		if err := dc.ApplyMigrations(ctx, endpoint); err != nil {
			return fmt.Errorf("failed to apply migrations: %w", err)
		}
	} else {
		ce.Warnln(
			"No migrations found, make sure this is intentional or it could lead to unexpected behavior",
		)
	}

	if clienv.PathExists(filepath.Join(ce.Path.NhostFolder(), "metadata", "version.yaml")) {
		ce.Infoln("Applying metadata...")

		if err := dc.ApplyMetadata(ctx, endpoint); err != nil {
			return fmt.Errorf("failed to apply metadata: %w", err)
		}
	} else {
		ce.Warnln(
			"No metadata found, make sure this is intentional or it could lead to unexpected behavior",
		)
	}

	if applySeeds {
		if clienv.PathExists(filepath.Join(ce.Path.NhostFolder(), "seeds", "default")) {
			ce.Infoln("Applying seeds...")

			if err := dc.ApplySeeds(ctx, endpoint); err != nil {
				return fmt.Errorf("failed to apply seeds: %w", err)
			}
		}
	}

	return nil
}

func restart(
	ctx context.Context,
	ce *clienv.CliEnv,
	dc *dockercompose.DockerCompose,
	composeFile *dockercompose.ComposeFile,
	baseServices, runServiceNames []string,
) error {
	ce.Infoln("Restarting services to reapply metadata if needed...")

	args := []string{"restart"}

	for _, name := range []string{"engine", "storage", "auth", "ai", "functions"} {
		if _, ok := composeFile.Services[name]; ok {
			args = append(args, name)
		}
	}

	if err := dc.Wrapper(ctx, args...); err != nil {
		return fmt.Errorf("failed to restart services: %w", err)
	}

	ce.Infoln("Verifying services are healthy...")

	// this ensures that all services are healthy before returning
	if err := dc.Start(ctx, 0, baseServices...); err != nil {
		return fmt.Errorf("failed to wait services: %w", err)
	}

	if len(runServiceNames) == 0 {
		return nil
	}

	if _, hasEngine := composeFile.Services["engine"]; hasEngine {
		if err := dc.WaitForEngineRoutes(ctx); err != nil {
			return fmt.Errorf("before restarting Run services: %w", err)
		}
	}

	// Restore Run services' startup registrations after applying project metadata.
	ce.Infoln("Restarting Run services after project initialization...")

	if err := dc.Wrapper(ctx, append([]string{"restart"}, runServiceNames...)...); err != nil {
		return fmt.Errorf("failed to restart Run services (see nhost dev compose logs): %w", err)
	}

	if err := dc.Start(ctx, runServiceWaitTimeoutSeconds, runServiceNames...); err != nil {
		return fmt.Errorf(
			"failed to wait for restarted Run services (see nhost dev compose logs): %w",
			err,
		)
	}

	return nil
}

func reload(
	ctx context.Context,
	ce *clienv.CliEnv,
	dc *dockercompose.DockerCompose,
) error {
	ce.Infoln("Reapplying metadata...")

	if err := dc.ReloadMetadata(ctx); err != nil {
		return fmt.Errorf("failed to reapply metadata: %w", err)
	}

	return nil
}

func parseRunServiceConfigFlag(value string) (string, string, error) {
	parts := strings.Split(value, ":")
	switch len(parts) {
	case 1:
		return parts[0], "", nil
	case 2: //nolint:mnd
		return parts[0], parts[1], nil
	default:
		return "", "", fmt.Errorf( //nolint:err113
			"invalid run service format, must be /path/to/config.toml:overlay_name, got %s",
			value,
		)
	}
}

func parseRunServiceOverride(value string) (string, string, error) {
	before, after, ok := strings.Cut(value, "=")
	if !ok {
		return "", "", fmt.Errorf( //nolint:err113
			"invalid format, must be service-name=value, got %s",
			value,
		)
	}

	return before, after, nil
}

func parseRunServiceVolumes(
	flags []string,
) (map[string][]dockercompose.Volume, error) {
	result := make(map[string][]dockercompose.Volume, len(flags))

	for _, flag := range flags {
		name, vol, err := parseRunServiceOverride(flag)
		if err != nil {
			return nil, fmt.Errorf("invalid --run-service-volume: %w", err)
		}

		parts := strings.SplitN(vol, ":", 2) //nolint:mnd
		if len(parts) != 2 {                 //nolint:mnd
			return nil, fmt.Errorf( //nolint:err113
				"invalid volume format, must be /local/path:/container/path, got %s",
				vol,
			)
		}

		absSource, err := filepath.Abs(parts[0])
		if err != nil {
			return nil, fmt.Errorf("failed to resolve volume path %s: %w", parts[0], err)
		}

		result[name] = append(result[name], dockercompose.Volume{
			Type:     "bind",
			Source:   absSource,
			Target:   parts[1],
			ReadOnly: new(false),
		})
	}

	return result, nil
}

func parseRunServiceHealthChecks(value string) (map[string][]string, error) {
	if value == "" {
		return map[string][]string{}, nil
	}

	var commands map[string][]string
	if err := json.Unmarshal([]byte(value), &commands); err != nil || commands == nil {
		return nil, errors.New( //nolint:err113 // This usage error is only displayed to the caller.
			"--run-service-healthcheck must be a JSON object mapping service names to command arrays",
		)
	}

	for name, command := range commands {
		if name == "" || len(command) == 0 || strings.TrimSpace(command[0]) == "" {
			return nil, errors.New( //nolint:err113 // This usage error is only displayed to the caller.
				"--run-service-healthcheck requires a service name and a non-empty command",
			)
		}
	}

	return commands, nil
}

func processRunServices(
	ce *clienv.CliEnv,
	runServices []string,
	runServiceVolumes []string,
	healthChecks map[string][]string,
	secrets model.Secrets,
) ([]*dockercompose.RunService, error) {
	volOverrides, err := parseRunServiceVolumes(runServiceVolumes)
	if err != nil {
		return nil, err
	}

	r := make([]*dockercompose.RunService, 0, len(runServices))
	configured := make(map[string]bool, len(runServices))

	for _, runService := range runServices {
		cfgPath, overlayName, err := parseRunServiceConfigFlag(runService)
		if err != nil {
			return nil, err
		}

		cfg, err := run.Validate(ce, cfgPath, overlayName, secrets, false)
		if err != nil {
			return nil, fmt.Errorf("failed to validate run service %s: %w", cfgPath, err)
		}

		svc := &dockercompose.RunService{
			Path:               cfgPath,
			Config:             cfg,
			BindMounts:         volOverrides[cfg.GetName()],
			HealthCheckCommand: healthChecks[cfg.GetName()],
		}

		r = append(r, svc)
		configured[cfg.GetName()] = true
	}

	for name := range healthChecks {
		if !configured[name] {
			return nil, fmt.Errorf( //nolint:err113 // This usage error is only displayed to the caller.
				"health check references unconfigured Run service %q",
				name,
			)
		}
	}

	return r, nil
}

func developmentServiceGroups(services map[string]*dockercompose.Service) ([]string, []string) {
	var base, run []string
	for name := range services {
		if strings.HasPrefix(name, "run-") {
			run = append(run, name)
		} else {
			base = append(base, name)
		}
	}

	sort.Strings(base)
	sort.Strings(run)

	return base, run
}

func startProject(
	ctx context.Context,
	ce *clienv.CliEnv,
	dc *dockercompose.DockerCompose,
	composeFile *dockercompose.ComposeFile,
	applySeeds bool,
) error {
	baseServices, runServiceNames := developmentServiceGroups(composeFile.Services)

	ce.Infoln("Starting Nhost development environment...")

	if len(runServiceNames) > 0 {
		// Existing Run containers must follow the same startup order on re-up.
		if err := dc.Wrapper(ctx, append([]string{"stop"}, runServiceNames...)...); err != nil {
			return fmt.Errorf("failed to stop existing Run services: %w", err)
		}

		if err := startRunServices(ctx, ce, dc, composeFile, runServiceNames); err != nil {
			return err
		}
	}

	// Start the rest of the base stack, including the console used to apply migrations.
	if err := dc.Start(ctx, 0, baseServices...); err != nil {
		return fmt.Errorf("failed to start Nhost development environment: %w", err)
	}

	if err := migrations(ctx, ce, dc, "http://graphql:8080", applySeeds); err != nil {
		return err
	}

	if err := restart(ctx, ce, dc, composeFile, baseServices, runServiceNames); err != nil {
		return err
	}

	// Run services may register metadata at startup. Don't write live metadata
	// back into the project files when they are part of the stack.
	if len(runServiceNames) == 0 {
		ce.Infoln("Downloading metadata...")

		if err := dc.ExportMetadata(ctx, "http://graphql:8080"); err != nil {
			return fmt.Errorf("failed to export metadata: %w", err)
		}
	}

	if err := reload(ctx, ce, dc); err != nil {
		return err
	}

	return nil
}

func startRunServices(
	ctx context.Context,
	ce *clienv.CliEnv,
	dc *dockercompose.DockerCompose,
	composeFile *dockercompose.ComposeFile,
	names []string,
) error {
	core := []string{"graphql", "postgres", "storage"}

	_, hasEngine := composeFile.Services["engine"]
	if hasEngine {
		core = []string{"engine", "graphql", "postgres", "traefik"}
	} else {
		if err := dc.RemoveEngineTraefik(ctx); err != nil {
			return fmt.Errorf("failed to release private service aliases: %w", err)
		}

		if _, ok := composeFile.Services["auth"]; ok {
			core = append([]string{"auth"}, core...)
		}
	}

	ce.Infoln("Waiting for core services before starting Run services...")

	if err := dc.Start(ctx, 0, core...); err != nil {
		return fmt.Errorf("failed to start core services: %w", err)
	}

	if hasEngine {
		if err := dc.WaitForEngineRoutes(ctx); err != nil {
			return fmt.Errorf("before starting Run services: %w", err)
		}
	} else if err := dc.WaitForStorage(ctx); err != nil {
		return err //nolint:wrapcheck // WaitForStorage provides context.
	}

	ce.Infoln("Starting Run services before project migrations and metadata...")

	if err := dc.Start(ctx, runServiceWaitTimeoutSeconds, names...); err != nil {
		return fmt.Errorf("failed to start Run services (see nhost dev compose logs): %w", err)
	}

	return nil
}

func up( //nolint:funlen
	ctx context.Context,
	ce *clienv.CliEnv,
	appVersion string,
	dc *dockercompose.DockerCompose,
	httpPort uint,
	useTLS bool,
	postgresPort uint,
	applySeeds bool,
	ports dockercompose.ExposePorts,
	dashboardVersion string,
	functionsVersion string,
	configserverImage string,
	caCertificatesPath string,
	hostUser string,
	runServices []string,
	runServiceVolumes []string,
	healthChecks map[string][]string,
) error {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	var secrets model.Secrets
	if err := clienv.UnmarshalFile(ce.Path.Secrets(), &secrets, env.Unmarshal); err != nil {
		return fmt.Errorf(
			"failed to parse secrets, make sure secret values are between quotes: %w",
			err,
		)
	}

	cfg, err := config.Validate(ce, "local", secrets)
	if err != nil {
		return fmt.Errorf("failed to validate config: %w", err)
	}

	// Creating .nhost would make a retry skip first-run seeds.
	if err := dockercompose.PrepareEngine(
		ctx, cfg, ce.LocalSubdomain(), httpPort, useTLS, ce.Path.NhostFolder(), ports, hostUser,
	); err != nil {
		return fmt.Errorf("preparing engine: %w", err)
	}

	if err := os.MkdirAll(ce.Path.DotNhostFolder(), 0o755); err != nil { //nolint:mnd
		return fmt.Errorf("failed to create .nhost folder: %w", err)
	}

	appID, err := clienv.GetOrCreateAppID(ce.Path.AppID())
	if err != nil {
		return fmt.Errorf("failed to get app id: %w", err)
	}

	ctxWithTimeout, cancel := context.WithTimeout(ctx, 5*time.Second) //nolint:mnd
	defer cancel()

	ce.Infoln("Checking versions...")

	if err := software.CheckVersions(ctxWithTimeout, ce, cfg, appVersion); err != nil {
		ce.Warnln("Problem verifying recommended versions: %s", err.Error())
	}

	runServicesCfg, err := processRunServices(
		ce, runServices, runServiceVolumes, healthChecks, secrets,
	)
	if err != nil {
		return err
	}

	ce.Infoln("Setting up Nhost development environment...")

	composeFile, err := dockercompose.ComposeFileFromConfig(
		ctx,
		cfg,
		ce.LocalSubdomain(),
		ce.ProjectName(),
		httpPort,
		useTLS,
		postgresPort,
		ce.Path.NhostFolder(),
		ce.Path.DotNhostFolder(),
		ce.Path.Root(),
		ports,
		ce.Branch(),
		dashboardVersion,
		functionsVersion,
		configserverImage,
		appID,
		clienv.PathExists(ce.Path.Functions()),
		hostUser,
		caCertificatesPath,
		runServicesCfg...,
	)
	if err != nil {
		return fmt.Errorf("failed to generate docker-compose.yaml: %w", err)
	}

	if err := dc.WriteComposeFile(composeFile); err != nil {
		return fmt.Errorf("failed to write docker-compose.yaml: %w", err)
	}

	if err := startProject(ctx, ce, dc, composeFile, applySeeds); err != nil {
		return err
	}

	ce.Infoln("Nhost development environment started.")

	if _, hasEngine := composeFile.Services["engine"]; hasEngine {
		ce.Infoln("Auth, Storage and GraphQL run in the engine service.")
	}

	printInfo(ce.LocalSubdomain(), httpPort, postgresPort, useTLS, runServicesCfg)

	return nil
}

func printInfo(
	subdomain string,
	httpPort, postgresPort uint,
	useTLS bool,
	runServices []*dockercompose.RunService,
) {
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 4, ' ', 0) //nolint:mnd
	fmt.Fprintf(w, "URLs:\n")
	fmt.Fprintf(
		w,
		"- Postgres:\t\tpostgres://postgres:postgres@localhost:%d/local\n",
		postgresPort,
	)
	fmt.Fprintf(w, "- Hasura:\t\t%s\n", dockercompose.URL(
		subdomain, "hasura", httpPort, useTLS,
	))
	fmt.Fprintf(w, "- GraphQL:\t\t%s\n", dockercompose.URL(
		subdomain, "graphql", httpPort, useTLS,
	))
	fmt.Fprintf(w, "- Auth:\t\t%s\n", dockercompose.URL(
		subdomain, "auth", httpPort, useTLS,
	))
	fmt.Fprintf(w, "- Storage:\t\t%s\n", dockercompose.URL(
		subdomain, "storage", httpPort, useTLS,
	))
	fmt.Fprintf(w, "- Functions:\t\t%s\n", dockercompose.URL(
		subdomain, "functions", httpPort, useTLS,
	))
	fmt.Fprintf(w, "- Dashboard:\t\t%s\n", dockercompose.URL(
		subdomain, "dashboard", httpPort, useTLS,
	))
	fmt.Fprintf(w, "- Mailhog:\t\t%s\n", dockercompose.URL(
		subdomain, "mailhog", httpPort, useTLS,
	))

	for _, svc := range runServices {
		for _, port := range svc.Config.GetPorts() {
			if deptr(port.GetPublish()) {
				fmt.Fprintf(
					w,
					"- run-%s:\t\tFrom laptop:\t%s://localhost:%d\n",
					svc.Config.Name,
					port.GetType(),
					port.GetPort(),
				)
				fmt.Fprintf(
					w,
					"\t\tFrom services:\t%s://run-%s:%d\n",
					port.GetType(),
					svc.Config.Name,
					port.GetPort(),
				)
			}
		}
	}

	fmt.Fprintf(w, "\n")
	fmt.Fprintf(w, "SDK Configuration:\n")
	fmt.Fprintf(w, " Subdomain:\t%s\n", subdomain)
	fmt.Fprintf(w, " Region:\tlocal\n")
	fmt.Fprintf(w, "")
	fmt.Fprintf(w, "Run `nhost up` to reload the development environment\n")
	fmt.Fprintf(w, "Run `nhost down` to stop the development environment\n")
	fmt.Fprintf(w, "Run `nhost logs` to watch the logs\n")

	w.Flush()
}

func upErr(
	ce *clienv.CliEnv,
	dc *dockercompose.DockerCompose,
	downOnError bool,
	err error,
) error {
	if !downOnError {
		if !term.IsTerminal(int(os.Stdin.Fd())) {
			return err
		}

		ce.Warnln("%s", err.Error())
		ce.PromptMessage("Do you want to stop Nhost's development environment? [y/N] ")

		resp, promptErr := ce.PromptInput(false)
		if promptErr != nil {
			ce.Warnln("failed to read input: %s", promptErr)
			return err
		}

		if resp != "y" && resp != "Y" {
			return err
		}
	}

	ce.Infoln("Stopping Nhost development environment...")

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	if err := dc.Stop(ctx, false); err != nil {
		ce.Warnln("failed to stop Nhost development environment: %s", err)
	}

	return err
}

func Up(
	ctx context.Context,
	ce *clienv.CliEnv,
	appVersion string,
	httpPort uint,
	useTLS bool,
	postgresPort uint,
	applySeeds bool,
	ports dockercompose.ExposePorts,
	dashboardVersion string,
	functionsVersion string,
	configserverImage string,
	caCertificatesPath string,
	hostUser string,
	runServices []string,
	runServiceVolumes []string,
	healthChecks map[string][]string,
	downOnError bool,
) error {
	dc := dockercompose.New(ce.Path.WorkingDir(), ce.Path.DockerCompose(), ce.ProjectName())

	if err := up(
		ctx,
		ce,
		appVersion,
		dc,
		httpPort,
		useTLS,
		postgresPort,
		applySeeds,
		ports,
		dashboardVersion,
		functionsVersion,
		configserverImage,
		caCertificatesPath,
		hostUser,
		runServices,
		runServiceVolumes,
		healthChecks,
	); err != nil {
		if errors.Is(err, dockercompose.ErrEngineUnsupported) ||
			errors.Is(err, dockercompose.ErrEngineImageUnavailable) {
			return err
		}

		return upErr(ce, dc, downOnError, err) //nolint:contextcheck
	}

	return nil
}

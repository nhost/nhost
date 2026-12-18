package dockercompose

import (
	"errors"
	"fmt"
	"maps"
	"strconv"
	"time"

	"github.com/nhost/be/services/mimir/model"
)

const (
	enginePort = 8000

	// Engine shutdown defaults, matching its serve command, and the extra time
	// Docker waits after the shutdown timeout before killing the container.
	engineShutdownTimeout = 30 * time.Second
	engineCleanupReserve  = 5 * time.Second
	engineStopMargin      = 10 * time.Second
)

// ErrEngineUnsupported indicates a configuration incompatible with the shared engine.
var ErrEngineUnsupported = errors.New("unsupported experimental engine configuration")

// ErrEngineImageUnavailable indicates the engine image is neither local nor pullable.
var ErrEngineImageUnavailable = errors.New("experimental engine image unavailable")

func hasAuthJWT(cfg *model.ConfigConfig) bool {
	secrets := cfg.GetHasura().GetJwtSecrets()
	return len(secrets) > 0 && IsJWTSecretCompatibleWithHasuraAuth(secrets[0])
}

// ValidateEngine checks whether the engine can replace the standalone services.
func ValidateEngine(cfg *model.ConfigConfig, ports ExposePorts) error {
	switch {
	case cfg.GetExperimental().GetEngine() == nil:
		return nil
	case ports.Auth != 0 || ports.Storage != 0:
		return fmt.Errorf(
			"%w: direct ports (--auth-port and --storage-port) are unsupported; use the Traefik endpoints instead",
			ErrEngineUnsupported,
		)
	case cfg.GetHasura().GetAuthHook() != nil:
		return fmt.Errorf("%w: Auth requires hasura.authHook to be unset", ErrEngineUnsupported)
	case !hasAuthJWT(cfg):
		return fmt.Errorf(
			"%w: Auth requires a compatible JWT secret in hasura.jwtSecrets[0]",
			ErrEngineUnsupported,
		)
	default:
		return nil
	}
}

func engine( //nolint:funlen // mostly the service literal
	cfg *model.ConfigConfig,
	subdomain string,
	httpPort uint,
	useTLS bool,
	nhostFolder string,
	hostUser string,
) (*Service, error) {
	// Generate each component without globals so flattening can't hide a conflict.
	components := *cfg
	global := deptr(cfg.Global)
	global.Environment = nil
	components.Global = &global

	authService, err := auth(&components, subdomain, httpPort, useTLS, nhostFolder, 0)
	if err != nil {
		return nil, fmt.Errorf("building engine Auth: %w", err)
	}

	storageService, err := storage(&components, subdomain, useTLS, httpPort, 0)
	if err != nil {
		return nil, fmt.Errorf("building engine Storage: %w", err)
	}

	graph, err := constellation(&components, subdomain, useTLS, httpPort, nhostFolder, "", "")
	if err != nil {
		return nil, fmt.Errorf("building engine Constellation: %w", err)
	}

	env, err := engineEnvironment(
		authService.Environment,
		storageService.Environment,
		graph.Environment,
		cfg.GetGlobal().GetEnvironment(),
	)
	if err != nil {
		return nil, err
	}

	stopGracePeriod, err := engineStopGracePeriod(env)
	if err != nil {
		return nil, err
	}

	return &Service{
		Image:           "nhost/engine:" + deptr(cfg.GetExperimental().GetEngine().GetVersion()),
		PullPolicy:      "never",
		StopGracePeriod: stopGracePeriod,
		DependsOn:       storageService.DependsOn,
		EntryPoint:      nil,
		Command:         []string{"serve"},
		Environment:     env,
		ExtraHosts:      extraHosts,
		HealthCheck: &HealthCheck{
			Test: []string{
				"CMD", "wget", "-q", "-O", "/dev/null", "http://127.0.0.1:8000/healthz",
			},
			Timeout:     "60s",
			Interval:    "5s",
			StartPeriod: "60s",
		},
		Labels:     engineLabels(useTLS),
		Networks:   nil,
		Ports:      nil,
		Restart:    "always",
		User:       hostUserSpec(hostUser),
		Volumes:    authService.Volumes,
		WorkingDir: nil,
	}, nil
}

func engineEnvironment(
	authEnv, storageEnv, constellationEnv Environment,
	globals []*model.ConfigGlobalEnvironmentVariable,
) (Environment, error) {
	// Constellation needs HASURA_GRAPHQL_DATABASE_URL for metadata. Auth's legacy
	// value can point to the migration role, so give it explicit connections instead.
	env := Environment{
		"ENGINE_BIND":                    ":8000",
		"POSTGRES_CONNECTION":            "postgres://nhost_hasura@postgres:5432/local",
		"POSTGRES_MIGRATIONS_CONNECTION": "postgres://nhost_auth_admin@postgres:5432/local",
	}

	add := func(key, value string) error {
		if prev, ok := env[key]; ok && prev != value {
			return fmt.Errorf("%w: conflicting values for %s", ErrEngineUnsupported, key)
		}

		env[key] = value

		return nil
	}
	for i, component := range []Environment{authEnv, storageEnv, constellationEnv} {
		for key, value := range component {
			if i == 0 && key == "HASURA_GRAPHQL_DATABASE_URL" {
				continue
			}

			if err := add(key, value); err != nil {
				return nil, err
			}
		}
	}

	for _, v := range globals {
		if err := add(v.Name, v.Value); err != nil {
			return nil, err
		}
	}

	return env, nil
}

// engineStopGracePeriod validates the engine's shutdown settings as its serve
// command does and returns the shutdown timeout plus margin in whole seconds.
// Errors name the variable but never echo its value.
func engineStopGracePeriod(env Environment) (string, error) {
	parse := func(key string, fallback time.Duration) (time.Duration, error) {
		if env[key] == "" {
			return fallback, nil
		}

		d, err := time.ParseDuration(env[key])
		if err != nil {
			return 0, fmt.Errorf("%w: %s must be a duration such as 30s", ErrEngineUnsupported, key)
		}

		return d, nil
	}

	timeout, err := parse("ENGINE_SHUTDOWN_TIMEOUT", engineShutdownTimeout)
	if err != nil {
		return "", err
	}

	if timeout <= 0 {
		return "", fmt.Errorf("%w: ENGINE_SHUTDOWN_TIMEOUT must be positive", ErrEngineUnsupported)
	}

	reserve, err := parse("ENGINE_SHUTDOWN_CLEANUP_RESERVE", engineCleanupReserve)
	if err != nil {
		return "", err
	}

	if reserve < 0 || reserve >= timeout {
		return "", fmt.Errorf(
			"%w: ENGINE_SHUTDOWN_CLEANUP_RESERVE must be at least zero and below ENGINE_SHUTDOWN_TIMEOUT",
			ErrEngineUnsupported,
		)
	}

	// Round up in seconds rather than adding durations, which could overflow.
	seconds := int64(timeout / time.Second)
	if timeout%time.Second != 0 {
		seconds++
	}

	return strconv.FormatInt(seconds+int64(engineStopMargin/time.Second), 10) + "s", nil
}

func engineLabels(useTLS bool) map[string]string {
	labels := map[string]string{
		"traefik.enable": "true",
		"traefik.http.middlewares.engine-ingress.headers.customrequestheaders.X-Nhost-Engine-Ingress": "1",
	}
	for _, name := range []string{"auth", "storage", "graphql"} {
		rule := traefikHostMatch(name)
		if name == "storage" {
			rule += " && PathPrefix(`/v1`)"
		}

		ingress := Ingress{
			Name:    "engine-" + name,
			TLS:     useTLS,
			Rule:    rule,
			Port:    enginePort,
			Rewrite: nil,
		}
		maps.Copy(labels, ingress.Labels())
		labels["traefik.http.middlewares."+name+"-prefix.addprefix.prefix"] = "/" + name
		labels["traefik.http.routers."+ingress.Name+".middlewares"] = name + "-prefix,engine-ingress"
	}

	return labels
}

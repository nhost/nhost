package dockercompose

import (
	"context"
	"crypto/rsa"
	"crypto/x509"
	json "encoding/json/v2"
	"encoding/pem"
	"errors"
	"fmt"
	"maps"
	"strconv"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/nhost/be/services/mimir/model"
)

const (
	enginePort        = 8000
	engineRoutesLabel = "io.nhost.cli.engine-routes"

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

// validateEngine checks whether the engine can replace the standalone services.
func validateEngine(cfg *model.ConfigConfig, ports ExposePorts) error {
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
	}

	secret := cfg.GetHasura().GetJwtSecrets()[0]
	if strings.HasPrefix(*secret.Type, "RS") {
		if _, err := jwt.ParseRSAPrivateKeyFromPEM([]byte(deptr(secret.SigningKey))); err != nil {
			return fmt.Errorf(
				"%w: Auth requires a PEM-encoded RSA private key in hasura.jwtSecrets[0].signingKey",
				ErrEngineUnsupported,
			)
		}

		if !validEngineRSAPublicKey(*secret.Key) {
			return fmt.Errorf(
				"%w: hasura.jwtSecrets[0].key must be a PEM-encoded RSA public key (PKIX or PKCS1); "+
					"to extract it from a certificate, use openssl x509 -pubkey -noout",
				ErrEngineUnsupported,
			)
		}
	}

	if !validEngineJWTHeader(secret.Header) {
		return fmt.Errorf(
			"%w: hasura.jwtSecrets[0].header must be a JSON object with type Authorization, Cookie or CustomHeader; "+
				"Cookie and CustomHeader require a nonempty name",
			ErrEngineUnsupported,
		)
	}

	// Constellation's jwtconfig.validateClaimsConfig treats empty settings as unset.
	if len(secret.ClaimsMap) == 0 {
		return nil
	}

	var conflict string
	switch {
	case deptr(secret.ClaimsNamespace) != "":
		conflict = "claims_namespace"
	case deptr(secret.ClaimsNamespacePath) != "":
		conflict = "claims_namespace_path"
	case deptr(secret.ClaimsFormat) != "":
		conflict = "claims_format"
	default:
		return nil
	}

	return fmt.Errorf(
		"%w: hasura.jwtSecrets[0] cannot have both claims_map and %s",
		ErrEngineUnsupported,
		conflict,
	)
}

func validEngineJWTHeader(raw *string) bool {
	if raw == nil {
		return true
	}

	var header struct {
		Type string `json:"type"`
		Name string `json:"name"`
	}
	// Decode as Constellation does: json/v2 matches names by exact case and rejects duplicates.
	if err := json.Unmarshal([]byte(*raw), &header); err != nil {
		return false
	}

	switch header.Type {
	case "Authorization":
		return true
	case "Cookie", "CustomHeader":
		return header.Name != ""
	default:
		return false
	}
}

func validEngineRSAPublicKey(key string) bool {
	// Auth also accepts certificates, but Constellation doesn't.
	block, _ := pem.Decode([]byte(key))
	if block == nil {
		return false
	}

	if public, err := x509.ParsePKIXPublicKey(block.Bytes); err == nil {
		_, ok := public.(*rsa.PublicKey)
		return ok
	}

	_, err := x509.ParsePKCS1PublicKey(block.Bytes)

	return err == nil
}

// PrepareEngine validates the configured engine and ensures its image is available
// without writing any project files. It does nothing for standalone services.
func PrepareEngine(
	ctx context.Context,
	cfg *model.ConfigConfig,
	subdomain string,
	httpPort uint,
	useTLS bool,
	nhostFolder string,
	ports ExposePorts,
	hostUser string,
) error {
	if cfg.GetExperimental().GetEngine() == nil {
		return nil
	}

	if err := validateEngine(cfg, ports); err != nil {
		return err
	}

	svc, err := engine(cfg, subdomain, httpPort, useTLS, nhostFolder, hostUser)
	if err != nil {
		return err
	}

	return ensureEngineImage(ctx, svc.Image)
}

func engine( //nolint:funlen // mostly the service literal
	cfg *model.ConfigConfig,
	subdomain string,
	httpPort uint,
	useTLS bool,
	nhostFolder string,
	hostUser string,
) (*Service, error) {
	for _, route := range privateEngineRoutes() {
		if httpPort == route.port {
			return nil, fmt.Errorf(
				"%w: HTTP port %d is reserved for %s; choose another port with --http-port or NHOST_HTTP_PORT",
				ErrEngineUnsupported,
				httpPort,
				route.host,
			)
		}
	}

	// Generate each component without globals so flattening can't hide a conflict.
	components := *cfg
	global := deptr(cfg.Global)
	global.Environment = nil
	components.Global = &global

	authService, err := auth(&components, subdomain, httpPort, useTLS, nhostFolder, 0)
	if err != nil {
		return nil, fmt.Errorf("%w: building engine Auth: %w", ErrEngineUnsupported, err)
	}

	storageService, err := storage(&components, subdomain, useTLS, httpPort, 0)
	if err != nil {
		return nil, fmt.Errorf("%w: building engine Storage: %w", ErrEngineUnsupported, err)
	}

	graph, err := constellation(&components, subdomain, useTLS, httpPort, nhostFolder, "", "")
	if err != nil {
		return nil, fmt.Errorf("%w: building engine Constellation: %w", ErrEngineUnsupported, err)
	}

	// Constellation allows credentials, so it rejects origins that match every site.
	for origin := range strings.SplitSeq(graph.Environment["CONSTELLATION_CORS_ALLOWED_ORIGINS"], ",") {
		if origin != "" && strings.Trim(origin, "*") == "" {
			return nil, fmt.Errorf(
				"%w: a CORS origin in auth.redirections can't consist only of '*'; "+
					"use an explicit URL or a pattern such as https://*.example.com",
				ErrEngineUnsupported,
			)
		}
	}

	env, err := engineEnvironment(
		cfg,
		authService.Environment,
		storageService.Environment,
		graph.Environment,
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
	cfg *model.ConfigConfig,
	authEnv, storageEnv, constellationEnv Environment,
) (Environment, error) {
	// Older Auth versions put the migration role in HASURA_GRAPHQL_DATABASE_URL.
	// Keep Constellation's value for metadata and set both Auth roles explicitly.
	env := Environment{
		"ENGINE_BIND":                  ":8000",
		"ENGINE_ADMIN_SECRET":          cfg.GetHasura().GetAdminSecret(),
		"ENGINE_HASURA_URL":            hasuraOrigin,
		"AUTH_DATABASE_URL":            authDatabaseURL,
		"AUTH_MIGRATIONS_DATABASE_URL": authMigrationsDatabaseURL,
	}
	maps.Copy(env, constellationEnv)
	delete(env, "CONSTELLATION_ADMIN_SECRET")
	delete(env, "CONSTELLATION_DEBUG")

	// An empty destination drops a standalone setting. Only Storage needs a prefix.
	rename := map[string]string{ //nolint:gosec // G101: variable names, not credentials.
		"AUTH_HOST":                      "",
		"AUTH_PORT":                      "",
		"BIND":                           "",
		"HASURA_ENDPOINT":                "",
		"HASURA_GRAPHQL_ADMIN_SECRET":    "",
		"HASURA_GRAPHQL_DATABASE_URL":    "",
		"HASURA_GRAPHQL_GRAPHQL_URL":     "",
		"POSTGRES_MIGRATIONS_CONNECTION": "",
		"HASURA_GRAPHQL_JWT_SECRET":      "AUTH_JWT_SECRET",
		"POSTGRES_MIGRATIONS_SOURCE":     "STORAGE_MIGRATIONS_DATABASE_URL",
	}
	add := func(component Environment, prefix string) {
		for key, value := range component {
			name, ok := rename[key]
			if !ok {
				name = prefix + key
			}

			if name != "" {
				env[name] = value
			}
		}
	}
	add(authEnv, "")
	add(storageEnv, "STORAGE_")

	for _, v := range cfg.GetGlobal().GetEnvironment() {
		if prev, ok := env[v.Name]; ok && prev != v.Value {
			return nil, fmt.Errorf(
				"%w: conflicting values for %s; remove the global variable from nhost.toml",
				ErrEngineUnsupported, v.Name,
			)
		}

		env[v.Name] = v.Value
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

type privateEngineRoute struct {
	mount string
	host  string
	port  uint
}

func privateEngineRoutes() []privateEngineRoute {
	return []privateEngineRoute{
		{mount: "auth", host: "hasura-auth-service", port: authPort},
		{mount: "storage", host: "hasura-storage-service", port: storagePort},
	}
}

func addPrivateEngineRoutes(traefik *Service) {
	traefik.Labels = map[string]string{engineRoutesLabel: "true"}
	network := traefik.Networks["default"]

	for _, route := range privateEngineRoutes() {
		network.Aliases = append(network.Aliases, route.host)

		// Only unpublished listeners get the standalone limits and forwarded headers.
		prefix := "--entrypoints.private-" + route.mount
		traefik.Command = append(traefik.Command,
			fmt.Sprintf("%s.address=:%d", prefix, route.port),
			prefix+".transport.respondingtimeouts.readtimeout=0",
			prefix+".forwardedheaders.insecure=true",
		)
	}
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

	for _, route := range privateEngineRoutes() {
		ingress := Ingress{
			Name:    "private-" + route.mount,
			TLS:     false,
			Rule:    "Host(`" + route.host + "`)",
			Port:    enginePort,
			Rewrite: nil,
		}
		maps.Copy(labels, ingress.Labels())

		router := "traefik.http.routers." + ingress.Name
		labels[router+".entrypoints"] = ingress.Name
		labels[router+".middlewares"] = route.mount + "-prefix,engine-ingress"
	}

	return labels
}

package dockercompose

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"

	"github.com/nhost/be/services/mimir/model"
	"github.com/nhost/be/services/mimir/schema/appconfig"
)

const lastKnownAuthReleaseWithoutOIDC = "0.54.1"

var (
	errOIDCRequiresHTTPS    = errors.New("auth.method.oidc requires HTTPS on the local Auth URL")
	errOIDCImageUnsupported = errors.New("auth.method.oidc is not supported by the selected Auth image")

	// Match release, beta and architecture tags published for nhost/auth, not custom builds.
	authReleaseTag = regexp.MustCompile(`^v?([0-9]+\.[0-9]+\.[0-9]+)(-beta[0-9]+)?(-(x86_64|aarch64))?$`)
)

func traefikHostMatch(name string) string {
	return fmt.Sprintf(
		"(HostRegexp(`^.+\\.%s\\.local\\.nhost\\.run$`) || Host(`local.%s.nhost.run`))", name, name,
	)
}

func authIngress(version string, useTLS bool) Ingress {
	ingress := Ingress{
		Name:    "auth",
		TLS:     useTLS,
		Rule:    traefikHostMatch("auth"),
		Port:    authPort,
		Rewrite: nil,
	}

	// Older Auth images register their routes without the /v1 prefix.
	if version != "0.0.0-dev" && appconfig.CompareVersions(version, "0.22.0") < 0 {
		ingress.Rule += " && PathPrefix(`/v1`)"
		ingress.Rewrite = &Rewrite{
			Regex:       "/v1(/|$$)(.*)",
			Replacement: "/$$2",
		}
	}

	return ingress
}

func validCallbackPort(port string) bool {
	if port == "" {
		return true // HTTPS uses its default port.
	}

	number, err := strconv.ParseUint(port, 10, 16)

	return err == nil && number != 0
}

func validateOIDCCallbackBase(serverURL string) error {
	callbackBase, err := url.Parse(serverURL)
	if err == nil && callbackBase.Scheme == schemeHTTPS && callbackBase.Hostname() != "" &&
		callbackBase.User == nil && !callbackBase.ForceQuery && callbackBase.RawQuery == "" &&
		callbackBase.Fragment == "" && validCallbackPort(callbackBase.Port()) {
		return nil
	}

	// A project override can contain credentials, including in its path.
	var location string
	if err == nil && callbackBase.Scheme != "" && callbackBase.Hostname() != "" {
		location = fmt.Sprintf(" (got %q)", callbackBase.Scheme+"://"+callbackBase.Host)
	}

	return fmt.Errorf(
		"%w%s. Keep TLS enabled and omit --auth-port, or set AUTH_SERVER_URL in global.environment "+
			"to the HTTPS URL of a TLS-terminating proxy. The URL must omit user info, query strings, and fragments, "+
			"and any explicit port must be between 1 and 65535",
		errOIDCRequiresHTTPS,
		location,
	)
}

func auth( //nolint:funlen
	cfg *model.ConfigConfig,
	subdomain string,
	httpPort uint,
	useTLS bool,
	nhostFolder string,
	exposePort uint,
) (*Service, error) {
	if exposePort != 0 {
		httpPort = exposePort
	}

	envars, err := appconfig.HasuraAuthEnv(
		cfg,
		"http://graphql:8080/v1/graphql",
		URL(subdomain, "auth", httpPort, useTLS && exposePort == 0)+"/v1",
		"postgres://nhost_hasura@postgres:5432/local",
		"postgres://nhost_auth_admin@postgres:5432/local",
		&model.ConfigSmtp{
			User:     new("user"),
			Password: new("password"),
			Sender:   new("auth@example.com"),
			Host:     new("mailhog"),
			Port:     new(uint16(1025)), //nolint:mnd
			Secure:   new(false),
			Method:   new("LOGIN"),
		},
		false,
		false,
		"00000000-0000-0000-0000-000000000000",
		"5181f67e2844e4b60d571fa346cac9c37fc00d1ff519212eae6cead138e639ba",
		"https://local.nhost.run",
	)
	if err != nil {
		return nil, fmt.Errorf("failed to get hasura env vars: %w", err)
	}

	env := make(map[string]string, len(envars))
	for _, v := range envars {
		env[v.Name] = v.Value
	}

	version := *cfg.Auth.Version

	// Auth requires HTTPS for OIDC callbacks. Check the final AUTH_SERVER_URL
	// after global.environment overrides so the CLI can report how to fix it.
	if len(cfg.GetAuth().GetMethod().GetOidc()) > 0 {
		if err := validateOIDCCallbackBase(env["AUTH_SERVER_URL"]); err != nil {
			return nil, err
		}

		if release := authReleaseTag.FindStringSubmatch(version); release != nil &&
			appconfig.CompareVersions(release[1], lastKnownAuthReleaseWithoutOIDC) <= 0 {
			return nil, fmt.Errorf(
				"%w: nhost/auth:%s; set auth.version to a build that supports custom OIDC providers",
				errOIDCImageUnsupported, version,
			)
		}
	}

	return &Service{
		Image: "nhost/auth:" + version,
		DependsOn: map[string]DependsOn{
			"graphql": {
				Condition: "service_healthy",
			},
			"postgres": {
				Condition: "service_healthy",
			},
		},
		EntryPoint:  nil,
		Command:     nil,
		Environment: env,
		ExtraHosts:  extraHosts,
		HealthCheck: &HealthCheck{
			Test:        []string{"CMD", "wget", "--spider", "-S", "http://localhost:4000/healthz"},
			Timeout:     "60s",
			Interval:    "5s",
			StartPeriod: "60s",
		},
		Labels: Ingresses{
			authIngress(version, useTLS),
		}.Labels(),
		Networks: networkAliases("hasura-auth-service"),
		Ports:    ports(exposePort, authPort),
		Restart:  "always",
		User:     nil,
		Volumes: []Volume{
			{
				Type:     "bind",
				Source:   nhostFolder + "/emails",
				Target:   "/app/email-templates",
				ReadOnly: new(false),
			},
		},
		WorkingDir: nil,
	}, nil
}

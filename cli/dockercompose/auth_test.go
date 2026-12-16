package dockercompose //nolint:testpackage

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/nhost/be/services/mimir/model"
	"github.com/nhost/nhost/cli/project"
)

func expectedAuth() *Service {
	return &Service{
		Image:   "nhost/auth:0.31.0",
		Command: nil,
		DependsOn: map[string]DependsOn{
			"graphql":  {Condition: "service_healthy"},
			"postgres": {Condition: "service_healthy"},
		},
		EntryPoint: nil,
		Environment: map[string]string{
			"AUTH_ACCESS_CONTROL_ALLOWED_EMAILS":        "asd@asd.com",
			"AUTH_ACCESS_CONTROL_ALLOWED_EMAIL_DOMAINS": "asd.com",
			"AUTH_ACCESS_CONTROL_ALLOWED_REDIRECT_URLS": "http://localhost:3000",
			"AUTH_ACCESS_CONTROL_BLOCKED_EMAILS":        "qwe@wqe.com",
			"AUTH_ACCESS_CONTROL_BLOCKED_EMAIL_DOMAINS": "qwe.com",
			"AUTH_ACCESS_TOKEN_EXPIRES_IN":              "900",
			"AUTH_ANONYMOUS_USERS_ENABLED":              "true",
			"AUTH_API_PREFIX":                           "/v1",
			"AUTH_CLIENT_URL":                           "http://localhost:3000",
			"AUTH_CONCEAL_ERRORS":                       "true",
			"AUTH_DISABLE_AUTO_SIGNUP":                  "false",
			"AUTH_TURNSTILE_SECRET":                     "turnstileSecretKey",
			"AUTH_DISABLE_NEW_USERS":                    "false",
			"AUTH_DISABLE_SIGNUP":                       "false",
			"AUTH_EMAIL_PASSWORDLESS_ENABLED":           "true",
			"AUTH_EMAIL_SIGNIN_EMAIL_VERIFIED_REQUIRED": "true",
			"AUTH_ENCRYPTION_KEY":                       "5181f67e2844e4b60d571fa346cac9c37fc00d1ff519212eae6cead138e639ba",
			"AUTH_GRAVATAR_DEFAULT":                     "gravatarDefault",
			"AUTH_GRAVATAR_ENABLED":                     "true",
			"AUTH_GRAVATAR_RATING":                      "gravatarRating",
			"AUTH_HOST":                                 "0.0.0.0",
			"AUTH_JWT_AUDIENCE":                         "https://local.nhost.run",
			"AUTH_JWT_CUSTOM_CLAIMS":                    `{"customClaimKey":"customClaimValue"}`,
			"AUTH_JWT_CUSTOM_CLAIMS_DEFAULTS":           `{}`,
			"AUTH_LOCALE_ALLOWED_LOCALES":               "en,se,ca,es",
			"AUTH_LOCALE_DEFAULT":                       "en",
			"AUTH_MFA_ENABLED":                          "true",
			"AUTH_MFA_TOTP_ISSUER":                      "totpIssuer",
			"AUTH_OTP_EMAIL_ENABLED":                    "true",
			"AUTH_PASSWORD_HIBP_ENABLED":                "true",
			"AUTH_PASSWORD_MIN_LENGTH":                  "12",
			"AUTH_PORT":                                 "4000",
			"AUTH_PROVIDER_APPLE_AUDIENCE":              "audience",
			"AUTH_PROVIDER_APPLE_CLIENT_ID":             "appleClientId",
			"AUTH_PROVIDER_APPLE_ENABLED":               "true",
			"AUTH_PROVIDER_APPLE_KEY_ID":                "appleKeyId",
			"AUTH_PROVIDER_APPLE_PRIVATE_KEY":           "applePrivateKey",
			"AUTH_PROVIDER_APPLE_SCOPE":                 "",
			"AUTH_PROVIDER_APPLE_TEAM_ID":               "appleTeamId",
			"AUTH_PROVIDER_AZUREAD_CLIENT_ID":           "azureadClientId",
			"AUTH_PROVIDER_AZUREAD_CLIENT_SECRET":       "azureadClientSecret",
			"AUTH_PROVIDER_AZUREAD_ENABLED":             "true",
			"AUTH_PROVIDER_AZUREAD_TENANT":              "azureadTenant",
			"AUTH_PROVIDER_BITBUCKET_CLIENT_ID":         "bitbucketClientId",
			"AUTH_PROVIDER_BITBUCKET_CLIENT_SECRET":     "bitbucketClientSecret",
			"AUTH_PROVIDER_BITBUCKET_ENABLED":           "true",
			"AUTH_PROVIDER_DISCORD_AUDIENCE":            "audience",
			"AUTH_PROVIDER_DISCORD_CLIENT_ID":           "discordClientId",
			"AUTH_PROVIDER_DISCORD_CLIENT_SECRET":       "discordClientSecret",
			"AUTH_PROVIDER_DISCORD_ENABLED":             "true",
			"AUTH_PROVIDER_DISCORD_SCOPE":               "identify,email",
			"AUTH_PROVIDER_ENTRAID_CLIENT_ID":           "entraidClientId",
			"AUTH_PROVIDER_ENTRAID_CLIENT_SECRET":       "entraidClientSecret",
			"AUTH_PROVIDER_ENTRAID_ENABLED":             "true",
			"AUTH_PROVIDER_ENTRAID_TENANT":              "entraidTenant",
			"AUTH_PROVIDER_FACEBOOK_AUDIENCE":           "audience",
			"AUTH_PROVIDER_FACEBOOK_CLIENT_ID":          "facebookClientId",
			"AUTH_PROVIDER_FACEBOOK_CLIENT_SECRET":      "facebookClientSecret",
			"AUTH_PROVIDER_FACEBOOK_ENABLED":            "true",
			"AUTH_PROVIDER_FACEBOOK_SCOPE":              "email",
			"AUTH_PROVIDER_GITHUB_AUDIENCE":             "audience",
			"AUTH_PROVIDER_GITHUB_CLIENT_ID":            "githubClientId",
			"AUTH_PROVIDER_GITHUB_CLIENT_SECRET":        "githubClientSecret",
			"AUTH_PROVIDER_GITHUB_ENABLED":              "true",
			"AUTH_PROVIDER_GITHUB_SCOPE":                "user:email",
			"AUTH_PROVIDER_GITLAB_AUDIENCE":             "audience",
			"AUTH_PROVIDER_GITLAB_CLIENT_ID":            "gitlabClientId",
			"AUTH_PROVIDER_GITLAB_CLIENT_SECRET":        "gitlabClientSecret",
			"AUTH_PROVIDER_GITLAB_ENABLED":              "true",
			"AUTH_PROVIDER_GITLAB_SCOPE":                "read_user",
			"AUTH_PROVIDER_GOOGLE_AUDIENCE":             "audience",
			"AUTH_PROVIDER_GOOGLE_CLIENT_ID":            "googleClientId",
			"AUTH_PROVIDER_GOOGLE_CLIENT_SECRET":        "googleClientSecret",
			"AUTH_PROVIDER_GOOGLE_ENABLED":              "true",
			"AUTH_PROVIDER_GOOGLE_SCOPE":                "openid,profile,email",
			"AUTH_PROVIDER_LINKEDIN_AUDIENCE":           "audience",
			"AUTH_PROVIDER_LINKEDIN_CLIENT_ID":          "linkedinClientId",
			"AUTH_PROVIDER_LINKEDIN_CLIENT_SECRET":      "linkedinClientSecret",
			"AUTH_PROVIDER_LINKEDIN_ENABLED":            "true",
			"AUTH_PROVIDER_LINKEDIN_SCOPE":              "r_liteprofile,r_emailaddress",
			"AUTH_PROVIDER_SPOTIFY_AUDIENCE":            "audience",
			"AUTH_PROVIDER_SPOTIFY_CLIENT_ID":           "spotifyClientId",
			"AUTH_PROVIDER_SPOTIFY_CLIENT_SECRET":       "spotifyClientSecret",
			"AUTH_PROVIDER_SPOTIFY_ENABLED":             "true",
			"AUTH_PROVIDER_SPOTIFY_SCOPE":               "user-read-email",
			"AUTH_PROVIDER_STRAVA_AUDIENCE":             "audience",
			"AUTH_PROVIDER_STRAVA_CLIENT_ID":            "stravaClientId",
			"AUTH_PROVIDER_STRAVA_CLIENT_SECRET":        "stravaClientSecret",
			"AUTH_PROVIDER_STRAVA_ENABLED":              "true",
			"AUTH_PROVIDER_STRAVA_SCOPE":                "read_all",
			"AUTH_PROVIDER_TWITCH_AUDIENCE":             "audience",
			"AUTH_PROVIDER_TWITCH_CLIENT_ID":            "twitchClientId",
			"AUTH_PROVIDER_TWITCH_CLIENT_SECRET":        "twitchClientSecret",
			"AUTH_PROVIDER_TWITCH_ENABLED":              "true",
			"AUTH_PROVIDER_TWITCH_SCOPE":                "user:email",
			"AUTH_PROVIDER_TWITTER_CONSUMER_KEY":        "twitterConsumerKey",
			"AUTH_PROVIDER_TWITTER_CONSUMER_SECRET":     "twitterConsumerSecret",
			"AUTH_PROVIDER_TWITTER_ENABLED":             "true",
			"AUTH_PROVIDER_WINDOWS_LIVE_AUDIENCE":       "audience",
			"AUTH_PROVIDER_WINDOWS_LIVE_CLIENT_ID":      "windowsliveClientId",
			"AUTH_PROVIDER_WINDOWS_LIVE_CLIENT_SECRET":  "windowsliveClientSecret",
			"AUTH_PROVIDER_WINDOWS_LIVE_ENABLED":        "true",
			"AUTH_PROVIDER_WINDOWS_LIVE_SCOPE":          "wl.emails",
			"AUTH_PROVIDER_WORKOS_CLIENT_ID":            "workosClientId",
			"AUTH_PROVIDER_WORKOS_CLIENT_SECRET":        "workosClientSecret",
			"AUTH_PROVIDER_WORKOS_DEFAULT_CONNECTION":   "workosConnection",
			"AUTH_PROVIDER_WORKOS_DEFAULT_ORGANIZATION": "workosOrganization",
			"AUTH_PROVIDER_WORKOS_ENABLED":              "true",
			"AUTH_RATE_LIMIT_BRUTE_FORCE_BURST":         "3",
			"AUTH_RATE_LIMIT_BRUTE_FORCE_INTERVAL":      "5m",
			"AUTH_RATE_LIMIT_EMAIL_BURST":               "3",
			"AUTH_RATE_LIMIT_EMAIL_INTERVAL":            "5m",
			"AUTH_RATE_LIMIT_EMAIL_IS_GLOBAL":           "true",
			"AUTH_RATE_LIMIT_ENABLE":                    "true",
			"AUTH_RATE_LIMIT_GLOBAL_BURST":              "33",
			"AUTH_RATE_LIMIT_GLOBAL_INTERVAL":           "15m",
			"AUTH_OAUTH2_PROVIDER_ACCESS_TOKEN_TTL":     "900",
			"AUTH_OAUTH2_PROVIDER_CIMD_ENABLED":         "true",
			"AUTH_OAUTH2_PROVIDER_ENABLED":              "true",
			"AUTH_OAUTH2_PROVIDER_LOGIN_URL":            "https://example.com/oauth2/login",
			"AUTH_OAUTH2_PROVIDER_REFRESH_TOKEN_TTL":    "2592000",
			"AUTH_OTP_SMS_ENABLED":                      "true",
			"AUTH_RATE_LIMIT_OAUTH2_SERVER_BURST":       "33",
			"AUTH_RATE_LIMIT_OAUTH2_SERVER_INTERVAL":    "5m",
			"AUTH_RATE_LIMIT_SIGNUPS_BURST":             "3",
			"AUTH_RATE_LIMIT_SIGNUPS_INTERVAL":          "5m",
			"AUTH_RATE_LIMIT_SMS_BURST":                 "3",
			"AUTH_RATE_LIMIT_SMS_INTERVAL":              "5m",
			"AUTH_REFRESH_TOKEN_EXPIRES_IN":             "99",
			"AUTH_REQUIRE_ELEVATED_CLAIM":               "required",
			"AUTH_SERVER_URL":                           "https://dev.auth.local.nhost.run:1336/v1",
			"AUTH_SMS_PASSWORDLESS_ENABLED":             "true",
			"AUTH_SMS_PROVIDER":                         "twilio",
			"AUTH_SMS_TWILIO_ACCOUNT_SID":               "smsAccountSid",
			"AUTH_SMS_TWILIO_AUTH_TOKEN":                "smsAuthToken",
			"AUTH_SMS_TWILIO_MESSAGING_SERVICE_ID":      "smsMessagingServiceId",
			"AUTH_SMTP_AUTH_METHOD":                     "LOGIN",
			"AUTH_SMTP_HOST":                            "mailhog",
			"AUTH_SMTP_PASS":                            "password",
			"AUTH_SMTP_PORT":                            "1025",
			"AUTH_SMTP_SECURE":                          "false",
			"AUTH_SMTP_SENDER":                          "auth@example.com",
			"AUTH_SMTP_USER":                            "user",
			"AUTH_USER_DEFAULT_ALLOWED_ROLES":           "user,admin",
			"AUTH_USER_DEFAULT_ROLE":                    "user",
			"AUTH_WEBAUTHN_ATTESTATION_TIMEOUT":         "60000",
			"AUTH_WEBAUTHN_ENABLED":                     "true",
			"AUTH_WEBAUTHN_RP_ID":                       "webauthnRelyingPartyId",
			"AUTH_WEBAUTHN_RP_NAME":                     "webauthnRelyingPartyName",
			"AUTH_WEBAUTHN_RP_ORIGINS":                  "http://localhost:3000",
			"ENV1":                                      "VALUE1",
			"ENV2":                                      "VALUE2",
			"HASURA_GRAPHQL_ADMIN_SECRET":               "adminSecret",
			"HASURA_GRAPHQL_DATABASE_URL":               "postgres://nhost_hasura@postgres:5432/local",
			"POSTGRES_MIGRATIONS_CONNECTION":            "postgres://nhost_auth_admin@postgres:5432/local",
			"HASURA_GRAPHQL_GRAPHQL_URL":                "http://graphql:8080/v1/graphql",
			"HASURA_GRAPHQL_JWT_SECRET":                 `{"claims_map":{"x-hasura-allowed-roles":{"path":"$.roles"},"x-hasura-default-role":"viewer","x-hasura-org-id":{"default":"public","path":"$.org"},"x-hasura-user-id":{"path":"$.sub"}},"key":"jwtSecretKey","type":"HS256"}`,
		},
		ExtraHosts: []string{
			"host.docker.internal:host-gateway",
		},
		HealthCheck: &HealthCheck{
			Test:        []string{"CMD", "wget", "--spider", "-S", "http://localhost:4000/healthz"},
			Timeout:     "60s",
			Interval:    "5s",
			StartPeriod: "60s",
		},
		Labels: map[string]string{
			"traefik.enable":                                      "true",
			"traefik.http.routers.auth.entrypoints":               "web",
			"traefik.http.routers.auth.rule":                      "(HostRegexp(`^.+\\.auth\\.local\\.nhost\\.run$`) || Host(`local.auth.nhost.run`))",
			"traefik.http.routers.auth.service":                   "auth",
			"traefik.http.routers.auth.tls":                       "true",
			"traefik.http.services.auth.loadbalancer.server.port": "4000",
		},
		Networks: networkAliases("hasura-auth-service"),
		Ports:    nil,
		Restart:  "always",
		Volumes: []Volume{
			{
				Type:     "bind",
				Source:   "/tmp/nhost/emails",
				Target:   "/app/email-templates",
				ReadOnly: new(false),
			},
		},
		WorkingDir: nil,
	}
}

func configWithOIDC() *model.ConfigConfig {
	cfg := getConfig()
	cfg.Auth.Version = new("0.0.0-dev")
	cfg.Auth.Method.Oidc = []*model.ConfigOIDCProvider{
		{
			Slug:         "example-idp",
			Issuer:       "https://id.example.com/tenant",
			DiscoveryUrl: nil,
			ClientId:     "local-app",
			ClientSecret: "example-value",
			Scopes:       nil,
			Audiences:    nil,
			DisableNonce: nil,
		},
	}

	return cfg
}

func expectedAuthWithOIDC() *Service {
	svc := expectedAuth()
	svc.Image = "nhost/auth:0.0.0-dev"
	svc.Environment["AUTH_PROVIDER_OIDC"] = `{"example-idp":{"issuer":"https://id.example.com/tenant","clientId":"local-app","clientSecret":"example-value"}}`

	return svc
}

func TestAuthOIDCImage(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name        string
		version     string
		wantBlocked bool
	}{
		{name: "schema default", wantBlocked: true},
		{name: "explicit release", version: "0.54.1", wantBlocked: true},
		{name: "architecture-specific release", version: "0.54.1-x86_64", wantBlocked: true},
		{name: "published beta", version: "0.52.2-beta1-aarch64", wantBlocked: true},
		{name: "custom build", version: "0.54.1-oidc-backport", wantBlocked: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Start with the real schema default, just like a project without auth.version.
			cfg, err := project.DefaultConfig()
			if err != nil {
				t.Fatal(err)
			}

			cfg.Auth.Method.Oidc = configWithOIDC().Auth.Method.Oidc
			if tc.version != "" {
				cfg.Auth.Version = &tc.version
			}

			image := "nhost/auth:" + *cfg.Auth.Version

			svc, err := auth(cfg, "dev", 443, true, "/tmp/nhost", 0)
			if tc.wantBlocked {
				if !errors.Is(err, errOIDCImageUnsupported) || svc != nil || !strings.Contains(err.Error(), image) ||
					!strings.Contains(err.Error(), "auth.version") {
					t.Fatalf("expected an auth.version error naming %s and no service; got error: %v", image, err)
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if svc.Image != image || svc.Environment["AUTH_PROVIDER_OIDC"] == "" {
				t.Errorf("expected %s with the OIDC registry configured", image)
			}
		})
	}
}

func TestAuth(t *testing.T) {
	t.Parallel()

	const (
		proxyURL      = "https://dev.example.com/v1"
		httpsGuidance = ". Keep TLS enabled and omit --auth-port, or set AUTH_SERVER_URL in global.environment " +
			"to the HTTPS URL of a TLS-terminating proxy. The URL must omit user info, query strings, and fragments, " +
			"and any explicit port must be between 1 and 65535"
	)

	cases := []struct {
		name          string
		cfg           func() *model.ConfigConfig
		useTLS        bool
		exposePort    uint
		serverURL     string
		expected      func() *Service
		errorLocation string
	}{
		{
			name:          "default",
			cfg:           getConfig,
			useTLS:        true,
			exposePort:    0,
			serverURL:     "",
			expected:      expectedAuth,
			errorLocation: "",
		},
		{
			name: "Hasura audience suppresses the Auth default",
			cfg: func() *model.ConfigConfig {
				cfg := getConfig()
				cfg.Hasura.JwtSecrets[0].Audience = new("hasura-api")

				return cfg
			},
			useTLS:     true,
			exposePort: 0,
			serverURL:  "",
			expected: func() *Service {
				svc := expectedAuth()
				delete(svc.Environment, "AUTH_JWT_AUDIENCE")
				svc.Environment["HASURA_GRAPHQL_JWT_SECRET"] =
					`{"audience":"hasura-api",` + svc.Environment["HASURA_GRAPHQL_JWT_SECRET"][1:]

				return svc
			},
			errorLocation: "",
		},
		{
			name: "explicit Auth audience",
			cfg: func() *model.ConfigConfig {
				cfg := getConfig()
				cfg.Hasura.JwtSecrets[0].Audience = new("auth-api")
				cfg.Auth.Audience = new("auth-api")

				return cfg
			},
			useTLS:     true,
			exposePort: 0,
			serverURL:  "",
			expected: func() *Service {
				svc := expectedAuth()
				svc.Environment["AUTH_JWT_AUDIENCE"] = "auth-api"
				svc.Environment["HASURA_GRAPHQL_JWT_SECRET"] =
					`{"audience":"auth-api",` + svc.Environment["HASURA_GRAPHQL_JWT_SECRET"][1:]

				return svc
			},
			errorLocation: "",
		},
		{
			name: "pre-0.22.0",
			cfg: func() *model.ConfigConfig {
				cfg := getConfig()
				cfg.Auth.Version = new("0.21.3")

				return cfg
			},
			useTLS:     true,
			exposePort: 0,
			serverURL:  "",
			expected: func() *Service {
				svc := expectedAuth()
				svc.Image = "nhost/auth:0.21.3"
				svc.Labels["traefik.http.middlewares.replace-auth.replacepathregex.regex"] = "/v1(/|$$)(.*)"
				svc.Labels["traefik.http.middlewares.replace-auth.replacepathregex.replacement"] = "/$$2"
				svc.Labels["traefik.http.routers.auth.middlewares"] = "replace-auth"
				svc.Labels["traefik.http.routers.auth.rule"] = "(HostRegexp(`^.+\\.auth\\.local\\.nhost\\.run$`) || Host(`local.auth.nhost.run`)) && PathPrefix(`/v1`)"
				svc.Environment["HASURA_GRAPHQL_DATABASE_URL"] = "postgres://nhost_auth_admin@postgres:5432/local"

				return svc
			},
			errorLocation: "",
		},
		{
			name:       "custom port",
			cfg:        getConfig,
			useTLS:     true,
			exposePort: 8080,
			serverURL:  "",
			expected: func() *Service {
				svc := expectedAuth()

				svc.Environment["AUTH_SERVER_URL"] = "http://dev.auth.local.nhost.run:8080/v1"
				svc.Ports = []Port{
					{
						Mode:      "ingress",
						Target:    4000,
						Published: "8080",
						Protocol:  "tcp",
					},
				}

				return svc
			},
			errorLocation: "",
		},
		{
			name:          "OIDC with TLS",
			cfg:           configWithOIDC,
			useTLS:        true,
			exposePort:    0,
			serverURL:     "",
			expected:      expectedAuthWithOIDC,
			errorLocation: "",
		},
		{
			name:          "OIDC with TLS disabled",
			cfg:           configWithOIDC,
			useTLS:        false,
			exposePort:    0,
			serverURL:     "",
			expected:      nil,
			errorLocation: ` (got "http://dev.auth.local.nhost.run:1336")`,
		},
		{
			name:          "OIDC with a direct Auth port",
			cfg:           configWithOIDC,
			useTLS:        true,
			exposePort:    8080,
			serverURL:     "",
			expected:      nil,
			errorLocation: ` (got "http://dev.auth.local.nhost.run:8080")`,
		},
		{
			name:       "OIDC with an HTTPS proxy",
			cfg:        configWithOIDC,
			useTLS:     false,
			exposePort: 0,
			serverURL:  proxyURL,
			expected: func() *Service {
				svc := expectedAuthWithOIDC()
				svc.Labels["traefik.http.routers.auth.tls"] = "false"

				return svc
			},
			errorLocation: "",
		},
		{
			name:      "OIDC with an explicit HTTPS proxy port",
			cfg:       configWithOIDC,
			useTLS:    true,
			serverURL: "https://dev.example.com:8443/v1",
			expected:  expectedAuthWithOIDC,
		},
		{
			name:      "OIDC with the highest HTTPS proxy port",
			cfg:       configWithOIDC,
			useTLS:    true,
			serverURL: "https://dev.example.com:65535/v1",
			expected:  expectedAuthWithOIDC,
		},
		{
			name:          "OIDC with an out-of-range HTTPS proxy port",
			cfg:           configWithOIDC,
			useTLS:        true,
			serverURL:     "https://dev.example.com:65536/v1",
			errorLocation: ` (got "https://dev.example.com:65536")`,
		},
		{
			name:          "OIDC with a zero HTTPS proxy port",
			cfg:           configWithOIDC,
			useTLS:        true,
			serverURL:     "https://dev.example.com:0/v1",
			errorLocation: ` (got "https://dev.example.com:0")`,
		},
		{
			name:          "OIDC with an HTTP URL override",
			cfg:           configWithOIDC,
			useTLS:        true,
			exposePort:    0,
			serverURL:     "http://dev.example.com/v1",
			expected:      nil,
			errorLocation: ` (got "http://dev.example.com")`,
		},
		{
			name:          "OIDC with credentials in the Auth URL",
			cfg:           configWithOIDC,
			useTLS:        true,
			exposePort:    0,
			serverURL:     "https://example-user:example-password@dev.example.com:8443/private-path?token=example-token#private-fragment",
			expected:      nil,
			errorLocation: ` (got "https://dev.example.com:8443")`,
		},
		{
			name:          "OIDC with a malformed Auth URL",
			cfg:           configWithOIDC,
			useTLS:        true,
			exposePort:    0,
			serverURL:     "https://dev.example.com/%zz/private-path?token=example-token",
			expected:      nil,
			errorLocation: "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			cfg := tc.cfg()
			if tc.serverURL != "" {
				cfg.Global.Environment = append(
					cfg.Global.Environment,
					&model.ConfigGlobalEnvironmentVariable{
						Name: "AUTH_SERVER_URL", Value: tc.serverURL,
					},
				)
			}

			got, err := auth(cfg, "dev", 1336, tc.useTLS, "/tmp/nhost", tc.exposePort)
			if tc.expected == nil {
				if !errors.Is(err, errOIDCRequiresHTTPS) {
					t.Fatalf("auth() error = %v, want %v", err, errOIDCRequiresHTTPS)
				}

				want := errOIDCRequiresHTTPS.Error() + tc.errorLocation + httpsGuidance
				if err.Error() != want {
					t.Errorf("auth() error = %q, want %q", err, want)
				}

				return
			}

			if err != nil {
				t.Fatalf("auth() error = %v", err)
			}

			want := tc.expected()
			if tc.serverURL != "" {
				want.Environment["AUTH_SERVER_URL"] = tc.serverURL
			}

			if diff := cmp.Diff(want, got); diff != "" {
				t.Error(diff)
			}
		})
	}
}

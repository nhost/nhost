package config_test

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/nhost/be/services/mimir/model"
	"github.com/nhost/nhost/cli/clienv"
	"github.com/nhost/nhost/cli/cmd/config"
	"github.com/nhost/nhost/cli/project/env"
	"github.com/pelletier/go-toml/v2"
	"github.com/stretchr/testify/assert"
)

func expectedConfig() *model.ConfigConfig {
	return &model.ConfigConfig{
		Global: &model.ConfigGlobal{
			Environment: []*model.ConfigGlobalEnvironmentVariable{
				{Name: "ENVIRONMENT", Value: "development"},
				{Name: "FUNCTION_LOG_LEVEL", Value: "debug"},
			},
		},
		Hasura: &model.ConfigHasura{
			Version: new("v2.25.0-ce"),
			JwtSecrets: []*model.ConfigJWTSecret{
				{
					Type:       new("RS256"),
					Key:        new("test-public-key"),
					SigningKey: new("test-private-key"),
					Kid:        new("test-kid"),
				},
			},
			AdminSecret:   "nhost-admin-secret",
			WebhookSecret: "nhost-webhook-secret",
			Settings: &model.ConfigHasuraSettings{
				CorsDomain:                    []string{"*"},
				DevMode:                       new(true),
				EnableAllowList:               new(false),
				EnableConsole:                 new(true),
				EnableRemoteSchemaPermissions: new(bool),
				EnabledAPIs: []string{
					"metadata",
					"graphql",
					"pgdump",
					"config",
				},
				InferFunctionPermissions:              new(true),
				LiveQueriesMultiplexedRefetchInterval: new(uint32(1000)),
				StringifyNumericTypes:                 new(false),
			},
			Logs:   &model.ConfigHasuraLogs{Level: new("warn")},
			Events: &model.ConfigHasuraEvents{HttpPoolSize: new(uint32(100))},
		},
		Functions: &model.ConfigFunctions{Node: &model.ConfigFunctionsNode{Version: new(22)}},
		Auth: &model.ConfigAuth{
			Version: new("0.20.0"),
			Misc: &model.ConfigAuthMisc{
				ConcealErrors: new(false),
			},
			ElevatedPrivileges: &model.ConfigAuthElevatedPrivileges{
				Mode: new("disabled"),
			},
			Redirections: &model.ConfigAuthRedirections{
				ClientUrl:   new("http://localhost:3000"),
				AllowedUrls: []string{},
			},
			SignUp: &model.ConfigAuthSignUp{
				Enabled:           new(true),
				DisableNewUsers:   new(false),
				DisableAutoSignup: new(false),
			},
			User: &model.ConfigAuthUser{
				Roles: &model.ConfigAuthUserRoles{
					Default: new("user"),
					Allowed: []string{"user", "me"},
				},
				Locale: &model.ConfigAuthUserLocale{
					Default: new("en"),
					Allowed: []string{"en"},
				},
				Gravatar: &model.ConfigAuthUserGravatar{
					Enabled: new(true),
					Default: new("blank"),
					Rating:  new("g"),
				},
				Email: &model.ConfigAuthUserEmail{
					Allowed: []string{},
					Blocked: []string{},
				},
				EmailDomains: &model.ConfigAuthUserEmailDomains{
					Allowed: []string{},
					Blocked: []string{},
				},
			},
			Session: &model.ConfigAuthSession{
				AccessToken: &model.ConfigAuthSessionAccessToken{
					ExpiresIn:    new(uint32(900)),
					CustomClaims: []*model.ConfigAuthsessionaccessTokenCustomClaims{},
				},
				RefreshToken: &model.ConfigAuthSessionRefreshToken{
					ExpiresIn: new(uint32(2592000)),
				},
			},
			Method: &model.ConfigAuthMethod{
				Anonymous: &model.ConfigAuthMethodAnonymous{
					Enabled: new(false),
				},
				Otp: &model.ConfigAuthMethodOtp{
					Email: &model.ConfigAuthMethodOtpEmail{
						Enabled: new(false),
					},
					Sms: &model.ConfigAuthMethodOtpSms{
						Enabled: new(false),
					},
				},
				EmailPasswordless: &model.ConfigAuthMethodEmailPasswordless{
					Enabled: new(false),
				},
				EmailPassword: &model.ConfigAuthMethodEmailPassword{
					HibpEnabled:               new(false),
					EmailVerificationRequired: new(true),
					PasswordMinLength:         new(uint8(9)),
				},
				SmsPasswordless: &model.ConfigAuthMethodSmsPasswordless{
					Enabled: new(false),
				},
				Oauth: &model.ConfigAuthMethodOauth{
					Apple: &model.ConfigAuthMethodOauthApple{
						Enabled: new(false),
					},
					Azuread: &model.ConfigAuthMethodOauthAzuread{
						Enabled: new(false),
						Tenant:  new("common"),
					},
					Bitbucket: &model.ConfigStandardOauthProvider{
						Enabled: new(false),
					},
					Discord: &model.ConfigStandardOauthProviderWithScope{
						Enabled: new(false),
					},
					Entraid: &model.ConfigAuthMethodOauthEntraid{
						Enabled: new(false),
						Tenant:  new("common"),
					},
					Facebook: &model.ConfigStandardOauthProviderWithScope{
						Enabled: new(false),
					},
					Github: &model.ConfigStandardOauthProviderWithScope{
						Enabled: new(false),
					},
					Gitlab: &model.ConfigStandardOauthProviderWithScope{
						Enabled: new(false),
					},
					Google: &model.ConfigStandardOauthProviderWithScope{
						Enabled: new(false),
					},
					Linkedin: &model.ConfigStandardOauthProviderWithScope{
						Enabled: new(false),
					},
					Spotify: &model.ConfigStandardOauthProviderWithScope{
						Enabled: new(false),
					},
					Strava: &model.ConfigStandardOauthProviderWithScope{
						Enabled: new(false),
					},
					Twitch: &model.ConfigStandardOauthProviderWithScope{
						Enabled: new(false),
					},
					Twitter: &model.ConfigAuthMethodOauthTwitter{
						Enabled: new(false),
					},
					Windowslive: &model.ConfigStandardOauthProviderWithScope{
						Enabled: new(false),
					},
					Workos: &model.ConfigAuthMethodOauthWorkos{
						Enabled: new(false),
					},
				},
				Webauthn: &model.ConfigAuthMethodWebauthn{
					Enabled:      new(false),
					RelyingParty: nil,
					Attestation: &model.ConfigAuthMethodWebauthnAttestation{
						Timeout: new(uint32(60000)),
					},
				},
			},
			Totp: &model.ConfigAuthTotp{Enabled: new(false)},
			Oauth2Provider: &model.ConfigAuthOauth2Provider{
				Enabled: new(false),
				AccessToken: &model.ConfigAuthOauth2ProviderAccessToken{
					ExpiresIn: new(uint32(900)),
				},
				RefreshToken: &model.ConfigAuthOauth2ProviderRefreshToken{
					ExpiresIn: new(uint32(2592000)),
				},
				ClientIdMetadataDocument: &model.ConfigAuthOauth2ProviderClientIdMetadataDocument{
					Enabled: new(false),
				},
			},
			RateLimit: &model.ConfigAuthRateLimit{
				Emails: &model.ConfigRateLimit{
					Limit:    10,
					Interval: "1h",
				},
				Sms: &model.ConfigRateLimit{
					Limit:    10,
					Interval: "1h",
				},
				BruteForce: &model.ConfigRateLimit{
					Limit:    10,
					Interval: "5m",
				},
				Signups: &model.ConfigRateLimit{
					Limit:    10,
					Interval: "5m",
				},
				Global: &model.ConfigRateLimit{
					Limit:    100,
					Interval: "1m",
				},
				Oauth2Server: &model.ConfigRateLimit{
					Limit:    100,
					Interval: "5m",
				},
			},
		},
		Postgres: &model.ConfigPostgres{
			Version: new("14.6-20230406-2"),
			Resources: &model.ConfigPostgresResources{
				Storage: &model.ConfigPostgresResourcesStorage{
					Capacity: 1,
				},
			},
		},
		Provider: &model.ConfigProvider{},
		Storage:  &model.ConfigStorage{Version: new("0.3.4")},
		Observability: &model.ConfigObservability{
			Grafana: &model.ConfigGrafana{
				AdminPassword: "grafana-admin-password",
				Smtp:          nil,
				Alerting: &model.ConfigGrafanaAlerting{
					Enabled: new(false),
				},
				Contacts: &model.ConfigGrafanaContacts{},
			},
		},
	}
}

func TestValidate(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name         string
		path         string
		expected     func() *model.ConfigConfig
		applyPatches bool
	}{
		{
			name:         "applypatches",
			path:         "success",
			expected:     expectedConfig,
			applyPatches: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ce := clienv.New(
				os.Stdout,
				os.Stderr,
				clienv.NewPathStructure(
					".",
					filepath.Join("testdata", "validate", tc.path),
					filepath.Join("testdata", "validate", tc.path, ".nhost"),
					filepath.Join("testdata", "validate", tc.path, "nhost"),
				),
				"fakeauthurl",
				"fakegraphqlurl",
				"",
				"",
				"fakebranch",
				"",
				"local",
			)

			var secrets model.Secrets
			if err := clienv.UnmarshalFile(ce.Path.Secrets(), &secrets, env.Unmarshal); err != nil {
				t.Fatalf(
					"failed to parse secrets, make sure secret values are between quotes: %s",
					err,
				)
			}

			cfg, err := config.Validate(ce, "local", secrets)
			if err != nil {
				t.Fatal(err)
			}

			if diff := cmp.Diff(tc.expected(), cfg); diff != "" {
				t.Errorf("%s", diff)
			}
		})
	}
}

const (
	engineBlock        = "\n[experimental.engine]\nversion = '1.2.3'\n"
	constellationBlock = "\n[experimental.constellation]\nversion = '0.8.1'\n"
)

func mustSucceed(t *testing.T, err error) {
	t.Helper()

	if err != nil {
		t.Fatal(err)
	}
}

func projectPaths(t *testing.T) *clienv.PathStructure {
	t.Helper()
	dir := t.TempDir()
	paths := clienv.NewPathStructure(
		dir,
		dir,
		filepath.Join(dir, ".nhost"),
		filepath.Join(dir, "nhost"),
	)
	mustSucceed(t, os.MkdirAll(paths.OverlaysFolder(), 0o700))

	return paths
}

func validationProject(t *testing.T, block string) (*clienv.CliEnv, model.Secrets) {
	t.Helper()
	paths := projectPaths(t)
	fixture := filepath.Join("testdata", "validate", "success")
	base, err := os.ReadFile(filepath.Join(fixture, "nhost", "nhost.toml"))
	mustSucceed(t, err)
	mustSucceed(t, os.WriteFile(paths.NhostToml(), append(base, block...), 0o600))

	var secrets model.Secrets
	mustSucceed(
		t,
		clienv.UnmarshalFile(filepath.Join(fixture, ".secrets"), &secrets, env.Unmarshal),
	)

	return clienv.New(io.Discard, io.Discard, paths, "", "", "", "", "main", "", "local"), secrets
}

//nolint:paralleltest // CUE schema compilation writes shared builtin state.
func TestValidateExperimental(t *testing.T) {
	const addEngine = `{"op":"add","path":"/experimental/engine","value":{"version":"1.2.3"}}`

	tag := strings.Repeat("a", 128)
	version := func(v string) string { return "\n[experimental.engine]\nversion = '" + v + "'\n" }

	tests := []struct {
		name, block, overlay, engine, constellation, wantError string
	}{
		{name: "unchanged fixture"},
		{name: "engine", block: engineBlock, engine: "1.2.3"},
		{name: "non semver", block: version("_nightly-1.dev"), engine: "_nightly-1.dev"},
		{name: "128 characters", block: version(tag), engine: tag},
		{
			name:      "missing",
			block:     "\n[experimental.engine]\n",
			wantError: "failed to validate config",
		},
		{name: "empty", block: version(""), wantError: "failed to validate config"},
		{name: "dot", block: version(".dev"), wantError: "failed to validate config"},
		{name: "dash", block: version("-dev"), wantError: "failed to validate config"},
		{name: "space", block: version("a b"), wantError: "failed to validate config"},
		{name: "129 characters", block: version(tag + "a"), wantError: "failed to validate config"},
		{
			name:      "both",
			block:     engineBlock + constellationBlock,
			wantError: "failed to validate config",
		},
		{name: "constellation", block: constellationBlock, constellation: "0.8.1"},
		{
			name:    "switch",
			block:   constellationBlock,
			overlay: `[{"op":"remove","path":"/experimental/constellation"},` + addEngine + `]`,
			engine:  "1.2.3",
		},
		{
			name:      "overlay both",
			block:     constellationBlock,
			overlay:   `[` + addEngine + `]`,
			wantError: "failed to validate config",
		},
		{
			name:      "stale remove",
			block:     constellationBlock,
			overlay:   `[{"op":"remove","path":"/experimental/engine"}]`,
			wantError: "failed to apply json patches",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ce, secrets := validationProject(t, tt.block)
			if tt.overlay != "" {
				mustSucceed(t, os.WriteFile(ce.Path.Overlay("local"), []byte(tt.overlay), 0o600))
			}

			cfg, err := config.Validate(ce, "local", secrets)
			if tt.wantError != "" {
				assert.ErrorContains(t, err, tt.wantError)
				return
			}

			mustSucceed(t, err)
			assert.Equal(t, "nhost-admin-secret", cfg.Hasura.AdminSecret)
			assert.Equal(t, new("https://my.app.com"), cfg.Auth.Redirections.ClientUrl)

			exp := cfg.GetExperimental()
			if tt.constellation == "" {
				assert.Nil(t, exp.GetConstellation())
			} else {
				assert.Equal(t, new(tt.constellation), exp.GetConstellation().GetVersion())
			}

			shown, err := toml.Marshal(cfg)
			mustSucceed(t, err)

			if tt.engine == "" {
				assert.Nil(t, exp.GetEngine())
				assert.NotContains(t, string(shown), "[experimental.engine]")

				return
			}

			assert.Equal(t, new(tt.engine), exp.GetEngine().GetVersion())
			assert.Contains(t, string(shown), "[experimental.engine]\nversion = '"+tt.engine+"'")
		})
	}
}

func assertSameTOML(t *testing.T, text string, contents []byte) {
	t.Helper()

	var want, got map[string]any
	mustSucceed(t, toml.Unmarshal([]byte(text), &want))
	mustSucceed(t, toml.Unmarshal(contents, &got))
	assert.Equal(t, want, got)
}

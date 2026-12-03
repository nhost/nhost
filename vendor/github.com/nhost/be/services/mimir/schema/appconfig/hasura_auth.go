package appconfig

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/nhost/be/services/mimir/model"
)

var errNullOIDCProvider = errors.New("auth.method.oidc entries must be objects")

const (
	secretHasuraAuthGraphqlDatabaseURL    = "databaseUrl"
	secretHasuraAuthDatabaseMigrationsURL = "databaseMigrationsUrl"
	secretHasuraAuthHasuraAdminSecret     = "adminSecret"
	secretHasuraAuthJWTSecret             = "jwtSecret"
	secretHasuraAuthSMTPPassword          = "smtpPassword"
	secretHasuraAuthEncryptionKey         = "encryptionKey"
	authProviderOIDCEnv                   = "AUTH_PROVIDER_OIDC"
	authOIDCAllowPrivateIPsEnv            = "AUTH_PROVIDER_OIDC_ALLOW_PRIVATE_IPS"
)

type oauthsettings interface {
	GetEnabled() *bool
	GetClientId() *string
	GetClientSecret() *string
	GetAudience() *string
	GetScope() []string
}

func usesPubKey(typ, signingKey *string) bool {
	return strings.HasPrefix(*typ, "RS") && signingKey != nil && *signingKey != ""
}

func IsJWTSecretCompatibleWithHasuraAuth(
	typ *string,
	key *string,
	signingKey *string,
) bool {
	if typ != nil && *typ != "" && key != nil && *key != "" {
		return strings.HasPrefix(*typ, "HS") || usesPubKey(typ, signingKey)
	}

	return false
}

func getOauthSettings(c oauthsettings, provider string) []EnvVar {
	if !unptr(c.GetEnabled()) {
		return []EnvVar{}
	}

	env := []EnvVar{
		{
			Name:       fmt.Sprintf("AUTH_PROVIDER_%s_ENABLED", provider),
			Value:      Stringify(unptr(c.GetEnabled())),
			IsSecret:   false,
			SecretName: "",
		},
		{
			Name:       fmt.Sprintf("AUTH_PROVIDER_%s_CLIENT_ID", provider),
			Value:      unptr(c.GetClientId()),
			IsSecret:   false,
			SecretName: "",
		},
		{
			Name:       fmt.Sprintf("AUTH_PROVIDER_%s_CLIENT_SECRET", provider),
			SecretName: "",
			Value:      unptr(c.GetClientSecret()),
			IsSecret:   false,
		},
	}

	if c.GetAudience() != nil {
		env = append(env, EnvVar{
			Name:       fmt.Sprintf("AUTH_PROVIDER_%s_AUDIENCE", provider),
			Value:      unptr(c.GetAudience()),
			IsSecret:   false,
			SecretName: "",
		})
	}

	if c.GetScope() != nil {
		env = append(env, EnvVar{
			Name:       fmt.Sprintf("AUTH_PROVIDER_%s_SCOPE", provider),
			Value:      Stringify(c.GetScope()),
			IsSecret:   false,
			SecretName: "",
		})
	}

	return env
}

type oidcProviderEnv struct {
	Issuer       string   `json:"issuer"`
	DiscoveryURL *string  `json:"discoveryUrl,omitempty"`
	ClientID     string   `json:"clientId"`
	ClientSecret string   `json:"clientSecret"`
	Scopes       []string `json:"scopes,omitempty"`
	Audiences    []string `json:"audiences,omitempty"`
	DisableNonce bool     `json:"disableNonce,omitempty"`
}

func oidcProvidersEnv(providers []*model.ConfigOIDCProvider) (EnvVar, error) {
	registry := make(map[string]oidcProviderEnv, len(providers))
	for _, provider := range providers {
		if provider == nil {
			return EnvVar{}, errNullOIDCProvider
		}

		registry[provider.Slug] = oidcProviderEnv{
			Issuer:       provider.Issuer,
			DiscoveryURL: provider.DiscoveryUrl,
			ClientID:     provider.ClientId,
			ClientSecret: provider.ClientSecret,
			Scopes:       provider.Scopes,
			Audiences:    provider.Audiences,
			DisableNonce: unptr(provider.DisableNonce),
		}
	}

	//nolint:gosec // G117: Auth receives the registry as a secret.
	value, err := json.Marshal(registry)
	if err != nil {
		return EnvVar{}, fmt.Errorf("could not marshal OIDC providers: %w", err)
	}

	return EnvVar{
		Name:       authProviderOIDCEnv,
		Value:      string(value),
		IsSecret:   true,
		SecretName: "oidcProviders",
	}, nil
}

func appendAuthGlobalEnv(
	env []EnvVar,
	variables []*model.ConfigGlobalEnvironmentVariable,
) []EnvVar {
	for _, variable := range variables {
		// Older saved configs can still contain these reserved variables.
		if strings.EqualFold(variable.Name, authProviderOIDCEnv) ||
			strings.EqualFold(variable.Name, authOIDCAllowPrivateIPsEnv) {
			continue
		}

		env = append(env, EnvVar{
			Name:       variable.Name,
			Value:      variable.Value,
			IsSecret:   false,
			SecretName: "",
		})
	}

	return env
}

// jwtAudience returns the audience Auth issues and validates. A configured
// auth.audience wins. Otherwise defaultJWTAudience applies, unless a Hasura JWT
// secret sets its own audience; Hasura's value is never copied to Auth. Any
// present Hasura audience counts, even an empty one, because Hasura passes it
// through to its verifier.
func jwtAudience(config *model.ConfigConfig, defaultJWTAudience string) string {
	if audience := unptr(config.GetAuth().GetAudience()); audience != "" {
		return audience
	}

	for _, secret := range config.GetHasura().GetJwtSecrets() {
		if secret.GetAudience() != nil {
			return ""
		}
	}

	return defaultJWTAudience
}

// HasuraAuthEnv returns the environment of the Auth service. defaultJWTAudience
// is the AUTH_JWT_AUDIENCE used when auth.audience is unset and no Hasura JWT
// secret sets an audience; pass "" for no default.
func HasuraAuthEnv( //nolint:funlen,cyclop,maintidx
	config *model.ConfigConfig,
	hasuraGraphqlURL,
	authServerURL,
	databaseURL string,
	databaseMigrationURL string,
	smtpSettings *model.ConfigSmtp,
	isCustomSMTP bool,
	autoScalerEnabled bool,
	appID string,
	encryptionKey string,
	defaultJWTAudience string,
) ([]EnvVar, error) {
	customClaims := make(
		map[string]string,
		len(config.GetAuth().Session.AccessToken.CustomClaims),
	)

	customClaimsDefaults := make(
		map[string]string,
		len(config.GetAuth().Session.AccessToken.CustomClaims),
	)

	for _, c := range config.GetAuth().Session.AccessToken.CustomClaims {
		customClaims[c.Key] = c.Value

		if c.Default != nil {
			customClaimsDefaults[c.Key] = *c.Default
		}
	}

	authJwtCustomClaims, err := json.Marshal(customClaims)
	if err != nil {
		return nil, fmt.Errorf("problem marshalling auth jwt custom claims: %w", err)
	}

	authJwtCustomClaimsDefaults, err := json.Marshal(customClaimsDefaults)
	if err != nil {
		return nil, fmt.Errorf("problem marshalling auth jwt custom claims defaults: %w", err)
	}

	jwtSecret, err := marshalJWT(config.GetHasura().GetJwtSecrets()[0], true)
	if err != nil {
		return nil, fmt.Errorf("could not marshal JWT secret: %w", err)
	}

	replicas := 1
	if !autoScalerEnabled && config.GetAuth().GetResources().GetReplicas() != nil {
		replicas = int(*config.GetAuth().GetResources().GetReplicas())
	}

	dbURL := databaseURL

	version := *config.GetAuth().GetVersion()
	if version != "0.0.0-dev" && CompareVersions(version, "0.30.999999") <= 0 {
		dbURL = databaseMigrationURL
	}

	env := []EnvVar{
		{
			Name:       "HASURA_GRAPHQL_DATABASE_URL",
			SecretName: secretHasuraAuthGraphqlDatabaseURL,
			Value:      dbURL,
			IsSecret:   true,
		},
		{
			Name:       "POSTGRES_MIGRATIONS_CONNECTION",
			SecretName: secretHasuraAuthDatabaseMigrationsURL,
			Value:      databaseMigrationURL,
			IsSecret:   true,
		},
		{
			Name:       "HASURA_GRAPHQL_ADMIN_SECRET",
			SecretName: secretHasuraAuthHasuraAdminSecret,
			Value:      config.GetHasura().GetAdminSecret(),
			IsSecret:   true,
		},
		{
			Name:       "HASURA_GRAPHQL_JWT_SECRET",
			SecretName: secretHasuraAuthJWTSecret,
			Value:      string(jwtSecret),
			IsSecret:   true,
		},
		{
			Name:       "HASURA_GRAPHQL_GRAPHQL_URL",
			Value:      hasuraGraphqlURL,
			IsSecret:   false,
			SecretName: "",
		},
		{
			Name:       "AUTH_ENCRYPTION_KEY",
			SecretName: secretHasuraAuthEncryptionKey,
			Value:      encryptionKey,
			IsSecret:   true,
		},
		{
			Name: "AUTH_ACCESS_TOKEN_EXPIRES_IN",
			Value: Stringify(
				unptr(
					config.GetAuth().
						GetSession().
						GetAccessToken().
						GetExpiresIn(),
				),
			),
			IsSecret:   false,
			SecretName: "",
		},
		{
			Name: "AUTH_REFRESH_TOKEN_EXPIRES_IN",
			Value: Stringify(
				unptr(
					config.
						GetAuth().
						GetSession().
						GetRefreshToken().
						GetExpiresIn(),
				),
			),
			IsSecret:   false,
			SecretName: "",
		},
		{
			Name:       "AUTH_SERVER_URL",
			Value:      authServerURL,
			IsSecret:   false,
			SecretName: "",
		},
		{
			Name: "AUTH_CLIENT_URL",
			Value: unptr(
				config.GetAuth().GetRedirections().GetClientUrl(),
			),
			IsSecret:   false,
			SecretName: "",
		},
		{
			Name:       "AUTH_PORT",
			Value:      "4000",
			IsSecret:   false,
			SecretName: "",
		},
		{
			Name:       "AUTH_HOST",
			Value:      "0.0.0.0",
			IsSecret:   false,
			SecretName: "",
		},
		{
			Name:       "AUTH_API_PREFIX",
			Value:      "/v1",
			IsSecret:   false,
			SecretName: "",
		},
		{
			Name: "AUTH_ANONYMOUS_USERS_ENABLED",
			Value: Stringify(
				unptr(
					config.
						GetAuth().
						GetMethod().
						GetAnonymous().
						GetEnabled(),
				),
			),
			IsSecret:   false,
			SecretName: "",
		},
		{
			Name:       "AUTH_USER_DEFAULT_ROLE",
			Value:      *config.GetAuth().GetUser().GetRoles().GetDefault(),
			IsSecret:   false,
			SecretName: "",
		},
		{
			Name: "AUTH_PASSWORD_HIBP_ENABLED",
			Value: Stringify(
				*config.GetAuth().GetMethod().GetEmailPassword().GetHibpEnabled(),
			),
			IsSecret:   false,
			SecretName: "",
		},
		{
			Name: "AUTH_PASSWORD_MIN_LENGTH",
			Value: Stringify(
				*config.GetAuth().GetMethod().GetEmailPassword().GetPasswordMinLength(),
			),
			IsSecret:   false,
			SecretName: "",
		},
		{
			Name: "AUTH_USER_DEFAULT_ALLOWED_ROLES",
			Value: Stringify(
				config.GetAuth().GetUser().GetRoles().GetAllowed(),
			),
			IsSecret:   false,
			SecretName: "",
		},
		{
			Name:       "AUTH_MFA_ENABLED",
			Value:      Stringify(*config.GetAuth().GetTotp().GetEnabled()),
			IsSecret:   false,
			SecretName: "",
		},
		{
			Name:       "AUTH_MFA_TOTP_ISSUER",
			Value:      unptr(config.GetAuth().GetTotp().GetIssuer()),
			IsSecret:   false,
			SecretName: "",
		},
		{
			Name: "AUTH_LOCALE_DEFAULT",
			Value: unptr(
				config.GetAuth().GetUser().GetLocale().GetDefault(),
			),
			IsSecret:   false,
			SecretName: "",
		},
		{
			Name: "AUTH_LOCALE_ALLOWED_LOCALES",
			Value: Stringify(
				config.GetAuth().GetUser().GetLocale().GetAllowed(),
			),
			IsSecret:   false,
			SecretName: "",
		},
		{
			Name: "AUTH_ACCESS_CONTROL_ALLOWED_REDIRECT_URLS",
			Value: Stringify(
				config.GetAuth().GetRedirections().GetAllowedUrls(),
			),
			IsSecret:   false,
			SecretName: "",
		},
		{
			Name: "AUTH_ACCESS_CONTROL_ALLOWED_EMAILS",
			Value: Stringify(
				config.GetAuth().GetUser().GetEmail().GetAllowed(),
			),
			IsSecret:   false,
			SecretName: "",
		},
		{
			Name: "AUTH_ACCESS_CONTROL_ALLOWED_EMAIL_DOMAINS",
			Value: Stringify(
				config.GetAuth().GetUser().GetEmailDomains().GetAllowed(),
			),
			IsSecret:   false,
			SecretName: "",
		},
		{
			Name: "AUTH_ACCESS_CONTROL_BLOCKED_EMAILS",
			Value: Stringify(
				config.GetAuth().GetUser().GetEmail().GetBlocked(),
			),
			IsSecret:   false,
			SecretName: "",
		},
		{
			Name: "AUTH_ACCESS_CONTROL_BLOCKED_EMAIL_DOMAINS",
			Value: Stringify(
				config.GetAuth().GetUser().GetEmailDomains().GetBlocked(),
			),
			IsSecret:   false,
			SecretName: "",
		},
		{
			Name:       "AUTH_JWT_CUSTOM_CLAIMS",
			Value:      string(authJwtCustomClaims),
			IsSecret:   false,
			SecretName: "",
		},
		{
			Name:       "AUTH_JWT_CUSTOM_CLAIMS_DEFAULTS",
			Value:      string(authJwtCustomClaimsDefaults),
			IsSecret:   false,
			SecretName: "",
		},
		{
			Name: "AUTH_EMAIL_PASSWORDLESS_ENABLED",
			Value: Stringify(
				*config.GetAuth().GetMethod().GetEmailPasswordless().GetEnabled(),
			),
			IsSecret:   false,
			SecretName: "",
		},
		{
			Name: "AUTH_EMAIL_SIGNIN_EMAIL_VERIFIED_REQUIRED",
			Value: Stringify(
				*config.GetAuth().GetMethod().GetEmailPassword().GetEmailVerificationRequired(),
			),
			IsSecret:   false,
			SecretName: "",
		},
		{
			Name:       "AUTH_DISABLE_SIGNUP",
			Value:      Stringify(!unptr(config.GetAuth().GetSignUp().GetEnabled())),
			IsSecret:   false,
			SecretName: "",
		},
		{
			Name: "AUTH_DISABLE_NEW_USERS",
			Value: Stringify(
				!unptr(config.GetAuth().GetSignUp().GetEnabled()) ||
					unptr(config.GetAuth().GetSignUp().GetDisableNewUsers()),
			),
			IsSecret:   false,
			SecretName: "",
		},
		{
			Name: "AUTH_DISABLE_AUTO_SIGNUP",
			Value: Stringify(
				!unptr(config.GetAuth().GetSignUp().GetEnabled()) ||
					unptr(config.GetAuth().GetSignUp().GetDisableAutoSignup()),
			),
			IsSecret:   false,
			SecretName: "",
		},
		{
			Name: "AUTH_REQUIRE_ELEVATED_CLAIM",
			Value: Stringify(
				unptr(config.GetAuth().GetElevatedPrivileges().GetMode()),
			),
			IsSecret:   false,
			SecretName: "",
		},
		{
			Name:       "AUTH_CONCEAL_ERRORS",
			Value:      Stringify(unptr(config.GetAuth().GetMisc().GetConcealErrors())),
			IsSecret:   false,
			SecretName: "",
		},
		{
			Name:       "AUTH_TURNSTILE_SECRET",
			Value:      config.GetAuth().GetSignUp().GetTurnstile().GetSecretKey(),
			SecretName: "",
			IsSecret:   false,
		},
		{
			Name: "AUTH_OTP_EMAIL_ENABLED",
			Value: Stringify(
				unptr(config.GetAuth().GetMethod().GetOtp().GetEmail().GetEnabled()),
			),
			SecretName: "",
			IsSecret:   false,
		},
	}

	if audience := jwtAudience(config, defaultJWTAudience); audience != "" {
		env = append(env, EnvVar{
			Name:       "AUTH_JWT_AUDIENCE",
			Value:      audience,
			IsSecret:   false,
			SecretName: "",
		})
	}

	env = append(env, []EnvVar{
		{
			Name: "AUTH_GRAVATAR_ENABLED",
			Value: Stringify(
				unptr(
					config.GetAuth().GetUser().GetGravatar().GetEnabled(),
				),
			),
			IsSecret:   false,
			SecretName: "",
		},
	}...)
	if unptr(config.GetAuth().GetUser().GetGravatar().GetEnabled()) {
		env = append(env, []EnvVar{
			{
				Name: "AUTH_GRAVATAR_DEFAULT",
				Value: Stringify(
					unptr(
						config.
							GetAuth().
							GetUser().
							GetGravatar().
							GetDefault(),
					),
				),
				IsSecret:   false,
				SecretName: "",
			},
			{
				Name: "AUTH_GRAVATAR_RATING",
				Value: Stringify(
					unptr(
						config.
							GetAuth().
							GetUser().
							GetGravatar().
							GetRating(),
					),
				),
				IsSecret:   false,
				SecretName: "",
			},
		}...)
	}

	if unptr(
		config.GetAuth().GetMethod().GetWebauthn().GetEnabled(),
	) {
		env = append(env, []EnvVar{
			{
				Name: "AUTH_WEBAUTHN_ENABLED",
				Value: Stringify(
					unptr(
						config.
							GetAuth().
							GetMethod().
							GetWebauthn().
							GetEnabled(),
					),
				),
				IsSecret:   false,
				SecretName: "",
			},
			{
				Name: "AUTH_WEBAUTHN_RP_ID",
				Value: unptr(
					config.
						GetAuth().
						GetMethod().
						GetWebauthn().
						GetRelyingParty().
						GetId(),
				),
				IsSecret:   false,
				SecretName: "",
			},
			{
				Name: "AUTH_WEBAUTHN_RP_NAME",
				Value: unptr(
					config.
						GetAuth().
						GetMethod().
						GetWebauthn().
						GetRelyingParty().
						GetName(),
				),
				IsSecret:   false,
				SecretName: "",
			},
			{
				Name: "AUTH_WEBAUTHN_RP_ORIGINS",
				Value: Stringify(
					config.
						GetAuth().
						GetMethod().
						GetWebauthn().
						GetRelyingParty().
						GetOrigins(),
				),
				IsSecret:   false,
				SecretName: "",
			},
			{
				Name: "AUTH_WEBAUTHN_ATTESTATION_TIMEOUT",
				Value: Stringify(
					unptr(
						config.
							GetAuth().
							GetMethod().
							GetWebauthn().
							GetAttestation().
							GetTimeout(),
					),
				),
				IsSecret:   false,
				SecretName: "",
			},
		}...)
	}

	// smsPasswordless is the deprecated name of otp.sms, either one enables SMS OTP
	otpSmsEnabled := unptr(config.GetAuth().GetMethod().GetOtp().GetSms().GetEnabled()) ||
		unptr(config.GetAuth().GetMethod().GetSmsPasswordless().GetEnabled())
	if otpSmsEnabled {
		env = append(env, []EnvVar{
			{
				Name:       "AUTH_OTP_SMS_ENABLED",
				Value:      Stringify(otpSmsEnabled),
				IsSecret:   false,
				SecretName: "",
			},
			{
				// understood by auth versions predating AUTH_OTP_SMS_ENABLED
				Name:       "AUTH_SMS_PASSWORDLESS_ENABLED",
				Value:      Stringify(otpSmsEnabled),
				IsSecret:   false,
				SecretName: "",
			},
			{
				Name: "AUTH_SMS_PROVIDER",
				Value: unptr(
					config.GetProvider().GetSms().GetProvider(),
				),
				IsSecret:   false,
				SecretName: "",
			},
			{
				Name:       "AUTH_SMS_TWILIO_ACCOUNT_SID",
				Value:      config.GetProvider().GetSms().GetAccountSid(),
				IsSecret:   false,
				SecretName: "",
			},
			{
				Name:       "AUTH_SMS_TWILIO_AUTH_TOKEN",
				Value:      config.GetProvider().GetSms().GetAuthToken(),
				IsSecret:   false,
				SecretName: "",
			},
			{
				Name: "AUTH_SMS_TWILIO_MESSAGING_SERVICE_ID",
				Value: config.
					GetProvider().
					GetSms().
					GetMessagingServiceId(),
				IsSecret:   false,
				SecretName: "",
			},
		}...)
	}

	if providers := config.GetAuth().GetMethod().GetOidc(); len(providers) > 0 {
		oidcEnv, err := oidcProvidersEnv(providers)
		if err != nil {
			return nil, err
		}

		env = append(env, oidcEnv)
	}

	env = append(
		env, getOauthSettings(
			config.GetAuth().GetMethod().GetOauth().GetGithub(),
			"GITHUB",
		)...,
	)

	env = append(
		env, getOauthSettings(
			config.GetAuth().GetMethod().GetOauth().GetGoogle(),
			"GOOGLE",
		)...,
	)

	env = append(
		env, getOauthSettings(
			config.GetAuth().GetMethod().GetOauth().GetFacebook(),
			"FACEBOOK",
		)...,
	)

	env = append(
		env, getOauthSettings(
			config.GetAuth().GetMethod().GetOauth().GetSpotify(),
			"SPOTIFY",
		)...,
	)

	env = append(
		env, getOauthSettings(
			config.GetAuth().GetMethod().GetOauth().GetLinkedin(),
			"LINKEDIN",
		)...,
	)

	env = append(
		env, getOauthSettings(
			config.GetAuth().GetMethod().GetOauth().GetDiscord(),
			"DISCORD",
		)...,
	)

	env = append(
		env, getOauthSettings(
			config.GetAuth().GetMethod().GetOauth().GetTwitch(),
			"TWITCH",
		)...,
	)

	env = append(
		env, getOauthSettings(
			config.GetAuth().GetMethod().GetOauth().GetWindowslive(),
			"WINDOWS_LIVE",
		)...,
	)

	if unptr(
		config.GetAuth().GetMethod().GetOauth().GetWorkos().GetEnabled(),
	) {
		env = append(env, []EnvVar{
			{
				Name: "AUTH_PROVIDER_WORKOS_ENABLED",
				Value: Stringify(
					unptr(
						config.
							GetAuth().
							GetMethod().
							GetOauth().
							GetWorkos().
							GetEnabled(),
					),
				),
				IsSecret:   false,
				SecretName: "",
			},
			{
				Name: "AUTH_PROVIDER_WORKOS_CLIENT_ID",
				Value: unptr(
					config.
						GetAuth().
						GetMethod().
						GetOauth().
						GetWorkos().
						GetClientId(),
				),
				IsSecret:   false,
				SecretName: "",
			},
			{
				Name:       "AUTH_PROVIDER_WORKOS_CLIENT_SECRET",
				SecretName: "",
				Value: unptr(
					config.GetAuth().GetMethod().GetOauth().GetWorkos().GetClientSecret(),
				),
				IsSecret: false,
			},
			{
				Name: "AUTH_PROVIDER_WORKOS_DEFAULT_ORGANIZATION",
				Value: unptr(
					config.
						GetAuth().
						GetMethod().
						GetOauth().
						GetWorkos().
						GetOrganization(),
				),
				IsSecret:   false,
				SecretName: "",
			},
			{
				Name: "AUTH_PROVIDER_WORKOS_DEFAULT_CONNECTION",
				Value: unptr(
					config.
						GetAuth().
						GetMethod().
						GetOauth().
						GetWorkos().
						GetConnection(),
				),
				IsSecret:   false,
				SecretName: "",
			},
		}...)
	}

	if unptr(
		config.GetAuth().GetMethod().GetOauth().GetTwitter().GetEnabled(),
	) {
		env = append(env, []EnvVar{
			// TWITTER
			{
				Name: "AUTH_PROVIDER_TWITTER_ENABLED",
				Value: Stringify(
					unptr(
						config.
							GetAuth().
							GetMethod().
							GetOauth().
							GetTwitter().
							GetEnabled(),
					),
				),
				IsSecret:   false,
				SecretName: "",
			},
			{
				Name: "AUTH_PROVIDER_TWITTER_CONSUMER_KEY",
				Value: unptr(
					config.
						GetAuth().
						GetMethod().
						GetOauth().
						GetTwitter().
						GetConsumerKey(),
				),
				IsSecret:   false,
				SecretName: "",
			},
			{
				Name:       "AUTH_PROVIDER_TWITTER_CONSUMER_SECRET",
				SecretName: "",
				Value: unptr(
					config.GetAuth().GetMethod().GetOauth().GetTwitter().GetConsumerSecret(),
				),
				IsSecret: false,
			},
		}...)
	}

	if unptr(
		config.GetAuth().GetMethod().GetOauth().GetApple().GetEnabled(),
	) {
		env = append(env, []EnvVar{
			{
				Name: "AUTH_PROVIDER_APPLE_ENABLED",
				Value: Stringify(
					unptr(
						config.
							GetAuth().
							GetMethod().
							GetOauth().
							GetApple().
							GetEnabled(),
					),
				),
				IsSecret:   false,
				SecretName: "",
			},
			{
				Name: "AUTH_PROVIDER_APPLE_CLIENT_ID",
				Value: unptr(
					config.
						GetAuth().
						GetMethod().
						GetOauth().
						GetApple().
						GetClientId(),
				),
				IsSecret:   false,
				SecretName: "",
			},
			{
				Name: "AUTH_PROVIDER_APPLE_TEAM_ID",
				Value: unptr(
					config.
						GetAuth().
						GetMethod().
						GetOauth().
						GetApple().
						GetTeamId(),
				),
				IsSecret:   false,
				SecretName: "",
			},
			{
				Name:       "AUTH_PROVIDER_APPLE_KEY_ID",
				SecretName: "",
				Value:      unptr(config.GetAuth().GetMethod().GetOauth().GetApple().GetKeyId()),
				IsSecret:   false,
			},
			{
				Name:       "AUTH_PROVIDER_APPLE_PRIVATE_KEY",
				SecretName: "",
				Value: unptr(
					config.GetAuth().GetMethod().GetOauth().GetApple().GetPrivateKey(),
				),
				IsSecret: false,
			},
			{
				Name: "AUTH_PROVIDER_APPLE_AUDIENCE",
				Value: unptr(
					config.GetAuth().GetMethod().GetOauth().GetApple().GetAudience(),
				),
				IsSecret:   false,
				SecretName: "",
			},
		}...)

		if config.GetAuth().GetMethod().GetOauth().GetApple().GetScope() != nil {
			env = append(env, EnvVar{
				Name: "AUTH_PROVIDER_APPLE_SCOPE",
				Value: Stringify(
					config.GetAuth().GetMethod().GetOauth().GetApple().GetScope(),
				),
				IsSecret:   false,
				SecretName: "",
			})
		}
	}

	if unptr( //nolint:dupl
		config.GetAuth().GetMethod().GetOauth().GetAzuread().GetEnabled(),
	) {
		env = append(env, []EnvVar{
			{
				Name: "AUTH_PROVIDER_AZUREAD_ENABLED",
				Value: Stringify(
					unptr(
						config.
							GetAuth().
							GetMethod().
							GetOauth().
							GetAzuread().
							GetEnabled(),
					),
				),
				IsSecret:   false,
				SecretName: "",
			},
			{
				Name: "AUTH_PROVIDER_AZUREAD_CLIENT_ID",
				Value: unptr(
					config.
						GetAuth().
						GetMethod().
						GetOauth().
						GetAzuread().
						GetClientId(),
				),
				IsSecret:   false,
				SecretName: "",
			},
			{
				Name:       "AUTH_PROVIDER_AZUREAD_CLIENT_SECRET",
				SecretName: "",
				Value: unptr(
					config.GetAuth().GetMethod().GetOauth().GetAzuread().GetClientSecret(),
				),
				IsSecret: false,
			},
			{
				Name: "AUTH_PROVIDER_AZUREAD_TENANT",
				Value: unptr(
					config.
						GetAuth().
						GetMethod().
						GetOauth().
						GetAzuread().
						GetTenant(),
				),
				IsSecret:   false,
				SecretName: "",
			},
		}...)
	}

	if unptr( //nolint:dupl
		config.GetAuth().GetMethod().GetOauth().GetEntraid().GetEnabled(),
	) {
		env = append(env, []EnvVar{
			{
				Name: "AUTH_PROVIDER_ENTRAID_ENABLED",
				Value: Stringify(
					unptr(
						config.
							GetAuth().
							GetMethod().
							GetOauth().
							GetEntraid().
							GetEnabled(),
					),
				),
				IsSecret:   false,
				SecretName: "",
			},
			{
				Name: "AUTH_PROVIDER_ENTRAID_CLIENT_ID",
				Value: unptr(
					config.
						GetAuth().
						GetMethod().
						GetOauth().
						GetEntraid().
						GetClientId(),
				),
				IsSecret:   false,
				SecretName: "",
			},
			{
				Name:       "AUTH_PROVIDER_ENTRAID_CLIENT_SECRET",
				SecretName: "",
				Value: unptr(
					config.GetAuth().GetMethod().GetOauth().GetEntraid().GetClientSecret(),
				),
				IsSecret: false,
			},
			{
				Name: "AUTH_PROVIDER_ENTRAID_TENANT",
				Value: unptr(
					config.
						GetAuth().
						GetMethod().
						GetOauth().
						GetEntraid().
						GetTenant(),
				),
				IsSecret:   false,
				SecretName: "",
			},
		}...)
	}

	env = append(
		env, getOauthSettings(
			config.GetAuth().GetMethod().GetOauth().GetGitlab(),
			"GITLAB",
		)...,
	)

	env = append(
		env, getOauthSettings(
			config.GetAuth().GetMethod().GetOauth().GetStrava(),
			"STRAVA",
		)...,
	)

	if unptr(
		config.GetAuth().GetMethod().GetOauth().GetBitbucket().GetEnabled(),
	) {
		env = append(env, []EnvVar{
			{
				Name: "AUTH_PROVIDER_BITBUCKET_ENABLED",
				Value: Stringify(
					unptr(
						config.
							GetAuth().
							GetMethod().
							GetOauth().
							GetBitbucket().
							GetEnabled(),
					),
				),
				IsSecret:   false,
				SecretName: "",
			},
			{
				Name: "AUTH_PROVIDER_BITBUCKET_CLIENT_ID",
				Value: unptr(
					config.
						GetAuth().
						GetMethod().
						GetOauth().
						GetBitbucket().
						GetClientId(),
				),
				IsSecret:   false,
				SecretName: "",
			},
			{
				Name:       "AUTH_PROVIDER_BITBUCKET_CLIENT_SECRET",
				SecretName: "",
				Value: unptr(
					config.GetAuth().GetMethod().GetOauth().GetBitbucket().GetClientSecret(),
				),
				IsSecret: false,
			},
		}...)
	}

	if unptr(config.GetAuth().GetOauth2Provider().GetEnabled()) {
		env = append(env, []EnvVar{
			{
				Name:       "AUTH_OAUTH2_PROVIDER_ENABLED",
				Value:      Stringify(unptr(config.GetAuth().GetOauth2Provider().GetEnabled())),
				IsSecret:   false,
				SecretName: "",
			},
			{
				Name:       "AUTH_OAUTH2_PROVIDER_LOGIN_URL",
				Value:      unptr(config.GetAuth().GetOauth2Provider().GetLoginURL()),
				IsSecret:   false,
				SecretName: "",
			},
			{
				Name: "AUTH_OAUTH2_PROVIDER_ACCESS_TOKEN_TTL",
				Value: Stringify(
					unptr(config.GetAuth().GetOauth2Provider().GetAccessToken().GetExpiresIn()),
				),
				IsSecret:   false,
				SecretName: "",
			},
			{
				Name: "AUTH_OAUTH2_PROVIDER_REFRESH_TOKEN_TTL",
				Value: Stringify(
					unptr(config.GetAuth().GetOauth2Provider().GetRefreshToken().GetExpiresIn()),
				),
				IsSecret:   false,
				SecretName: "",
			},
			{
				Name: "AUTH_OAUTH2_PROVIDER_CIMD_ENABLED",
				Value: Stringify(
					unptr(
						config.GetAuth().
							GetOauth2Provider().
							GetClientIdMetadataDocument().
							GetEnabled(),
					),
				),
				IsSecret:   false,
				SecretName: "",
			},
		}...)
	}

	env = append(env, []EnvVar{
		{
			Name:       "AUTH_SMTP_HOST",
			Value:      unptr(smtpSettings.GetHost()),
			IsSecret:   false,
			SecretName: "",
		},
		{
			Name: "AUTH_SMTP_SECURE",
			Value: Stringify(
				unptr(smtpSettings.GetSecure()),
			),
			IsSecret:   false,
			SecretName: "",
		},
		{
			Name: "AUTH_SMTP_PORT",
			Value: Stringify(
				unptr(smtpSettings.GetPort()),
			),
			IsSecret:   false,
			SecretName: "",
		},
		{
			Name:       "AUTH_SMTP_USER",
			Value:      unptr(smtpSettings.GetUser()),
			IsSecret:   false,
			SecretName: "",
		},
		{
			Name:       "AUTH_SMTP_SENDER",
			Value:      unptr(smtpSettings.GetSender()),
			IsSecret:   false,
			SecretName: "",
		},
		{
			Name:       "AUTH_SMTP_AUTH_METHOD",
			Value:      unptr(smtpSettings.GetMethod()),
			IsSecret:   false,
			SecretName: "",
		},
		{
			Name:       "AUTH_SMTP_PASS",
			SecretName: secretHasuraAuthSMTPPassword,
			Value:      unptr(smtpSettings.GetPassword()),
			IsSecret:   true,
		},
		{
			Name:       "AUTH_RATE_LIMIT_ENABLE",
			Value:      "true",
			IsSecret:   false,
			SecretName: "",
		},
		{
			Name: "AUTH_RATE_LIMIT_GLOBAL_BURST",
			Value: Stringify(
				config.GetAuth().GetRateLimit().GetGlobal().GetLimit() /
					uint32(replicas),
			),
			IsSecret:   false,
			SecretName: "",
		},
		{
			Name:       "AUTH_RATE_LIMIT_GLOBAL_INTERVAL",
			Value:      config.GetAuth().GetRateLimit().GetGlobal().GetInterval(),
			IsSecret:   false,
			SecretName: "",
		},
		{
			Name:       "AUTH_RATE_LIMIT_EMAIL_IS_GLOBAL",
			Value:      Stringify(!isCustomSMTP),
			IsSecret:   false,
			SecretName: "",
		},
		{
			Name: "AUTH_RATE_LIMIT_EMAIL_BURST",
			Value: Stringify(
				config.GetAuth().GetRateLimit().GetEmails().GetLimit() /
					uint32(replicas),
			),
			IsSecret:   false,
			SecretName: "",
		},
		{
			Name:       "AUTH_RATE_LIMIT_EMAIL_INTERVAL",
			Value:      config.GetAuth().GetRateLimit().GetEmails().GetInterval(),
			IsSecret:   false,
			SecretName: "",
		},
		{
			Name: "AUTH_RATE_LIMIT_SMS_BURST",
			Value: Stringify(
				config.GetAuth().GetRateLimit().GetSms().GetLimit() /
					uint32(replicas),
			),
			IsSecret:   false,
			SecretName: "",
		},
		{
			Name:       "AUTH_RATE_LIMIT_SMS_INTERVAL",
			Value:      config.GetAuth().GetRateLimit().GetSms().GetInterval(),
			IsSecret:   false,
			SecretName: "",
		},
		{
			Name: "AUTH_RATE_LIMIT_BRUTE_FORCE_BURST",
			Value: Stringify(
				config.GetAuth().GetRateLimit().GetBruteForce().GetLimit() /
					uint32(replicas),
			),
			IsSecret:   false,
			SecretName: "",
		},
		{
			Name:       "AUTH_RATE_LIMIT_BRUTE_FORCE_INTERVAL",
			Value:      config.GetAuth().GetRateLimit().GetBruteForce().GetInterval(),
			IsSecret:   false,
			SecretName: "",
		},
		{
			Name: "AUTH_RATE_LIMIT_SIGNUPS_BURST",
			Value: Stringify(
				config.GetAuth().GetRateLimit().GetSignups().GetLimit() /
					uint32(replicas),
			),
			IsSecret:   false,
			SecretName: "",
		},
		{
			Name:       "AUTH_RATE_LIMIT_SIGNUPS_INTERVAL",
			Value:      config.GetAuth().GetRateLimit().GetSignups().GetInterval(),
			IsSecret:   false,
			SecretName: "",
		},
		{
			Name: "AUTH_RATE_LIMIT_OAUTH2_SERVER_BURST",
			Value: Stringify(
				config.GetAuth().GetRateLimit().GetOauth2Server().GetLimit() /
					uint32(replicas),
			),
			IsSecret:   false,
			SecretName: "",
		},
		{
			Name:       "AUTH_RATE_LIMIT_OAUTH2_SERVER_INTERVAL",
			Value:      config.GetAuth().GetRateLimit().GetOauth2Server().GetInterval(),
			IsSecret:   false,
			SecretName: "",
		},
	}...)

	if autoScalerEnabled {
		env = append(env,
			EnvVar{
				Name:       "AUTH_RATE_LIMIT_MEMCACHE_PREFIX",
				Value:      appID + "/hasura-auth/",
				SecretName: "",
				IsSecret:   false,
			},
			EnvVar{
				Name:       "AUTH_RATE_LIMIT_MEMCACHE_SERVER",
				Value:      "memcached.ingress-nginx.svc.cluster.local:11211",
				SecretName: "",
				IsSecret:   false,
			})
	}

	return appendAuthGlobalEnv(env, config.GetGlobal().GetEnvironment()), nil
}

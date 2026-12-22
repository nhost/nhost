package cmd

import (
	"context"
	"fmt"

	"github.com/nhost/nhost/internal/lib/clienv"
	"github.com/nhost/nhost/services/auth/go/server"
	"github.com/urfave/cli/v3"
)

// ConfigFromEnv loads Auth's service settings and reports which variables supplied them.
// The engine supplies the Hasura URL and admin secret.
func ConfigFromEnv(ctx context.Context) (server.Config, []string, error) {
	command := CommandServe()

	for _, flag := range command.Flags {
		f, ok := flag.(*cli.StringFlag)
		if !ok {
			continue
		}

		switch f.Name {
		case flagPostgresConnection:
			f.Sources = cli.EnvVars("AUTH_DATABASE_URL")
		case flagPostgresMigrationsConnection:
			f.Sources = cli.EnvVars("AUTH_MIGRATIONS_DATABASE_URL")
		case flagHasuraGraphqlJWTSecret:
			f.Sources = cli.EnvVars("AUTH_JWT_SECRET")
		default:
			continue
		}

		f.Value = ""
		f.Required = true
	}

	cfg, names, err := clienv.Config(ctx, command, func(cmd *cli.Command) (server.Config, error) {
		return configFromCommand(cmd), nil
	}, flagPort, flagDebug, flagLogFormatTEXT, flagGraphqlURL, flagHasuraAdminSecret)
	if err != nil {
		return cfg, nil, fmt.Errorf("loading Auth config: %w", err)
	}

	return cfg, names, nil
}

// configFromCommand snapshots service settings after CLI and environment resolution.
//
//nolint:funlen,maintidx // Keep the flag-to-field mapping in one exhaustive literal.
func configFromCommand(cmd *cli.Command) server.Config {
	return server.Config{
		Version:       cmd.Root().Version,
		BasePath:      "",
		APIPrefix:     cmd.String(flagAPIPrefix),
		EncryptionKey: cmd.String(flagEncryptionKey),
		Postgres: server.PostgresConfig{
			URL:           cmd.String(flagPostgresConnection),
			MigrationsURL: cmd.String(flagPostgresMigrationsConnection),
		},
		Hasura: server.HasuraConfig{
			GraphQLURL:  cmd.String(flagGraphqlURL),
			AdminSecret: cmd.String(flagHasuraAdminSecret),
			JWTSecret:   cmd.String(flagHasuraGraphqlJWTSecret),
		},
		ServerURL:         cmd.String(flagServerURL),
		ClientURL:         cmd.String(flagClientURL),
		AllowRedirectURLs: cmd.StringSlice(flagAllowRedirectURLs),
		Users: server.UsersConfig{
			ConcealErrors:            cmd.Bool(flagConcealErrors),
			DisableSignup:            cmd.Bool(flagDisableSignup),
			DisableNewUsers:          cmd.Bool(flagDisableNewUsers),
			DefaultAllowedRoles:      cmd.StringSlice(flagDefaultAllowedRoles),
			DefaultRole:              cmd.String(flagDefaultRole),
			DefaultLocale:            cmd.String(flagDefaultLocale),
			AllowedLocales:           cmd.StringSlice(flagAllowedLocales),
			GravatarEnabled:          cmd.Bool(flagGravatarEnabled),
			GravatarDefault:          cmd.String(flagGravatarDefault),
			GravatarRating:           cmd.String(flagGravatarRating),
			PasswordMinLength:        cmd.Int(flagPasswordMinLength),
			PasswordHIBPEnabled:      cmd.Bool(flagPasswordHIBPEnabled),
			RequireEmailVerification: cmd.Bool(flagEmailSigninEmailVerifiedRequired),
			EmailPasswordlessEnabled: cmd.Bool(flagEmailPasswordlessEnabled),
			AllowedEmailDomains:      cmd.StringSlice(flagAllowedEmailDomains),
			BlockedEmailDomains:      cmd.StringSlice(flagBlockedEmailDomains),
			AllowedEmails:            cmd.StringSlice(flagAllowedEmails),
			BlockedEmails:            cmd.StringSlice(flagBlockedEmails),
			AnonymousUsersEnabled:    cmd.Bool(flagAnonymousUsersEnabled),
		},
		JWT: server.JWTConfig{
			AccessTokenExpiresIn:  cmd.Int(flagAccessTokensExpiresIn),
			RefreshTokenExpiresIn: cmd.Int(flagRefreshTokenExpiresIn),
			Audience:              cmd.String(flagJWTAudience),
			CustomClaims:          cmd.String(flagCustomClaims),
			CustomClaimsDefaults:  cmd.String(flagCustomClaimsDefaults),
			RequireElevatedClaim:  cmd.String(flagRequireElevatedClaim),
		},
		SMTP: server.SMTPConfig{
			Host:          cmd.String(flagSMTPHost),
			Port:          cmd.Uint(flagSMTPPort),
			Secure:        cmd.Bool(flagSMTPSecure),
			User:          cmd.String(flagSMTPUser),
			Password:      cmd.String(flagSMTPPassword),
			Sender:        cmd.String(flagSMTPSender),
			APIHeader:     cmd.String(flagSMTPAPIHedaer),
			AuthMethod:    cmd.String(flagSMTPAuthMethod),
			TemplatesPath: cmd.String(flagEmailTemplatesPath),
		},
		SMS: server.SMSConfig{
			Provider:     cmd.String(flagSMSProvider),
			DevOutputDir: cmd.String(flagSMSDevOutputDir),
			Twilio: server.TwilioConfig{
				AccountSID:         cmd.String(flagSMSTwilioAccountSid),
				AuthToken:          cmd.String(flagSMSTwilioAuthToken),
				MessagingServiceID: cmd.String(flagSMSTwilioMessagingServiceID),
			},
			Modica: server.ModicaConfig{
				Username: cmd.String(flagSMSModicaUsername),
				Password: cmd.String(flagSMSModicaPassword),
			},
			Generic: server.GenericSMSConfig{
				URL:          cmd.String(flagSMSGenericURL),
				ContentType:  cmd.String(flagSMSGenericContentType),
				Headers:      cmd.String(flagSMSGenericHeaders),
				BodyTemplate: cmd.String(flagSMSGenericBodyTemplate),
				Timeout:      cmd.Duration(flagSMSGenericTimeout),
			},
		},
		OTP: server.OTPConfig{
			EmailEnabled: cmd.Bool(flagOTPEmailEnabled),
			SMSEnabled:   cmd.Bool(flagOTPSmsEnabled),
		},
		WebAuthn: server.WebAuthnConfig{
			Enabled:   cmd.Bool(flagWebauthnEnabled),
			RPID:      cmd.String(flagWebauthnRPID),
			RPName:    cmd.String(flagWebauhtnRPName),
			RPOrigins: cmd.StringSlice(flagWebauthnRPOrigins),
			// --webauthn-attestation-timeout has never taken effect: it was
			// read as a duration from an integer flag, which always gave zero,
			// so standalone Auth has used the library defaults (5 minutes, or 2
			// with user verification discouraged). This refactor keeps that
			// behaviour; making the flag effective is a separate change.
			AttestationTimeout: 0,
		},
		TOTP: server.TOTPConfig{
			Enabled: cmd.Bool(flagTOTPEnabled),
			Issuer:  cmd.String(flagTOTPIssuer),
		},
		IDToken: server.IDTokenConfig{
			AppleAudience:  cmd.StringSlice(flagAppleAudience),
			GoogleAudience: cmd.StringSlice(flagGoogleAudience),
		},
		OAuth: server.OAuthConfig{
			DisableAutoSignup: cmd.Bool(flagDisableAutoSignup),
			Google: server.OAuthProvider{
				Enabled:      cmd.Bool(flagGoogleEnabled),
				ClientID:     cmd.String(flagGoogleClientID),
				ClientSecret: cmd.String(flagGoogleClientSecret),
				Scope:        cmd.StringSlice(flagGoogleScope),
			},
			GitHub: server.GitHubConfig{
				OAuthProvider: server.OAuthProvider{
					Enabled:      cmd.Bool(flagGithubEnabled),
					ClientID:     cmd.String(flagGithubClientID),
					ClientSecret: cmd.String(flagGithubClientSecret),
					Scope:        cmd.StringSlice(flagGithubScope),
				},
				AuthorizationURL: cmd.String(flagGithubAuthorizationURL),
				TokenURL:         cmd.String(flagGithubTokenURL),
				UserProfileURL:   cmd.String(flagGithubUserProfileURL),
			},
			Apple: server.AppleConfig{
				Enabled:    cmd.Bool(flagAppleEnabled),
				ClientID:   cmd.String(flagAppleClientID),
				Scope:      cmd.StringSlice(flagAppleScope),
				TeamID:     cmd.String(flagAppleTeamID),
				KeyID:      cmd.String(flagAppleKeyID),
				PrivateKey: cmd.String(flagApplePrivateKey),
			},
			LinkedIn: server.OAuthProvider{
				Enabled:      cmd.Bool(flagLinkedInEnabled),
				ClientID:     cmd.String(flagLinkedInClientID),
				ClientSecret: cmd.String(flagLinkedInClientSecret),
				Scope:        cmd.StringSlice(flagLinkedInScope),
			},
			Discord: server.OAuthProvider{
				Enabled:      cmd.Bool(flagDiscordEnabled),
				ClientID:     cmd.String(flagDiscordClientID),
				ClientSecret: cmd.String(flagDiscordClientSecret),
				Scope:        cmd.StringSlice(flagDiscordScope),
			},
			Spotify: server.OAuthProvider{
				Enabled:      cmd.Bool(flagSpotifyEnabled),
				ClientID:     cmd.String(flagSpotifyClientID),
				ClientSecret: cmd.String(flagSpotifyClientSecret),
				Scope:        cmd.StringSlice(flagSpotifyScope),
			},
			Twitch: server.OAuthProvider{
				Enabled:      cmd.Bool(flagTwitchEnabled),
				ClientID:     cmd.String(flagTwitchClientID),
				ClientSecret: cmd.String(flagTwitchClientSecret),
				Scope:        cmd.StringSlice(flagTwitchScope),
			},
			GitLab: server.OAuthProvider{
				Enabled:      cmd.Bool(flagGitlabEnabled),
				ClientID:     cmd.String(flagGitlabClientID),
				ClientSecret: cmd.String(flagGitlabClientSecret),
				Scope:        cmd.StringSlice(flagGitlabScope),
			},
			Bitbucket: server.OAuthProvider{
				Enabled:      cmd.Bool(flagBitbucketEnabled),
				ClientID:     cmd.String(flagBitbucketClientID),
				ClientSecret: cmd.String(flagBitbucketClientSecret),
				Scope:        cmd.StringSlice(flagBitbucketScope),
			},
			WorkOS: server.WorkOSConfig{
				Enabled:             cmd.Bool(flagWorkosEnabled),
				ClientID:            cmd.String(flagWorkosClientID),
				ClientSecret:        cmd.String(flagWorkosClientSecret),
				DefaultOrganization: cmd.String(flagWorkosDefaultOrganization),
				DefaultConnection:   cmd.String(flagWorkosDefaultConnection),
				DefaultDomain:       cmd.String(flagWorkosDefaultDomain),
			},
			AzureAD: server.AzureADConfig{
				OAuthProvider: server.OAuthProvider{
					Enabled:      cmd.Bool(flagAzureadEnabled),
					ClientID:     cmd.String(flagAzureadClientID),
					ClientSecret: cmd.String(flagAzureadClientSecret),
					Scope:        cmd.StringSlice(flagAzureadScope),
				},
				Tenant: cmd.String(flagAzureadTenant),
			},
			EntraID: server.EntraIDConfig{
				OAuthProvider: server.OAuthProvider{
					Enabled:      cmd.Bool(flagEntraIDEnabled),
					ClientID:     cmd.String(flagEntraIDClientID),
					ClientSecret: cmd.String(flagEntraIDClientSecret),
					Scope:        cmd.StringSlice(flagEntraIDScope),
				},
				Tenant: cmd.String(flagEntraIDTenant),
			},
			Facebook: server.OAuthProvider{
				Enabled:      cmd.Bool(flagFacebookEnabled),
				ClientID:     cmd.String(flagFacebookClientID),
				ClientSecret: cmd.String(flagFacebookClientSecret),
				Scope:        cmd.StringSlice(flagFacebookScope),
			},
			WindowsLive: server.OAuthProvider{
				Enabled:      cmd.Bool(flagWindowsliveEnabled),
				ClientID:     cmd.String(flagWindowsliveClientID),
				ClientSecret: cmd.String(flagWindowsliveClientSecret),
				Scope:        cmd.StringSlice(flagWindowsliveScope),
			},
			Strava: server.OAuthProvider{
				Enabled:      cmd.Bool(flagStravaEnabled),
				ClientID:     cmd.String(flagStravaClientID),
				ClientSecret: cmd.String(flagStravaClientSecret),
				Scope:        cmd.StringSlice(flagStravaScope),
			},
			Twitter: server.TwitterConfig{
				Enabled:        cmd.Bool(flagTwitterEnabled),
				ConsumerKey:    cmd.String(flagTwitterConsumerKey),
				ConsumerSecret: cmd.String(flagTwitterConsumerSecret),
			},
		},
		OAuth2Provider: server.OAuth2ProviderConfig{
			Enabled:                    cmd.Bool(flagOAuth2ProviderEnabled),
			LoginURL:                   cmd.String(flagOAuth2ProviderLoginURL),
			AccessTokenTTL:             cmd.Int(flagOAuth2ProviderAccessTokenTTL),
			RefreshTokenTTL:            cmd.Int(flagOAuth2ProviderRefreshTokenTTL),
			CIMDEnabled:                cmd.Bool(flagOAuth2ProviderCIMDEnabled),
			CIMDAllowInsecureTransport: cmd.Bool(flagOAuth2ProviderCIMDAllowInsecureTransport),
		},
		RateLimit: server.RateLimitConfig{
			Enabled:        cmd.Bool(flagRateLimitEnable),
			EmailIsGlobal:  cmd.Bool(flagRateLimitEmailIsGlobal),
			MemcacheServer: cmd.String(flagRateLimitMemcacheServer),
			MemcachePrefix: cmd.String(flagRateLimitMemcachePrefix),
			Global: server.RateLimitBucket{
				Burst:    cmd.Int(flagRateLimitGlobalBurst),
				Interval: cmd.Duration(flagRateLimitGlobalInterval),
			},
			Email: server.RateLimitBucket{
				Burst:    cmd.Int(flagRateLimitEmailBurst),
				Interval: cmd.Duration(flagRateLimitEmailInterval),
			},
			SMS: server.RateLimitBucket{
				Burst:    cmd.Int(flagRateLimitSMSBurst),
				Interval: cmd.Duration(flagRateLimitSMSInterval),
			},
			BruteForce: server.RateLimitBucket{
				Burst:    cmd.Int(flagRateLimitBruteForceBurst),
				Interval: cmd.Duration(flagRateLimitBruteForceInterval),
			},
			Signups: server.RateLimitBucket{
				Burst:    cmd.Int(flagRateLimitSignupsBurst),
				Interval: cmd.Duration(flagRateLimitSignupsInterval),
			},
			OAuth2Server: server.RateLimitBucket{
				Burst:    cmd.Int(flagRateLimitOAuth2ServerBurst),
				Interval: cmd.Duration(flagRateLimitOAuth2ServerInterval),
			},
		},
		TurnstileSecret: cmd.String(flagTurnstileSecret),
		EnableChangeEnv: cmd.Bool(flagEnableChangeEnv),
	}
}

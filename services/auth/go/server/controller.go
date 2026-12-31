package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/nhost/nhost/services/auth/go/controller"
	crypto "github.com/nhost/nhost/services/auth/go/cryto"
	"github.com/nhost/nhost/services/auth/go/hibp"
	"github.com/nhost/nhost/services/auth/go/oidc"
	"github.com/nhost/nhost/services/auth/go/sql"
)

func getDependencies( //nolint:ireturn
	refreshCtx context.Context, cfg *Config, db *sql.Queries, logger *slog.Logger,
	deps buildDependencies,
) (
	controller.Emailer,
	controller.SMSer,
	*controller.JWTGetter,
	*oidc.IDTokenValidatorProviders,
	error,
) {
	emailer, templates, err := getEmailer(cfg, logger)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("problem creating emailer: %w", err)
	}

	sms, err := getSMS(cfg, templates, db, logger)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("problem creating SMS client: %w", err)
	}

	jwtGetter, err := getJWTGetter(cfg, db)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("problem creating jwt getter: %w", err)
	}

	idTokenValidator, err := deps.idTokens(
		refreshCtx,
		cfg.IDToken.AppleAudience,
		cfg.IDToken.GoogleAudience,
	)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("error creating id token validator: %w", err)
	}

	return emailer, sms, jwtGetter, idTokenValidator, nil
}

func validateOauth2ProviderConfig(cfg *Config, jwtGetter *controller.JWTGetter) error {
	if cfg.OAuth2Provider.Enabled {
		if !jwtGetter.IsRSA() {
			return errors.New( //nolint:err113
				"OAuth2 provider requires HASURA_GRAPHQL_JWT_SECRET to be configured " +
					"with an RSA algorithm (RS256, RS384, or RS512)",
			)
		}

		if cfg.OAuth2Provider.LoginURL == "" && cfg.ClientURL == "" {
			return errors.New( //nolint:err113
				"OAuth2 provider requires AUTH_OAUTH2_PROVIDER_LOGIN_URL or AUTH_CLIENT_URL to be set",
			)
		}

		if cfg.OAuth2Provider.AccessTokenTTL <= 0 {
			return errors.New( //nolint:err113
				"OAuth2 provider access token TTL must be a positive number of seconds",
			)
		}

		if cfg.OAuth2Provider.RefreshTokenTTL <= 0 {
			return errors.New( //nolint:err113
				"OAuth2 provider refresh token TTL must be a positive number of seconds",
			)
		}
	}

	return nil
}

func getController(
	ctx, refreshCtx context.Context,
	cfg *Config,
	db *sql.Queries,
	encrypter *crypto.Encrypter,
	logger *slog.Logger,
	deps buildDependencies,
) (*controller.Controller, *controller.JWTGetter, error) {
	config, err := getConfig(cfg)
	if err != nil {
		return nil, nil, fmt.Errorf("problem creating config: %w", err)
	}

	emailer, smsClient, jwtGetter, idTokenValidator, err := getDependencies(
		refreshCtx,
		cfg,
		db,
		logger,
		deps,
	)
	if err != nil {
		return nil, nil, err
	}

	oauthProviders, err := getOauth2Providers(ctx, refreshCtx, cfg, logger, deps)
	if err != nil {
		return nil, nil, fmt.Errorf("problem creating oauth providers: %w", err)
	}

	if err := validateOauth2ProviderConfig(cfg, jwtGetter); err != nil {
		return nil, nil, err
	}

	ctrl, err := controller.New(
		db,
		config,
		jwtGetter,
		emailer,
		smsClient,
		hibp.NewClient(),
		oauthProviders,
		idTokenValidator,
		controller.NewTotp(cfg.TOTP.Issuer, time.Now),
		encrypter,
		cfg.Version,
	)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to create controller: %w", err)
	}

	return ctrl, jwtGetter, nil
}

package controller

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	oapimw "github.com/nhost/nhost/internal/lib/oapi/middleware"
	"github.com/nhost/nhost/services/auth/go/api"
	"github.com/nhost/nhost/services/auth/go/middleware/ratelimit"
	"github.com/nhost/nhost/services/auth/go/oidc"
	"github.com/nhost/nhost/services/auth/go/sql"
	"github.com/oapi-codegen/runtime/types"
)

func (ctrl *Controller) SignUpIdToken( //nolint:ireturn,revive
	ctx context.Context, req api.SignUpIdTokenRequestObject,
) (api.SignUpIdTokenResponseObject, error) {
	logger := oapimw.LoggerFromContext(ctx)

	if ctrl.config.DisableSignup {
		logger.WarnContext(ctx, "signup is disabled")
		return ctrl.sendError(ErrSignupDisabled), nil
	}

	profile, apiError := ctrl.wf.GetOIDCProfileFromIDToken(
		ctx,
		req.Body.Provider,
		req.Body.IdToken,
		req.Body.Nonce,
		logger,
	)
	if apiError != nil {
		return ctrl.respondWithError(apiError), nil
	}

	if !ctrl.wf.ValidateEmail(profile.Email) {
		logger.ErrorContext(ctx, "invalid email")
		return ctrl.respondWithError(ErrInvalidEmailPassword), nil
	}

	// Check if user already exists
	provider := builtinIdentity(string(req.Body.Provider))

	_, userFound, _, apiError := ctrl.lookupProviderUser(
		ctx, profile.Email, provider, profile.ProviderUserID, logger,
	)
	if apiError != nil {
		return ctrl.respondWithError(apiError), nil
	}

	if userFound {
		logger.WarnContext(ctx, "user already exists")
		return ctrl.respondWithError(ErrUserAlreadyExists), nil
	}

	// Call providerFlowSignUp directly since we've already verified user doesn't exist
	session, apiErr := ctrl.providerFlowSignUp(
		ctx, provider, profile, req.Body.Options, logger,
	)
	if apiErr != nil {
		return ctrl.respondWithError(apiErr), nil
	}

	return api.SignUpIdToken200JSONResponse{
		Session: session,
	}, nil
}

// providerSignUpFlow is used by explicit signup endpoints to check if user exists
// and return an error if they do, otherwise proceed with signup.
func (ctrl *Controller) providerSignUpFlow(
	ctx context.Context,
	profile oidc.Profile,
	provider providerIdentity,
	options *api.SignUpOptions,
	logger *slog.Logger,
) (*api.Session, *APIError) {
	_, userFound, _, apiError := ctrl.lookupProviderUser(
		ctx, profile.Email, provider, profile.ProviderUserID, logger,
	)
	if apiError != nil {
		return nil, apiError
	}

	if userFound {
		logger.WarnContext(ctx, "user already exists")
		return nil, ErrUserAlreadyExists
	}

	return ctrl.providerFlowSignUp(ctx, provider, profile, options, logger)
}

func (ctrl *Controller) providerFlowSignUpValidateOptions(
	ctx context.Context,
	options *api.SignUpOptions,
	profile oidc.Profile,
	provider providerIdentity,
	logger *slog.Logger,
) (*api.SignUpOptions, *APIError) {
	if ctrl.config.DisableSignup {
		logger.WarnContext(ctx, "signup disabled")
		return nil, ErrSignupDisabled
	}

	if profile.Email != "" {
		if err := ctrl.wf.ValidateSignupEmail(ctx, types.Email(profile.Email), logger); err != nil {
			return nil, err
		}
	}

	if options == nil {
		options = &api.SignUpOptions{} //nolint:exhaustruct
	}

	if options.DisplayName == nil && profile.Name != "" {
		options.DisplayName = &profile.Name
	}

	defaultName := profile.ProviderUserID
	if provider.issuer.Valid {
		// Never use the persisted identity hash or an email as a public display name.
		defaultName = "User"
	}

	options, err := ctrl.wf.ValidateSignUpOptions(ctx, options, defaultName, logger)
	if err != nil {
		return nil, err
	}

	return options, nil
}

func (ctrl *Controller) providerFlowSignUp(
	ctx context.Context,
	provider providerIdentity,
	profile oidc.Profile,
	options *api.SignUpOptions,
	logger *slog.Logger,
) (*api.Session, *APIError) {
	logger.InfoContext(ctx, "user doesn't exist, signing up")

	options, apiError := ctrl.providerFlowSignUpValidateOptions(
		ctx,
		options,
		profile,
		provider,
		logger,
	)
	if apiError != nil {
		return nil, apiError
	}

	session, apiErr := ctrl.wf.SignupUserWithFn(
		ctx,
		profile.Email,
		options,
		profile.Email != "" && !profile.EmailVerified.IsVerified(),
		ctrl.providerFlowSignupWithSession(ctx, profile, provider, options),
		ctrl.providerFlowSignupWithoutSession(ctx, profile, provider, options),
		"",
		logger,
	)
	if apiErr != nil {
		return nil, apiErr
	}

	if session != nil {
		session.User.AvatarUrl = profile.Picture
		session.User.EmailVerified = profile.EmailVerified.IsVerified()
	}

	return session, nil
}

func (ctrl *Controller) providerFlowSignupWithSession(
	ctx context.Context,
	profile oidc.Profile,
	provider providerIdentity,
	options *api.SignUpOptions,
) databaseWithSessionFn {
	return func(
		refreshTokenHash pgtype.Text,
		refreshTokenExpiresAt pgtype.Timestamptz,
		refreshTokenMetadata []byte,
		metadata []byte,
		gravatarURL string,
	) (uuid.UUID, uuid.UUID, error) {
		avatarURL := gravatarURL
		if profile.Picture != "" {
			avatarURL = profile.Picture
		}

		var email pgtype.Text
		if profile.Email != "" {
			email = sql.Text(profile.Email)
		}

		resp, err := ctrl.wf.db.InsertUserWithUserProviderAndRefreshToken(
			ctx, sql.InsertUserWithUserProviderAndRefreshTokenParams{
				ID:                    uuid.New(),
				Disabled:              ctrl.config.DisableNewUsers,
				DisplayName:           deptr(options.DisplayName),
				AvatarUrl:             avatarURL,
				Email:                 email,
				Ticket:                pgtype.Text{}, //nolint:exhaustruct
				TicketExpiresAt:       sql.TimestampTz(time.Now()),
				EmailVerified:         profile.EmailVerified.IsVerified(),
				Locale:                deptr(options.Locale),
				DefaultRole:           deptr(options.DefaultRole),
				Metadata:              metadata,
				Roles:                 deptr(options.AllowedRoles),
				RefreshTokenHash:      refreshTokenHash,
				RefreshTokenExpiresAt: refreshTokenExpiresAt,
				RefreshTokenMetadata:  refreshTokenMetadata,
				ProviderID:            provider.id,
				ProviderUserID:        profile.ProviderUserID,
				Issuer:                provider.issuer,
			},
		)
		if err != nil {
			return uuid.Nil, uuid.Nil,
				fmt.Errorf("error inserting user with refresh token: %w", err)
		}

		return resp.ID, resp.RefreshTokenID, nil
	}
}

func (ctrl *Controller) providerFlowSignupWithoutSession(
	ctx context.Context,
	profile oidc.Profile,
	provider providerIdentity,
	options *api.SignUpOptions,
) databaseWithoutSessionFn {
	return func(
		ticket pgtype.Text,
		ticketExpiresAt pgtype.Timestamptz,
		metadata []byte,
		gravatarURL string,
	) error {
		avatarURL := gravatarURL
		if profile.Picture != "" {
			avatarURL = profile.Picture
		}

		var email pgtype.Text
		if profile.Email != "" {
			email = sql.Text(profile.Email)
		}

		params := sql.InsertUserWithUserProviderParams{
			ID:              uuid.New(),
			Disabled:        ctrl.config.DisableNewUsers,
			DisplayName:     deptr(options.DisplayName),
			AvatarUrl:       avatarURL,
			Email:           email,
			Ticket:          ticket,
			TicketExpiresAt: ticketExpiresAt,
			EmailVerified:   profile.EmailVerified.IsVerified(),
			Locale:          deptr(options.Locale),
			DefaultRole:     deptr(options.DefaultRole),
			Metadata:        metadata,
			Roles:           deptr(options.AllowedRoles),
			ProviderID:      provider.id,
			ProviderUserID:  profile.ProviderUserID,
			Issuer:          provider.issuer,
		}

		var err error

		if check := ratelimit.VerificationEmailCheck(ctx); check != nil &&
			ticket.Valid && !ctrl.config.DisableNewUsers {
			_, err = ctrl.wf.db.InsertUserWithUserProviderChecked(ctx, params, func() error {
				if !check() {
					return ErrRateLimitExceeded
				}

				return nil
			})
		} else {
			_, err = ctrl.wf.db.InsertUserWithUserProvider(ctx, params)
		}

		if err != nil {
			return fmt.Errorf("error inserting user: %w", err)
		}

		return nil
	}
}

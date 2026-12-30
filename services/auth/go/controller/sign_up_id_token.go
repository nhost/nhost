package controller

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	oapimw "github.com/nhost/nhost/internal/lib/oapi/middleware"
	"github.com/nhost/nhost/services/auth/go/api"
	"github.com/nhost/nhost/services/auth/go/oidc"
	"github.com/nhost/nhost/services/auth/go/providers"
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

	identity := providerIdentity{
		providerID:    string(req.Body.Provider),
		profile:       profile,
		resolveDomain: nil,
	}

	session, apiErr := ctrl.providerSignUpFlow(ctx, identity, req.Body.Options, logger)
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
	identity providerIdentity,
	options *api.SignUpOptions,
	logger *slog.Logger,
) (*api.Session, *APIError) {
	_, userFound, _, apiError := ctrl.postSigninIdtokenCheckUserExists(
		ctx, identity, logger,
	)
	if apiError != nil {
		return nil, apiError
	}

	if userFound {
		logger.WarnContext(ctx, "user already exists")
		return nil, ErrUserAlreadyExists
	}

	return ctrl.providerFlowSignUp(ctx, identity, options, logger)
}

// Domain trust is a creation decision, not a change to the provider's mailbox attestation.
type providerSignup struct {
	userID        uuid.UUID
	providerID    string
	profile       oidc.Profile
	options       *api.SignUpOptions
	domainTrusted bool
}

func (s *providerSignup) emailVerified() bool {
	return s.profile.EmailVerified.IsVerified() || s.domainTrusted
}

func (s *providerSignup) needsConfirmation() bool {
	return s.profile.Email != "" && !s.emailVerified()
}

func (s *providerSignup) logCreation(ctx context.Context, auditLogger *slog.Logger) {
	if s.domainTrusted {
		auditLogger.InfoContext(
			ctx,
			"Entra domain trust applied to signup",
			slog.String("user_id", s.userID.String()),
		)
	}
}

// Use only fixed reasons. A wrapped JWT error can contain untrusted token data.
// Check our own causes first: jwt also marks them all as ErrTokenUnverifiable.
func entraRejectionReason(err error) string {
	switch {
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, providers.ErrEntraSigningKeyMismatch):
		return "signing_key_mismatch"
	case errors.Is(err, providers.ErrEntraClaimMismatch):
		return "claim_mismatch"
	case errors.Is(err, jwt.ErrTokenMalformed):
		return "malformed_token"
	case errors.Is(err, jwt.ErrTokenSignatureInvalid):
		return "invalid_signature"
	case errors.Is(err, jwt.ErrTokenExpired):
		return "expired_token"
	case errors.Is(err, jwt.ErrTokenNotValidYet), errors.Is(err, jwt.ErrTokenUsedBeforeIssued):
		return "token_not_yet_valid"
	case errors.Is(err, jwt.ErrTokenUnverifiable):
		return "unverifiable_token"
	default:
		return "invalid_token"
	}
}

func (ctrl *Controller) prepareProviderSignup(
	ctx context.Context, identity providerIdentity, options *api.SignUpOptions, logger *slog.Logger,
) (*providerSignup, *APIError) {
	if ctrl.config.DisableSignup {
		logger.WarnContext(ctx, "signup disabled")
		return nil, ErrSignupDisabled
	}

	profile := identity.profile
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

	options, err := ctrl.wf.ValidateSignUpOptions(
		ctx, options, profile.ProviderUserID, logger,
	)
	if err != nil {
		return nil, err
	}

	var domainTrusted bool
	if identity.resolveDomain != nil {
		var resolveErr error

		domainTrusted, resolveErr = identity.resolveDomain(ctx)
		if resolveErr != nil {
			ctrl.AuditLogger.WarnContext(ctx, "rejecting Entra domain evidence",
				slog.String("reason", entraRejectionReason(resolveErr)),
			)

			return nil, ErrOauthProfileFetchFailed
		}
	}

	return &providerSignup{
		userID:        uuid.New(),
		providerID:    identity.providerID,
		profile:       profile,
		options:       options,
		domainTrusted: domainTrusted,
	}, nil
}

func (ctrl *Controller) providerFlowSignUp(
	ctx context.Context,
	identity providerIdentity,
	options *api.SignUpOptions,
	logger *slog.Logger,
) (*api.Session, *APIError) {
	logger.InfoContext(ctx, "user doesn't exist, signing up")

	signup, apiError := ctrl.prepareProviderSignup(ctx, identity, options, logger)
	if apiError != nil {
		return nil, apiError
	}

	session, apiErr := ctrl.wf.SignupUserWithFn(
		ctx,
		signup.profile.Email,
		signup.options,
		signup.needsConfirmation(),
		ctrl.providerFlowSignupWithSession(ctx, signup),
		ctrl.providerFlowSignupWithoutSession(ctx, signup),
		"",
		logger,
	)
	if apiErr != nil {
		return nil, apiErr
	}

	if session != nil {
		session.User.AvatarUrl = signup.profile.Picture
		session.User.EmailVerified = signup.emailVerified()
	}

	return session, nil
}

func (ctrl *Controller) providerFlowSignupWithSession(
	ctx context.Context,
	signup *providerSignup,
) databaseWithSessionFn {
	return func(
		refreshTokenHash pgtype.Text,
		refreshTokenExpiresAt pgtype.Timestamptz,
		refreshTokenMetadata []byte,
		metadata []byte,
		gravatarURL string,
	) (uuid.UUID, uuid.UUID, error) {
		profile, options := signup.profile, signup.options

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
				ID:                    signup.userID,
				Disabled:              ctrl.config.DisableNewUsers,
				DisplayName:           deptr(options.DisplayName),
				AvatarUrl:             avatarURL,
				Email:                 email,
				Ticket:                pgtype.Text{}, //nolint:exhaustruct
				TicketExpiresAt:       sql.TimestampTz(time.Now()),
				EmailVerified:         signup.emailVerified(),
				Locale:                deptr(options.Locale),
				DefaultRole:           deptr(options.DefaultRole),
				Metadata:              metadata,
				Roles:                 deptr(options.AllowedRoles),
				RefreshTokenHash:      refreshTokenHash,
				RefreshTokenExpiresAt: refreshTokenExpiresAt,
				RefreshTokenMetadata:  refreshTokenMetadata,
				ProviderID:            signup.providerID,
				ProviderUserID:        profile.ProviderUserID,
			},
		)
		if err != nil {
			return uuid.Nil, uuid.Nil,
				fmt.Errorf("error inserting user with refresh token: %w", err)
		}

		signup.logCreation(ctx, ctrl.AuditLogger)

		return resp.ID, resp.RefreshTokenID, nil
	}
}

func (ctrl *Controller) providerFlowSignupWithoutSession(
	ctx context.Context,
	signup *providerSignup,
) databaseWithoutSessionFn {
	return func(
		ticket pgtype.Text,
		ticketExpiresAt pgtype.Timestamptz,
		metadata []byte,
		gravatarURL string,
	) error {
		profile, options := signup.profile, signup.options

		avatarURL := gravatarURL
		if profile.Picture != "" {
			avatarURL = profile.Picture
		}

		var email pgtype.Text
		if profile.Email != "" {
			email = sql.Text(profile.Email)
		}

		_, err := ctrl.wf.db.InsertUserWithUserProvider(ctx, sql.InsertUserWithUserProviderParams{
			ID:              signup.userID,
			Disabled:        ctrl.config.DisableNewUsers,
			DisplayName:     deptr(options.DisplayName),
			AvatarUrl:       avatarURL,
			Email:           email,
			Ticket:          ticket,
			TicketExpiresAt: ticketExpiresAt,
			EmailVerified:   signup.emailVerified(),
			Locale:          deptr(options.Locale),
			DefaultRole:     deptr(options.DefaultRole),
			Metadata:        metadata,
			Roles:           deptr(options.AllowedRoles),
			ProviderID:      signup.providerID,
			ProviderUserID:  profile.ProviderUserID,
		})
		if err != nil {
			return fmt.Errorf("error inserting user: %w", err)
		}

		signup.logCreation(ctx, ctrl.AuditLogger)

		return nil
	}
}

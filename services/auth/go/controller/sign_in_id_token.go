package controller

import (
	"context"
	"errors"
	"log/slog"

	"github.com/google/uuid"
	oapimw "github.com/nhost/nhost/internal/lib/oapi/middleware"
	"github.com/nhost/nhost/services/auth/go/api"
	"github.com/nhost/nhost/services/auth/go/sql"
)

func (ctrl *Controller) postSigninIdtokenCheckUserExists(
	ctx context.Context, identity providerIdentity, logger *slog.Logger,
) (sql.AuthUser, bool, bool, *APIError) {
	user, apiError := ctrl.wf.GetUserByProviderUserID(
		ctx, identity.providerID, identity.profile.ProviderUserID, logger,
	)
	switch {
	case errors.Is(apiError, ErrUserProviderNotFound):
	case apiError != nil:
		logger.ErrorContext(ctx, "error getting user by provider user id", logError(apiError))
		return user, false, false, apiError
	default:
		return user, true, true, nil
	}

	user, apiError = ctrl.wf.GetUserByEmail(ctx, identity.profile.Email, logger)
	switch {
	case errors.Is(apiError, ErrUserEmailNotFound):
	case apiError != nil:
		logger.ErrorContext(ctx, "error getting user by email", logError(apiError))
		return sql.AuthUser{}, false, false, apiError
	default:
		return user, true, false, nil
	}

	return user, false, false, nil
}

func (ctrl *Controller) SignInIdToken( //nolint:ireturn,revive
	ctx context.Context, req api.SignInIdTokenRequestObject,
) (api.SignInIdTokenResponseObject, error) {
	logger := oapimw.LoggerFromContext(ctx)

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
		logger.ErrorContext(ctx, "invalid email", slog.String("email", profile.Email))
		return ctrl.respondWithError(ErrInvalidEmailPassword), nil
	}

	identity := providerIdentity{
		providerID:    string(req.Body.Provider),
		profile:       profile,
		resolveDomain: nil,
	}

	session, apiErr := ctrl.providerSignInFlow(ctx, identity, req.Body.Options, logger)
	if apiErr != nil {
		return ctrl.respondWithError(apiErr), nil
	}

	return api.SignInIdToken200JSONResponse{
		Session: session,
	}, nil
}

func (ctrl *Controller) providerSignInFlow(
	ctx context.Context,
	identity providerIdentity,
	options *api.SignUpOptions,
	logger *slog.Logger,
) (*api.Session, *APIError) {
	user, userFound, providerFound, apiError := ctrl.postSigninIdtokenCheckUserExists(
		ctx, identity, logger,
	)
	if apiError != nil {
		return nil, apiError
	}

	if userFound {
		return ctrl.providerFlowSignIn(ctx, user, providerFound, identity, logger)
	}

	if ctrl.config.DisableAutoSignup {
		// Return generic error to prevent account enumeration
		logger.InfoContext(ctx, "auto-signup disabled, user not found")
		return nil, ErrInvalidEmailPassword
	}

	return ctrl.providerFlowSignUp(ctx, identity, options, logger)
}

// A known subject takes precedence over the current profile email. Only an
// email match needs proof before we issue a session or authorization code.
func (ctrl *Controller) resolveProviderLink(
	ctx context.Context,
	user sql.AuthUser,
	providerFound bool,
	identity providerIdentity,
	logger *slog.Logger,
) (sql.AuthUser, *APIError) {
	if providerFound {
		return user, nil
	}

	if identity.providerID == entraProviderID {
		return ctrl.wf.autoLinkEntraID(ctx, user, identity, ctrl.AuditLogger)
	}

	if !identity.profile.EmailVerified.IsVerified() {
		logger.WarnContext(
			ctx,
			"refusing to link provider to existing account: email not verified by provider",
			slog.String("provider", identity.providerID),
		)

		return sql.AuthUser{}, ErrUnverifiedUser
	}

	_, apiErr := ctrl.wf.InsertUserProvider(
		ctx, user.ID, identity.providerID, identity.profile.ProviderUserID, logger,
	)
	if apiErr != nil {
		return sql.AuthUser{}, apiErr
	}

	return user, nil
}

func (ctrl *Controller) providerFlowSignIn(
	ctx context.Context,
	user sql.AuthUser,
	providerFound bool,
	identity providerIdentity,
	logger *slog.Logger,
) (*api.Session, *APIError) {
	logger.InfoContext(ctx, "user found, signing in")

	resolved, apiErr := ctrl.resolveProviderLink(ctx, user, providerFound, identity, logger)
	if apiErr != nil {
		return nil, apiErr
	}

	session, err := ctrl.wf.NewSession(ctx, resolved, nil, logger)
	if err != nil {
		logger.ErrorContext(ctx, "error getting new session", logError(err))
		return nil, ErrInternalServerError
	}

	return session, nil
}

// providerResolveUser resolves or creates a user from an OAuth provider profile
// without creating a session. Used in the PKCE flow where session creation is
// deferred to the token exchange endpoint.
// When signupIntent is true the caller used the explicit /signup/provider endpoint:
// an existing user is reported as ErrUserAlreadyExists, and DisableAutoSignup is
// bypassed so the new account is created.
// Returns uuid.Nil when the user cannot sign in yet (e.g. email verification required).
func (ctrl *Controller) providerResolveUser(
	ctx context.Context,
	identity providerIdentity,
	options *api.SignUpOptions,
	signupIntent bool,
	logger *slog.Logger,
) (uuid.UUID, *APIError) {
	user, userFound, providerFound, apiError := ctrl.postSigninIdtokenCheckUserExists(
		ctx, identity, logger,
	)
	if apiError != nil {
		return uuid.Nil, apiError
	}

	if userFound {
		if signupIntent {
			logger.WarnContext(ctx, "user already exists")
			return uuid.Nil, ErrUserAlreadyExists
		}

		logger.InfoContext(ctx, "user found, resolving for PKCE")

		resolved, apiErr := ctrl.resolveProviderLink(ctx, user, providerFound, identity, logger)
		if apiErr != nil {
			return uuid.Nil, apiErr
		}

		return resolved.ID, nil
	}

	if !signupIntent && ctrl.config.DisableAutoSignup {
		logger.InfoContext(ctx, "auto-signup disabled, user not found")
		return uuid.Nil, ErrInvalidEmailPassword
	}

	return ctrl.providerSignUpResolveOnly(ctx, identity, options, logger)
}

// providerSignUpResolveOnly creates a new user from an OAuth provider profile
// without creating a session. Returns uuid.Nil when the user needs email
// verification before they can sign in.
func (ctrl *Controller) providerSignUpResolveOnly(
	ctx context.Context,
	identity providerIdentity,
	options *api.SignUpOptions,
	logger *slog.Logger,
) (uuid.UUID, *APIError) {
	logger.InfoContext(ctx, "user doesn't exist, signing up (PKCE)")

	signup, apiErr := ctrl.prepareProviderSignup(ctx, identity, options, logger)
	if apiErr != nil {
		return uuid.Nil, apiErr
	}

	// A PKCE signup never creates a session here. Only issue a ticket when
	// the immediate-session flow would also defer sign-in.
	sendConfirmationEmail := signup.needsConfirmation() &&
		(ctrl.config.RequireEmailVerification || ctrl.config.DisableNewUsers)

	apiErr = ctrl.wf.SignupUserWithouthSession(
		ctx, signup.profile.Email, signup.options, sendConfirmationEmail,
		ctrl.providerFlowSignupWithoutSession(ctx, signup), "", logger,
	)
	if apiErr != nil || sendConfirmationEmail {
		return uuid.Nil, apiErr
	}

	return signup.userID, nil
}

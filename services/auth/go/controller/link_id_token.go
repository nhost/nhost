package controller

import (
	"context"

	oapimw "github.com/nhost/nhost/internal/lib/oapi/middleware"
	"github.com/nhost/nhost/services/auth/go/api"
)

func (ctrl *Controller) LinkIdToken( //nolint:ireturn,revive
	ctx context.Context, req api.LinkIdTokenRequestObject,
) (api.LinkIdTokenResponseObject, error) {
	logger := oapimw.LoggerFromContext(ctx)

	profile, apiErr := ctrl.wf.GetOIDCProfileFromIDToken(
		ctx,
		req.Body.Provider,
		req.Body.IdToken,
		req.Body.Nonce,
		logger,
	)
	if apiErr != nil {
		return ctrl.respondWithError(apiErr), nil
	}

	session := oapimw.SessionFromContext(ctx)
	if session == nil {
		logger.ErrorContext(ctx, "session not found in context")
		return ctrl.sendError(ErrInternalServerError), nil
	}

	userID, apiErr := sessionUserID(ctx, session, logger)
	if apiErr != nil {
		return ctrl.sendError(apiErr), nil
	}

	// we do this to check the user is valid
	if _, apiError := ctrl.wf.GetUser(ctx, userID, logger); apiError != nil {
		logger.ErrorContext(ctx, "error getting user", logError(apiError))
		return ctrl.respondWithError(apiError), nil
	}

	if _, apiErr := ctrl.wf.InsertUserProvider(
		ctx,
		userID,
		string(req.Body.Provider),
		profile.ProviderUserID,
		logger,
	); apiErr != nil {
		return ctrl.respondWithError(apiErr), nil
	}

	return api.LinkIdToken200JSONResponse(api.OK), nil
}

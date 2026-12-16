package controller

import (
	"context"
	"log/slog"
	"net/url"

	"github.com/gin-gonic/gin"

	oapimw "github.com/nhost/nhost/internal/lib/oapi/middleware"
	"github.com/nhost/nhost/services/auth/go/api"
	"github.com/nhost/nhost/services/auth/go/oidc"
	"github.com/nhost/nhost/services/auth/go/pkce"
)

const maxOIDCResponseIssuerLength = 2048

func (ctrl *Controller) OidcCallback( //nolint:ireturn
	ctx context.Context, req api.OidcCallbackRequestObject,
) (api.OidcCallbackResponseObject, error) {
	requestCtx := oidcRequestContext(ctx)
	logger := oapimw.LoggerFromContext(requestCtx).With(slog.String("provider", req.Provider))

	p := ctrl.oidcProviders.Get(req.Provider)
	if p == nil {
		return ctrl.sendRedirectError(ctrl.config.ClientURL, ErrDisabledEndpoint), nil
	}

	state, apiErr := ctrl.decodeOIDCState(req.Params.State)
	if apiErr != nil {
		return ctrl.sendError(apiErr), nil
	}

	if state.ProviderID != p.ID() || state.Issuer != p.Issuer() || state.ClientID != p.ClientID() {
		return ctrl.sendError(ErrInvalidState), nil
	}

	verifier, responseIssuer, apiErr := ctrl.oidcCallbackVerifier(ctx, state)
	if apiErr != nil {
		return ctrl.sendError(apiErr), nil
	}

	redirect, apiErr := ctrl.validateProviderStart(
		requestCtx, state.Intent.Options.RedirectTo, state.Intent.CodeChallenge, logger,
	)
	if apiErr != nil {
		return ctrl.sendError(apiErr), nil
	}

	if state.Intent.State != nil {
		redirect = appendURLValues(redirect, map[string]string{"state": *state.Intent.State})
	}

	location, apiErr := ctrl.finishOIDC(
		requestCtx,
		p,
		req.Params,
		state,
		verifier,
		responseIssuer,
		redirect,
		logger,
	)
	if apiErr != nil {
		location = ctrl.sendRedirectError(redirect, apiErr).Headers.Location
	}

	var clearCookie *string
	if state.Link == nil {
		clearCookie = new(oidcCookie(state.Nonce, "", -1).String())
	}

	return api.OidcCallback302Response{
		Headers: api.OidcCallback302ResponseHeaders{
			Location:  location,
			SetCookie: clearCookie,
		},
	}, nil
}

func (ctrl *Controller) oidcCallbackVerifier(
	ctx context.Context, state *oidcBrowserState,
) (string, *string, *APIError) {
	ginCtx, ok := ctx.(*gin.Context)
	if !ok {
		return "", nil, ErrInvalidState
	}

	query := ginCtx.Request.URL.Query()
	for _, name := range []string{"state", "code", "iss", "error"} {
		if len(query[name]) > 1 {
			return "", nil, ErrInvalidState
		}
	}

	verifier, apiErr := ctrl.oidcUpstreamVerifier(ginCtx.Request, state)
	if apiErr != nil || pkce.ValidateS256(state.UpstreamChallenge, verifier) != nil {
		return "", nil, ErrInvalidState
	}

	// Some IdPs send the RFC 9207 issuer alongside the authorization code.
	var responseIssuer *string
	if query.Has("iss") {
		issuer := query.Get("iss")
		if len(issuer) > maxOIDCResponseIssuerLength {
			return "", nil, ErrInvalidState
		}

		responseIssuer = &issuer
	}

	return verifier, responseIssuer, nil
}

func (ctrl *Controller) finishOIDC(
	ctx context.Context,
	provider *oidc.CustomProvider,
	params api.OidcCallbackParams,
	state *oidcBrowserState,
	verifier string,
	responseIssuer *string,
	redirect *url.URL,
	logger *slog.Logger,
) (string, *APIError) {
	if params.Error != nil {
		logger.WarnContext(ctx, "OIDC provider rejected authorization",
			slog.String("provider_error", oidc.ProviderErrorCode(*params.Error)))

		return "", ErrOauthProviderError
	}

	if code := deptr(params.Code); code == "" {
		return "", ErrInvalidRequest
	}

	profile, userInfo, err := provider.ExchangeIdentity(
		ctx, deptr(params.Code), verifier, state.Nonce, responseIssuer,
	)
	if err != nil {
		logger.WarnContext(ctx, "failed to verify OIDC authorization response", logError(err))
		return "", ErrOauthTokenExchangeFailed
	}

	profile.ProviderUserID = provider.IdentityKey(profile.ProviderUserID)

	if state.Link != nil {
		return ctrl.createOIDCLinkRedirect(
			ctx, state, profile.ProviderUserID, redirect, logger,
		)
	}

	location, apiErr := ctrl.signinProviderProviderCallbackSession(
		ctx, customIdentity(provider), profile, &state.Intent, redirect, userInfo, logger,
	)
	if apiErr != nil {
		return "", apiErr
	}

	return location.String(), nil
}

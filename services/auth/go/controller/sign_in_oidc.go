package controller

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"golang.org/x/oauth2"

	oapimw "github.com/nhost/nhost/internal/lib/oapi/middleware"
	"github.com/nhost/nhost/services/auth/go/api"
	"github.com/nhost/nhost/services/auth/go/pkce"
	"github.com/nhost/nhost/services/auth/go/providers"
	"github.com/nhost/nhost/services/auth/go/tokenpurpose"
)

const (
	oidcStateClaim     = "oidc"
	oidcFlowLink       = "link"
	maxOIDCStateLength = 4096
)

type oidcBrowserState struct {
	ProviderID        string          `json:"provider"`
	Issuer            string          `json:"issuer"`
	ClientID          string          `json:"clientId"`
	Nonce             string          `json:"nonce"`
	UpstreamChallenge string          `json:"upstreamChallenge"`
	Link              *oidcLinkState  `json:"link,omitempty"`
	Intent            providers.State `json:"intent"`
	expiresAt         time.Time
}

func (ctrl *Controller) SignInOidc( //nolint:ireturn
	ctx context.Context, req api.SignInOidcRequestObject,
) (api.SignInOidcResponseObject, error) {
	intent := oidcBrowserIntent(req.Params, providers.FlowSignin)

	location, cookie, apiErr := ctrl.startOIDC(ctx, req.Provider, intent)
	if apiErr != nil {
		return ctrl.sendError(apiErr), nil
	}

	return api.SignInOidc302Response{
		Headers: api.SignInOidc302ResponseHeaders{Location: location, SetCookie: cookie},
	}, nil
}

func (ctrl *Controller) SignUpOidc( //nolint:ireturn
	ctx context.Context, req api.SignUpOidcRequestObject,
) (api.SignUpOidcResponseObject, error) {
	intent := oidcBrowserIntent(api.SignInOidcParams(req.Params), providers.FlowSignup)

	location, cookie, apiErr := ctrl.startOIDC(ctx, req.Provider, intent)
	if apiErr != nil {
		return ctrl.sendError(apiErr), nil
	}

	return api.SignUpOidc302Response{
		Headers: api.SignUpOidc302ResponseHeaders{Location: location, SetCookie: cookie},
	}, nil
}

func (ctrl *Controller) startOIDC(
	ctx context.Context,
	slug string,
	intent providers.State,
) (string, *string, *APIError) {
	requestCtx := oidcRequestContext(ctx)
	logger := oapimw.LoggerFromContext(requestCtx).With(slog.String("provider", slug))

	redirect, apiErr := ctrl.validateProviderStart(
		requestCtx,
		intent.Options.RedirectTo,
		intent.CodeChallenge,
		logger,
	)
	if apiErr != nil {
		return "", nil, apiErr
	}

	if deptr(intent.CodeChallenge) == "" {
		return "", nil, ErrInvalidRequest
	}

	intent.Options.RedirectTo = new(redirect.String())

	location, cookie, apiErr := ctrl.authorizeOIDC(ctx, slug, intent, logger)
	if apiErr != nil && intent.Flow != oidcFlowLink {
		return ctrl.sendRedirectError(redirect, apiErr).Headers.Location, nil, nil
	}

	return location, cookie, apiErr
}

func (ctrl *Controller) authorizeOIDC(
	ctx context.Context, slug string, intent providers.State, logger *slog.Logger,
) (string, *string, *APIError) {
	requestCtx := oidcRequestContext(ctx)

	p := ctrl.oidcProviders.Get(slug)
	if p == nil {
		return "", nil, ErrDisabledEndpoint
	}

	if intent.Flow == providers.FlowSignup && ctrl.config.DisableSignup {
		return "", nil, ErrSignupDisabled
	}

	verifier, nonce := oauth2.GenerateVerifier(), oauth2.GenerateVerifier()
	expiresAt := time.Now().Add(In5Minutes)

	var link *oidcLinkState
	if intent.Flow == oidcFlowLink {
		var apiErr *APIError

		link, apiErr = ctrl.prepareOIDCLink(ctx, verifier, logger)
		if apiErr != nil {
			return "", nil, apiErr
		}
	}

	state := oidcBrowserState{
		ProviderID:        p.ID(),
		Issuer:            p.Issuer(),
		ClientID:          p.ClientID(),
		Nonce:             nonce,
		UpstreamChallenge: pkce.ComputeS256Challenge(verifier),
		Link:              link,
		Intent:            intent,
		expiresAt:         expiresAt,
	}

	signedState, err := ctrl.wf.jwtGetter.SignTokenWithClaims(
		jwt.MapClaims{oidcStateClaim: state}, expiresAt, tokenpurpose.ProviderState,
	)
	if err != nil {
		logger.ErrorContext(requestCtx, "failed to sign OIDC state", logError(err))
		return "", nil, ErrInternalServerError
	}

	if len(signedState) > maxOIDCStateLength {
		return "", nil, ErrInvalidRequest
	}

	location, err := p.AuthorizationURL(requestCtx, signedState, nonce, verifier)
	if err != nil {
		logger.WarnContext(requestCtx, "failed to start OIDC authorization", logError(err))
		return "", nil, ErrOauthProviderError
	}

	if link != nil {
		return location, nil, nil
	}

	cookie := oidcCookie(nonce, verifier, int(In5Minutes.Seconds()))

	return location, new(cookie.String()), nil
}

func oidcBrowserIntent(params api.SignInOidcParams, flow string) providers.State {
	return providers.State{
		Connect: nil,
		Options: &api.SignUpOptions{
			AllowedRoles: params.AllowedRoles,
			DefaultRole:  params.DefaultRole,
			DisplayName:  params.DisplayName,
			Locale:       params.Locale,
			Metadata:     params.Metadata,
			RedirectTo:   params.RedirectTo,
		},
		State:         params.State,
		Flow:          flow,
		CodeChallenge: &params.CodeChallenge,
	}
}

// Use the request context for upstream HTTP calls. Transport cleanup can
// outlive the handler, after Gin has returned its context to the pool.
func oidcRequestContext(ctx context.Context) context.Context {
	if ginCtx, ok := ctx.(*gin.Context); ok {
		return ginCtx.Request.Context()
	}

	return ctx
}

func oidcCookie(nonce, value string, maxAge int) *http.Cookie {
	// The __Host- prefix prevents sibling subdomains from setting this cookie.
	return &http.Cookie{ //nolint:exhaustruct
		Name:     "__Host-nhost-oidc-" + nonce,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		Secure:   true,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	}
}

func (ctrl *Controller) decodeOIDCState(raw string) (*oidcBrowserState, *APIError) {
	if len(raw) > maxOIDCStateLength {
		return nil, ErrInvalidState
	}

	token, err := ctrl.wf.jwtGetter.Validate(raw, tokenpurpose.ProviderState)
	if err != nil {
		return nil, ErrInvalidState
	}

	expiration, err := token.Claims.GetExpirationTime()
	if err != nil || expiration == nil {
		return nil, ErrInvalidState
	}

	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return nil, ErrInvalidState
	}

	encoded, err := json.Marshal(claims[oidcStateClaim])
	if err != nil {
		return nil, ErrInvalidState
	}

	var state oidcBrowserState
	if err := json.Unmarshal(encoded, &state); err != nil ||
		pkce.ValidateCodeChallengeFormat(state.Nonce) != nil || !state.validIntent() {
		return nil, ErrInvalidState
	}

	state.expiresAt = expiration.Time

	return &state, nil
}

func (state *oidcBrowserState) validIntent() bool {
	if state.Intent.Connect != nil || state.Intent.Options == nil ||
		pkce.ValidateCodeChallengeFormat(deptr(state.Intent.CodeChallenge)) != nil {
		return false
	}

	switch state.Intent.Flow {
	case providers.FlowSignin, providers.FlowSignup:
		return state.Link == nil
	case oidcFlowLink:
		return state.Link != nil && state.Link.UserID != uuid.Nil && state.Link.Verifier != ""
	default:
		return false
	}
}

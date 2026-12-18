package controller

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/url"
	"time"

	"github.com/google/uuid"
	"golang.org/x/oauth2"

	oapimw "github.com/nhost/nhost/internal/lib/oapi/middleware"
	"github.com/nhost/nhost/services/auth/go/api"
	"github.com/nhost/nhost/services/auth/go/oidc"
	"github.com/nhost/nhost/services/auth/go/pkce"
	"github.com/nhost/nhost/services/auth/go/providers"
	"github.com/nhost/nhost/services/auth/go/sql"
	"github.com/nhost/nhost/services/auth/go/tokenpurpose"
)

type providerCallbackData struct {
	State            string
	Provider         string
	Code             *string
	IDToken          *string
	OauthToken       *string
	OauthVerifier    *string
	Error            *string
	ErrorDescription *string
	ErrorURI         *string
	Extras           map[string]any
}

func (ctrl *Controller) getStateData(
	ctx context.Context, state string, logger *slog.Logger,
) (*providers.State, *APIError) {
	stateToken, err := ctrl.wf.jwtGetter.Validate(state, tokenpurpose.ProviderState)
	if err != nil {
		logger.ErrorContext(ctx, "invalid state token", logError(err))
		return nil, ErrInvalidState
	}

	stateData := &providers.State{} //nolint:exhaustruct
	if err := stateData.Decode(stateToken.Claims); err != nil {
		logger.ErrorContext(ctx, "error decoding state token", logError(err))
		return nil, ErrInvalidState
	}

	return stateData, nil
}

func appendURLValues(u *url.URL, values map[string]string) *url.URL {
	n := *u
	u = &n

	q := u.Query()
	for k, v := range values {
		q.Set(k, v)
	}

	u.RawQuery = q.Encode()

	return u
}

func (ctrl *Controller) signinProviderProviderCallbackValidate(
	ctx context.Context,
	req providerCallbackData,
	logger *slog.Logger,
) (*api.SignUpOptions, *string, bool, *string, *url.URL, *APIError) {
	redirectTo := ctrl.config.ClientURL

	stateData, apiErr := ctrl.getStateData(ctx, req.State, logger)
	if apiErr != nil {
		redirectTo = appendURLValues(redirectTo, map[string]string{
			"provider_state": req.State,
		})

		return nil, nil, false, nil, redirectTo, apiErr
	}

	// we just care about the redirect URL for now, the rest is handled by the signin flow
	options, apiErr := ctrl.wf.ValidateOptionsRedirectTo(
		ctx,
		&api.OptionsRedirectTo{
			RedirectTo: stateData.Options.RedirectTo,
		},
		logger,
	)
	if apiErr != nil {
		return nil, nil, false, nil, redirectTo, apiErr
	}

	if req.Error != nil && *req.Error != "" {
		values := map[string]string{
			"provider_error":             deptr(req.Error),
			"provider_error_description": deptr(req.ErrorDescription),
			"provider_error_url":         deptr(req.ErrorURI),
		}

		if stateData.State != nil && *stateData.State != "" {
			values["state"] = *stateData.State
		}

		redirectTo = appendURLValues(redirectTo, values)

		return nil, nil, false, nil, redirectTo, ErrOauthProviderError
	}

	optionsRedirectTo, err := url.Parse(*options.RedirectTo)
	if err != nil {
		logger.ErrorContext(ctx, "error parsing redirect URL", logError(err))
		return nil, nil, false, nil, redirectTo, ErrInvalidRequest
	}

	if stateData.State != nil && *stateData.State != "" {
		optionsRedirectTo = appendURLValues(optionsRedirectTo, map[string]string{
			"state": *stateData.State,
		})
	}

	return stateData.Options,
		stateData.Connect,
		stateData.Flow == providers.FlowSignup,
		stateData.CodeChallenge,
		optionsRedirectTo,
		nil
}

func tokenToProviderSession(token *oauth2.Token) api.ProviderSession {
	expiresIn := int(token.ExpiresIn)
	if expiresIn == 0 && !token.Expiry.IsZero() {
		expiresIn = int(time.Until(token.Expiry).Seconds())
	}

	expiresAt := token.Expiry
	if token.Expiry.IsZero() {
		expiresAt = time.Now().Add(time.Duration(expiresIn) * time.Second)
	}

	return api.ProviderSession{
		AccessToken:  token.AccessToken,
		ExpiresIn:    expiresIn,
		ExpiresAt:    expiresAt,
		RefreshToken: new(token.RefreshToken),
	}
}

const entraProviderID = string(api.SignInProviderEntraid)

// Only an Entra code exchange carries a resolver. Keep it request-local and
// separate from both the provider session and the original profile.
type providerIdentity struct {
	providerID    string
	profile       oidc.Profile
	resolveDomain providers.EntraDomainResolver
}

func (ctrl *Controller) signinProviderProviderCallbackOauthFlow(
	ctx context.Context,
	req providerCallbackData,
	logger *slog.Logger,
) (providerIdentity, api.ProviderSession, *APIError) {
	p := ctrl.Providers.Get(req.Provider)
	if p == nil {
		logger.ErrorContext(ctx, "provider not enabled")
		return providerIdentity{}, api.ProviderSession{}, ErrDisabledEndpoint
	}

	var (
		identity        providerIdentity
		providerSession api.ProviderSession
	)

	identity.providerID = req.Provider

	switch {
	case p.IsOauth1():
		accessTokenValue, accessTokenSecret, err := p.Oauth1().AccessToken(
			ctx, deptr(req.OauthToken), deptr(req.OauthVerifier),
		)
		if err != nil {
			logger.ErrorContext(ctx, "failed to request token", logError(err))
			return providerIdentity{}, api.ProviderSession{}, ErrOauthProfileFetchFailed
		}

		identity.profile, err = p.Oauth1().GetProfile(ctx, accessTokenValue, accessTokenSecret)
		if err != nil {
			logger.ErrorContext(ctx, "failed to get user info", logError(err))
			return providerIdentity{}, api.ProviderSession{}, ErrOauthProfileFetchFailed
		}

		providerSession.AccessToken = accessTokenValue
	default:
		adapter := p.Oauth2()

		token, err := adapter.Exchange(ctx, deptr(req.Code))
		if err != nil {
			logger.ErrorContext(ctx, "failed to exchange token", logError(err))
			return providerIdentity{}, api.ProviderSession{}, ErrOauthTokenExchangeFailed
		}

		identity.profile, err = adapter.GetProfile(ctx, token.AccessToken, req.IDToken, req.Extras)
		if err != nil {
			logger.ErrorContext(ctx, "failed to get user info", logError(err))
			return providerIdentity{}, api.ProviderSession{}, ErrOauthProfileFetchFailed
		}

		if entra, ok := adapter.(*providers.EntraID); ok && req.Provider == entraProviderID {
			identity.resolveDomain = entra.DomainTrustResolver(token, identity.profile)
		}

		providerSession = tokenToProviderSession(token)
	}

	if identity.profile.ProviderUserID == "" {
		logger.ErrorContext(ctx, "provider user id is empty")
		return providerIdentity{}, api.ProviderSession{}, ErrOauthProfileFetchFailed
	}

	return identity, providerSession, nil
}

func encryptProviderSession(
	ctx context.Context,
	encrypter Encrypter,
	providerSession api.ProviderSession,
	logger *slog.Logger,
) (string, *APIError) {
	b, err := json.Marshal(providerSession) //nolint:gosec // G117: encrypted right after marshal
	if err != nil {
		logger.ErrorContext(ctx, "failed to marshal provider session", logError(err))
		return "", ErrInternalServerError
	}

	providerSessionEnc, err := encrypter.Encrypt(b)
	if err != nil {
		logger.ErrorContext(ctx, "failed to encrypt provider session", logError(err))
		return "", ErrInternalServerError
	}

	return string(providerSessionEnc), nil
}

func (ctrl *Controller) signinProviderProviderCallbackSession(
	ctx context.Context,
	identity providerIdentity,
	connnect *string,
	signupIntent bool,
	codeChallenge *string,
	options *api.SignUpOptions,
	redirectTo *url.URL,
	logger *slog.Logger,
) (*url.URL, *APIError) {
	if connnect != nil {
		return redirectTo, ctrl.signinProviderProviderCallbackConnect(
			ctx, *connnect, identity.providerID, identity.profile, logger,
		)
	}

	if codeChallenge != nil && *codeChallenge != "" {
		userID, apiErr := ctrl.providerResolveUser(
			ctx, identity, options, signupIntent, logger,
		)
		if apiErr != nil {
			return redirectTo, apiErr
		}

		if userID == uuid.Nil {
			return redirectTo, nil
		}

		return ctrl.createPKCERedirect(
			ctx, userID, *codeChallenge, redirectTo, logger,
		)
	}

	var (
		session *api.Session
		apiErr  *APIError
	)

	if signupIntent {
		session, apiErr = ctrl.providerSignUpFlow(ctx, identity, options, logger)
	} else {
		session, apiErr = ctrl.providerSignInFlow(ctx, identity, options, logger)
	}

	if apiErr != nil {
		return redirectTo, apiErr
	}

	if session == nil {
		return redirectTo, nil
	}

	values := redirectTo.Query()
	values.Add("refreshToken", session.RefreshToken)
	redirectTo.RawQuery = values.Encode()

	return redirectTo, nil
}

func (ctrl *Controller) signinProviderProviderCallback(
	ctx context.Context,
	req providerCallbackData,
) (*url.URL, *APIError) {
	logger := oapimw.LoggerFromContext(ctx)

	options, connnect, signupIntent, codeChallenge, redirectTo, apiErr := ctrl.signinProviderProviderCallbackValidate( //nolint:lll
		ctx,
		req,
		logger,
	)
	if apiErr != nil {
		return redirectTo, apiErr
	}

	identity, providerSession, apiErr := ctrl.signinProviderProviderCallbackOauthFlow(
		ctx,
		req,
		logger,
	)
	if apiErr != nil {
		return redirectTo, apiErr
	}

	redirectTo, apiErr = ctrl.signinProviderProviderCallbackSession(
		ctx, identity, connnect, signupIntent, codeChallenge, options, redirectTo, logger,
	)
	if apiErr != nil {
		return redirectTo, apiErr
	}

	providerSessionEnc, apiErr := encryptProviderSession(
		ctx, ctrl.encrypter, providerSession, logger,
	)
	if apiErr != nil {
		return redirectTo, apiErr
	}

	if err := ctrl.wf.db.UpdateProviderSession(ctx, sql.UpdateProviderSessionParams{
		ProviderID:     identity.providerID,
		ProviderUserID: identity.profile.ProviderUserID,
		AccessToken:    providerSessionEnc,
	}); err != nil {
		logger.ErrorContext(ctx, "failed to update provider tokens", logError(err))
		return redirectTo, ErrInternalServerError
	}

	return redirectTo, nil
}

func (ctrl *Controller) SignInProviderCallbackGet( //nolint:ireturn
	ctx context.Context,
	req api.SignInProviderCallbackGetRequestObject,
) (api.SignInProviderCallbackGetResponseObject, error) {
	providerCallbackData := providerCallbackData{
		State:            req.Params.State,
		Provider:         string(req.Provider),
		Code:             req.Params.Code,
		IDToken:          req.Params.IdToken,
		OauthToken:       req.Params.OauthToken,
		OauthVerifier:    req.Params.OauthVerifier,
		Extras:           map[string]any{},
		Error:            req.Params.Error,
		ErrorDescription: req.Params.ErrorDescription,
		ErrorURI:         req.Params.ErrorUri,
	}

	redirectTo, apiErr := ctrl.signinProviderProviderCallback(
		ctx,
		providerCallbackData,
	)
	if apiErr != nil {
		return ctrl.sendRedirectError(redirectTo, apiErr), nil
	}

	return api.SignInProviderCallbackGet302Response{
		Headers: api.SignInProviderCallbackGet302ResponseHeaders{
			Location: redirectTo.String(),
		},
	}, nil
}

func (ctrl *Controller) signinProviderProviderCallbackConnect(
	ctx context.Context,
	connnect string,
	provider string,
	profile oidc.Profile,
	logger *slog.Logger,
) *APIError {
	// Decode JWT token from connect parameter
	jwtToken, err := ctrl.wf.jwtGetter.Validate(connnect, tokenpurpose.Session)
	if err != nil {
		logger.ErrorContext(ctx, "invalid jwt token", logError(err))
		return ErrInvalidRequest
	}

	// Extract user ID from JWT token
	userID, err := ctrl.wf.jwtGetter.GetUserID(jwtToken)
	if err != nil {
		logger.ErrorContext(ctx, "error getting user id from jwt token", logError(err))
		return ErrInvalidRequest
	}

	// Verify user exists
	if _, apiError := ctrl.wf.GetUser(ctx, userID, logger); apiError != nil {
		logger.ErrorContext(ctx, "error getting user", logError(apiError))
		return apiError
	}

	if provider == entraProviderID {
		return ctrl.wf.connectEntraID(ctx, sql.ConnectEntraIDParams{
			UserID:         userID,
			ProviderUserID: profile.ProviderUserID,
		}, ctrl.AuditLogger)
	}

	if _, apiErr := ctrl.wf.InsertUserProvider(
		ctx,
		userID,
		provider,
		profile.ProviderUserID,
		logger,
	); apiErr != nil {
		return apiErr
	}

	return nil
}

func (ctrl *Controller) createPKCEAuthorizationCode(
	ctx context.Context,
	userID uuid.UUID,
	codeChallenge string,
	redirectTo *url.URL,
	logger *slog.Logger,
) (string, *APIError) {
	if err := pkce.ValidateCodeChallengeFormat(codeChallenge); err != nil {
		logger.WarnContext(ctx, "invalid code challenge format", logError(err))
		return "", ErrInvalidRequest
	}

	code, err := pkce.GenerateCode()
	if err != nil {
		logger.ErrorContext(ctx, "error generating authorization code", logError(err))
		return "", ErrInternalServerError
	}

	if _, err := ctrl.wf.db.InsertPKCEAuthorizationCode(
		ctx,
		sql.InsertPKCEAuthorizationCodeParams{
			UserID:        userID,
			CodeHash:      pkce.HashCode(code),
			CodeChallenge: codeChallenge,
			RedirectTo:    sql.Text(redirectTo.String()),
			ExpiresAt:     sql.TimestampTz(time.Now().Add(ShortCodeValidity)),
		},
	); err != nil {
		logger.ErrorContext(ctx, "error inserting PKCE authorization code", logError(err))
		return "", ErrInternalServerError
	}

	return code, nil
}

func (ctrl *Controller) createPKCERedirect(
	ctx context.Context,
	userID uuid.UUID,
	codeChallenge string,
	redirectTo *url.URL,
	logger *slog.Logger,
) (*url.URL, *APIError) {
	code, apiErr := ctrl.createPKCEAuthorizationCode(ctx, userID, codeChallenge, redirectTo, logger)
	if apiErr != nil {
		return redirectTo, apiErr
	}

	values := redirectTo.Query()
	values.Add("code", code)
	redirectTo.RawQuery = values.Encode()

	return redirectTo, nil
}

func (ctrl *Controller) SignInProviderCallbackPost( //nolint:ireturn
	ctx context.Context,
	req api.SignInProviderCallbackPostRequestObject,
) (api.SignInProviderCallbackPostResponseObject, error) {
	providerCallbackData := providerCallbackData{
		State:         req.Body.State,
		Provider:      string(req.Provider),
		Code:          req.Body.Code,
		IDToken:       req.Body.IdToken,
		OauthToken:    nil,
		OauthVerifier: nil,
		Extras: map[string]any{
			"user": req.Body.User,
		},
		Error:            req.Body.Error,
		ErrorDescription: req.Body.ErrorDescription,
		ErrorURI:         req.Body.ErrorUri,
	}

	redirectTo, apiErr := ctrl.signinProviderProviderCallback(
		ctx,
		providerCallbackData,
	)
	if apiErr != nil {
		return ctrl.sendRedirectError(redirectTo, apiErr), nil
	}

	return api.SignInProviderCallbackPost302Response{
		Headers: api.SignInProviderCallbackPost302ResponseHeaders{
			Location: redirectTo.String(),
		},
	}, nil
}

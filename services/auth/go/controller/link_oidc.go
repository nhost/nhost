package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	oapimw "github.com/nhost/nhost/internal/lib/oapi/middleware"
	"github.com/nhost/nhost/services/auth/go/api"
	"github.com/nhost/nhost/services/auth/go/pkce"
	"github.com/nhost/nhost/services/auth/go/providers"
	"github.com/nhost/nhost/services/auth/go/sql"
)

const oidcLinkCodePrefix = "oidc-link:"

type oidcLinkState struct {
	UserID   uuid.UUID `json:"userId"`
	Verifier string    `json:"verifier"`
}

type oidcLinkIdentity struct {
	ProviderID     string `json:"provider"`
	Issuer         string `json:"issuer"`
	ClientID       string `json:"clientId"`
	ProviderUserID string `json:"providerUserId"`
}

func (ctrl *Controller) LinkOidc( //nolint:ireturn
	ctx context.Context, req api.LinkOidcRequestObject,
) (api.LinkOidcResponseObject, error) {
	options := deptr(req.Body)
	intent := providers.State{
		Connect: nil,
		Options: &api.SignUpOptions{
			AllowedRoles: nil,
			DefaultRole:  nil,
			DisplayName:  nil,
			Locale:       nil,
			Metadata:     nil,
			RedirectTo:   options.RedirectTo,
		},
		State:         options.State,
		Flow:          oidcFlowLink,
		CodeChallenge: &options.CodeChallenge,
	}

	location, _, apiErr := ctrl.startOIDC(ctx, req.Provider, intent)
	if apiErr != nil {
		return ctrl.sendError(apiErr), nil
	}

	return api.LinkOidc200JSONResponse{RedirectUrl: location}, nil
}

func (ctrl *Controller) CompleteLinkOidc( //nolint:ireturn
	ctx context.Context, req api.CompleteLinkOidcRequestObject,
) (api.CompleteLinkOidcResponseObject, error) {
	userID, _, apiErr := ctrl.oidcLinkUser(ctx)
	if apiErr != nil {
		return ctrl.sendError(apiErr), nil
	}

	provider := ctrl.oidcProviders.Get(req.Provider)
	if provider == nil {
		return ctrl.sendError(ErrDisabledEndpoint), nil
	}

	body := deptr(req.Body)

	identity, apiErr := ctrl.decodeOIDCLinkIdentity(body.Code)
	if apiErr != nil {
		return ctrl.sendError(apiErr), nil
	}

	if identity.ProviderID != provider.ID() || identity.Issuer != provider.Issuer() ||
		identity.ClientID != provider.ClientID() {
		return ctrl.sendError(ErrInvalidRequest), nil
	}

	ctx = oidcRequestContext(ctx)

	logger := oapimw.LoggerFromContext(ctx).With(slog.String("provider", req.Provider))
	if apiErr := ctrl.wf.linkOIDCProviderWithCode(ctx, sql.LinkUserProviderWithPKCECodeParams{
		UserID:         pgtype.UUID{Bytes: userID, Valid: true},
		CodeHash:       sql.Text(oidcLinkCodeHash(body.Code)),
		CodeChallenge:  sql.Text(pkce.ComputeS256Challenge(body.CodeVerifier)),
		ProviderID:     sql.Text(identity.ProviderID),
		Issuer:         sql.Text(identity.Issuer),
		ProviderUserID: sql.Text(identity.ProviderUserID),
	}, logger); apiErr != nil {
		return ctrl.sendError(apiErr), nil
	}

	return api.CompleteLinkOidc200JSONResponse(api.OK), nil
}

func (ctrl *Controller) prepareOIDCLink(
	ctx context.Context, verifier string, expiresAt time.Time, logger *slog.Logger,
) (*oidcLinkState, time.Time, *APIError) {
	userID, sessionExpiry, apiErr := ctrl.oidcLinkUser(ctx)
	if apiErr != nil {
		return nil, time.Time{}, apiErr
	}

	// Auth carries the upstream verifier in signed state. The application retains its own verifier.
	encrypted, err := ctrl.encrypter.Encrypt([]byte(verifier))
	if err != nil {
		logger.ErrorContext(ctx, "failed to encrypt OIDC verifier", logError(err))
		return nil, time.Time{}, ErrInternalServerError
	}

	if sessionExpiry.Before(expiresAt) {
		expiresAt = sessionExpiry
	}

	return &oidcLinkState{UserID: userID, Verifier: string(encrypted)}, expiresAt, nil
}

func (ctrl *Controller) oidcLinkUser(ctx context.Context) (uuid.UUID, time.Time, *APIError) {
	token, ok := ctrl.wf.jwtGetter.FromContext(ctx)
	if !ok {
		return uuid.Nil, time.Time{}, ErrInvalidRequest
	}

	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return uuid.Nil, time.Time{}, ErrInvalidRequest
	}

	// OAuth2 tokens use the same signing key and issuer and carry a client audience.
	if _, hasAudience := claims["aud"]; hasAudience {
		return uuid.Nil, time.Time{}, ErrInvalidRequest
	}

	userID, err := ctrl.wf.jwtGetter.GetUserID(token)
	if err != nil || userID == uuid.Nil ||
		ctrl.wf.jwtGetter.GetCustomClaim(token, "x-hasura-user-id") != userID.String() {
		return uuid.Nil, time.Time{}, ErrInvalidRequest
	}

	expiration, err := token.Claims.GetExpirationTime()
	if err != nil || expiration == nil {
		return uuid.Nil, time.Time{}, ErrInvalidRequest
	}

	return userID, expiration.Time, nil
}

func (ctrl *Controller) oidcUpstreamVerifier(
	request *http.Request, state *oidcBrowserState,
) (string, *APIError) {
	if state.Link != nil {
		verifier, err := ctrl.encrypter.Decrypt([]byte(state.Link.Verifier))
		if err != nil {
			return "", ErrInvalidState
		}

		return string(verifier), nil
	}

	cookie, err := request.Cookie(oidcCookie(state.Nonce, "", -1).Name)
	if err != nil {
		return "", ErrInvalidState
	}

	return cookie.Value, nil
}

func (ctrl *Controller) createOIDCLinkRedirect(
	ctx context.Context,
	state *oidcBrowserState,
	providerUserID string,
	redirect *url.URL,
	logger *slog.Logger,
) (string, *APIError) {
	if !time.Now().Before(state.expiresAt) {
		return "", ErrInvalidState
	}

	data, err := json.Marshal(oidcLinkIdentity{
		ProviderID: state.ProviderID, Issuer: state.Issuer, ClientID: state.ClientID,
		ProviderUserID: providerUserID,
	})
	if err != nil {
		logger.ErrorContext(ctx, "failed to encode OIDC link identity", logError(err))
		return "", ErrInternalServerError
	}

	encrypted, err := ctrl.encrypter.Encrypt(append([]byte(oidcLinkCodePrefix), data...))
	if err != nil {
		logger.ErrorContext(ctx, "failed to encrypt OIDC link code", logError(err))
		return "", ErrInternalServerError
	}

	code := string(encrypted)
	if _, err := ctrl.wf.db.InsertPKCEAuthorizationCode(ctx, sql.InsertPKCEAuthorizationCodeParams{
		UserID:        state.Link.UserID,
		CodeHash:      oidcLinkCodeHash(code),
		CodeChallenge: deptr(state.Intent.CodeChallenge),
		RedirectTo:    sql.Text(redirect.String()),
		ExpiresAt:     sql.TimestampTz(state.expiresAt),
	}); err != nil {
		logger.ErrorContext(ctx, "failed to store OIDC link code", logError(err))
		return "", ErrInternalServerError
	}

	return appendURLValues(redirect, map[string]string{"linkCode": code}).String(), nil
}

func (ctrl *Controller) decodeOIDCLinkIdentity(code string) (oidcLinkIdentity, *APIError) {
	var identity oidcLinkIdentity

	plain, err := ctrl.encrypter.Decrypt([]byte(code))
	if err != nil {
		return identity, ErrInvalidRequest
	}

	data, ok := bytes.CutPrefix(plain, []byte(oidcLinkCodePrefix))
	if !ok || json.Unmarshal(data, &identity) != nil || identity.ProviderUserID == "" {
		return identity, ErrInvalidRequest
	}

	return identity, nil
}

func oidcLinkCodeHash(code string) string {
	// The prefix is part of the stored key and separates link completion from session exchange.
	return oidcLinkCodePrefix + pkce.HashCode(code)
}

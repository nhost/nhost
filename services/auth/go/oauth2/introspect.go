package oauth2

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/nhost/nhost/services/auth/go/api"
	"github.com/nhost/nhost/services/auth/go/tokenpurpose"
)

func (p *Provider) IntrospectToken(
	ctx context.Context,
	req *api.OAuth2IntrospectRequest,
	logger *slog.Logger,
) (*api.OAuth2IntrospectResponse, *Error) {
	inactive := &api.OAuth2IntrospectResponse{Active: false} //nolint:exhaustruct

	if req.ClientId == nil || *req.ClientId == "" {
		return nil, &Error{
			Err:         "invalid_client",
			Description: "Client ID is required",
		}
	}

	client, err := p.db.GetOAuth2ClientByClientID(ctx, *req.ClientId)
	if err != nil {
		logger.ErrorContext(ctx, "error getting OAuth2 client", logError(err))
		return nil, &Error{Err: "invalid_client", Description: "Unknown client"}
	}

	if oauthErr := p.authenticateClient(
		client, req.ClientId, req.ClientSecret,
	); oauthErr != nil {
		return nil, oauthErr
	}

	hint := ""
	if req.TokenTypeHint != nil {
		hint = string(*req.TokenTypeHint)
	}

	if hint == "" || hint == TokenTypeRefreshToken {
		if resp := p.introspectRefreshToken(ctx, req.Token, *req.ClientId); resp != nil {
			return resp, nil
		}

		if hint == TokenTypeRefreshToken {
			return inactive, nil
		}
	}

	if resp := p.introspectAccessToken(ctx, req.Token, *req.ClientId, logger); resp != nil {
		return resp, nil
	}

	return inactive, nil
}

func (p *Provider) introspectRefreshToken(
	ctx context.Context,
	token string,
	clientID string,
) *api.OAuth2IntrospectResponse {
	tokenHash := HashToken(token)

	rt, err := p.db.GetOAuth2RefreshTokenByHash(ctx, tokenHash)
	if err != nil {
		return nil
	}

	if rt.ExpiresAt.Time.Before(time.Now()) || rt.ClientID != clientID {
		return nil
	}

	scope := strings.Join(rt.Scopes, " ")
	sub := rt.UserID.String()
	exp := int(rt.ExpiresAt.Time.Unix())
	iat := int(rt.CreatedAt.Time.Unix())
	tokenType := TokenTypeRefreshToken
	iss := p.signer.Issuer()
	sid := rt.ID.String()

	return &api.OAuth2IntrospectResponse{
		Active:    true,
		Aud:       nil,
		Jti:       nil,
		ClientId:  &rt.ClientID,
		Sid:       &sid,
		Sub:       &sub,
		Scope:     &scope,
		Exp:       &exp,
		Iat:       &iat,
		Iss:       &iss,
		TokenType: &tokenType,
	}
}

func (p *Provider) introspectAccessToken(
	ctx context.Context,
	token string,
	clientID string,
	logger *slog.Logger,
) *api.OAuth2IntrospectResponse {
	jwtToken, err := p.signer.Validate(token, tokenpurpose.OAuth2AccessToken)
	if err != nil {
		return nil
	}

	claims, err := extractValidatedClaims(jwtToken)
	if err != nil {
		return nil
	}

	owner := claims.clientID
	if !claims.hasClientID {
		if !slices.Contains(claims.Aud, clientID) {
			return nil
		}

		owner = clientID
	}

	if owner != clientID {
		return nil
	}

	if !p.accessTokenGrantActive(ctx, claims, logger) {
		return nil
	}

	exp := int(claims.Exp.Unix())
	iat := int(claims.Iat.Unix())
	tokenType := "access_token"

	var audPtr *[]string
	if len(claims.Aud) > 0 {
		audPtr = &claims.Aud
	}

	return &api.OAuth2IntrospectResponse{
		Active:    true,
		Aud:       audPtr,
		Jti:       nonEmpty(claims.jti),
		Sid:       nonEmpty(claims.sid),
		ClientId:  &owner,
		Sub:       &claims.Sub,
		Scope:     nonEmpty(claims.Scope),
		Exp:       &exp,
		Iat:       &iat,
		Iss:       &claims.Iss,
		TokenType: &tokenType,
	}
}

func extractClientID(claims jwt.MapClaims) (string, bool, error) {
	raw, present := claims["client_id"]
	if !present {
		return "", false, nil
	}

	clientID, ok := raw.(string)
	if !ok {
		return "", false, fmt.Errorf("unexpected client_id type %T", raw) //nolint:err113
	}

	return clientID, true, nil
}

// accessTokenGrantActive reports whether an access token's grant still exists.
// Tokens without a grant ID are not checked and stay active: the token endpoint
// adds one only when the OAuth2 custom claims block is configured, so tokens
// issued before grants existed, or while the block was unset, have none. A
// failed lookup reports the token as inactive.
func (p *Provider) accessTokenGrantActive(
	ctx context.Context,
	claims *ValidatedClaims,
	logger *slog.Logger,
) bool {
	if !claims.GrantID.Valid {
		return true
	}

	_, err := p.db.GetOAuth2GrantByID(ctx, claims.GrantID.UUID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		logger.ErrorContext(ctx, "error getting OAuth2 grant during introspection", logError(err))
	}

	return err == nil
}

// nonEmpty returns a pointer to s, or nil when s is empty.
func nonEmpty(s string) *string {
	if s == "" {
		return nil
	}

	return &s
}

// claimTimes returns the token's issued-at and expiry times; missing claims
// are zero times.
func claimTimes(claims jwt.MapClaims) (time.Time, time.Time, error) {
	var iat, exp time.Time

	expTime, err := claims.GetExpirationTime()
	if err != nil {
		return iat, exp, fmt.Errorf("error getting expiration time: %w", err)
	}

	if expTime != nil {
		exp = expTime.Time
	}

	iatTime, err := claims.GetIssuedAt()
	if err != nil {
		return iat, exp, fmt.Errorf("error getting issued at: %w", err)
	}

	if iatTime != nil {
		iat = iatTime.Time
	}

	return iat, exp, nil
}

func grantIDFromClaims(claims jwt.MapClaims) (uuid.NullUUID, error) {
	value, present := claims["grant_id"]
	if !present {
		return uuid.NullUUID{UUID: uuid.Nil, Valid: false}, nil
	}

	raw, ok := value.(string)
	if !ok {
		return uuid.NullUUID{}, fmt.Errorf("unexpected grant ID type %T", value) //nolint:err113
	}

	id, err := uuid.Parse(raw)
	if err != nil {
		return uuid.NullUUID{}, fmt.Errorf("invalid grant ID: %w", err)
	}

	return uuid.NullUUID{UUID: id, Valid: true}, nil
}

func extractValidatedClaims(token *jwt.Token) (*ValidatedClaims, error) {
	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return nil, errors.New("unexpected claims type") //nolint:err113
	}

	sub, err := claims.GetSubject()
	if err != nil {
		return nil, fmt.Errorf("error getting subject: %w", err)
	}

	iss, err := claims.GetIssuer()
	if err != nil {
		return nil, fmt.Errorf("error getting issuer: %w", err)
	}

	aud, err := claims.GetAudience()
	if err != nil {
		return nil, fmt.Errorf("error getting audience: %w", err)
	}

	iat, exp, err := claimTimes(claims)
	if err != nil {
		return nil, err
	}

	clientID, hasClientID, err := extractClientID(claims)
	if err != nil {
		return nil, fmt.Errorf("error getting client_id: %w", err)
	}

	sid, _ := claims["sid"].(string)
	jti, _ := claims["jti"].(string)

	scope, ok := claims["scope"].(string)
	if !ok && claims["scope"] != nil {
		return nil, fmt.Errorf( //nolint:err113
			"error getting scope: unexpected type %T", claims["scope"],
		)
	}

	grantID, err := grantIDFromClaims(claims)
	if err != nil {
		return nil, fmt.Errorf("error getting grant ID: %w", err)
	}

	return &ValidatedClaims{
		GrantID:     grantID,
		Sub:         sub,
		Aud:         aud,
		clientID:    clientID,
		hasClientID: hasClientID,
		sid:         sid,
		jti:         jti,
		Scope:       scope,
		Iat:         iat,
		Exp:         exp,
		Iss:         iss,
	}, nil
}

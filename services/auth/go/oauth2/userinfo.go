package oauth2

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/nhost/nhost/services/auth/go/api"
	"github.com/nhost/nhost/services/auth/go/sql"
)

// GetUserinfo returns current claims for an already-verified access token.
func (p *Provider) GetUserinfo( //nolint:funlen
	ctx context.Context,
	token *jwt.Token,
	logger *slog.Logger,
) (*api.OAuth2UserinfoResponse, *Error) {
	claims, err := extractValidatedClaims(token)
	if err != nil {
		return nil, &Error{Err: "invalid_token", Description: "Invalid access token"}
	}

	userID, err := uuid.Parse(claims.Sub)
	if err != nil {
		return nil, &Error{Err: "invalid_token", Description: "Invalid access token"}
	}

	if oauthErr := p.validateUserinfoGrant(ctx, claims.GrantID, logger); oauthErr != nil {
		return nil, oauthErr
	}

	scopes := strings.Fields(claims.Scope)

	user, err := p.db.GetUser(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, &Error{Err: "invalid_token", Description: "User not found"}
	}

	if err != nil {
		logger.ErrorContext(ctx, "error getting user", logError(err))
		return nil, &Error{Err: "server_error", Description: "Internal server error"}
	}

	var (
		email         *string
		emailVerified *bool
	)
	if slices.Contains(scopes, "email") && user.Email.Valid {
		email = &user.Email.String
		emailVerified = &user.EmailVerified
	}

	var (
		name    *string
		picture *string
		locale  *string
	)
	if slices.Contains(scopes, "profile") {
		if user.DisplayName != "" {
			name = &user.DisplayName
		}

		if user.AvatarUrl != "" {
			picture = &user.AvatarUrl
		}

		if user.Locale != "" {
			locale = &user.Locale
		}
	}

	var (
		phoneNumber         *string
		phoneNumberVerified *bool
	)
	if slices.Contains(scopes, "phone") && user.PhoneNumber.Valid {
		phoneNumber = &user.PhoneNumber.String
		phoneNumberVerified = &user.PhoneNumberVerified
	}

	resp := &api.OAuth2UserinfoResponse{
		Sub:                  userID.String(),
		Email:                email,
		EmailVerified:        emailVerified,
		Locale:               locale,
		Name:                 name,
		PhoneNumber:          phoneNumber,
		PhoneNumberVerified:  phoneNumberVerified,
		Picture:              picture,
		AdditionalProperties: nil,
	}

	if oauthErr := p.addUserinfoGraphQLClaims(
		ctx, resp, scopes, user, userID, claims.GrantID, logger,
	); oauthErr != nil {
		return nil, oauthErr
	}

	return resp, nil
}

func (p *Provider) validateUserinfoGrant(
	ctx context.Context,
	grantID uuid.NullUUID,
	logger *slog.Logger,
) *Error {
	if !grantID.Valid {
		return nil
	}

	_, err := p.db.GetOAuth2GrantByID(ctx, grantID.UUID)
	if errors.Is(err, pgx.ErrNoRows) {
		logger.WarnContext(ctx, "OAuth2 grant not found")
		return &Error{Err: "invalid_token", Description: "Invalid grant"}
	}

	if err != nil {
		logger.ErrorContext(ctx, "error getting OAuth2 grant", logError(err))
		return &Error{Err: "server_error", Description: "Internal server error"}
	}

	return nil
}

func (p *Provider) addUserinfoGraphQLClaims(
	ctx context.Context,
	resp *api.OAuth2UserinfoResponse,
	scopes []string,
	user sql.AuthUser,
	userID uuid.UUID,
	grantID uuid.NullUUID,
	logger *slog.Logger,
) *Error {
	graphqlRoles := extractGraphQLRoles(scopes)

	if len(graphqlRoles) == 0 && !slices.Contains(scopes, "graphql") {
		return nil
	}

	roles, err := p.resolveUserGraphQLRoles(ctx, user, userID)
	if err != nil {
		logger.ErrorContext(ctx, "error resolving user roles", logError(err))

		return &Error{Err: "server_error", Description: "Internal server error"}
	}

	allowedRoles, defaultRole := roles.AllowedRoles, roles.DefaultRole

	if len(graphqlRoles) > 0 {
		for _, r := range graphqlRoles {
			if !slices.Contains(roles.AllowedRoles, r) {
				return &Error{
					Err:         "access_denied",
					Description: "User does not have the requested role",
				}
			}
		}

		allowedRoles = graphqlRoles
		defaultRole = graphqlRoles[0]
	}

	var (
		ns string
		c  map[string]any
	)
	if grantID.Valid && p.signer.OAuth2ClaimsConfigured() {
		ns, c, err = p.signer.RawOAuth2GraphQLClaims(
			ctx, userID, grantID.UUID, roles.IsAnonymous, allowedRoles, defaultRole, nil, logger,
		)
	} else {
		ns, c, err = p.signer.RawGraphQLClaims(
			ctx, userID, roles.IsAnonymous, allowedRoles, defaultRole, nil, logger,
		)
	}

	if errors.Is(err, ErrGrantNotFound) {
		logger.WarnContext(ctx, "OAuth2 grant not found", logError(err))
		return &Error{Err: "invalid_token", Description: "Invalid grant"}
	}

	if err != nil {
		logger.ErrorContext(ctx, "error creating GraphQL claims", logError(err))

		return &Error{Err: "server_error", Description: "Internal server error"}
	}

	resp.Set(ns, c)

	return nil
}

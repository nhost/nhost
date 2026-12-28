package middleware

import (
	"context"
	"crypto/subtle"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// SessionResult is the resolved Hasura role and session variables extracted
// from a successfully validated JWT.
type SessionResult struct {
	// Role is the value of the x-hasura-default-role claim, or the value of
	// the X-Hasura-Role header when a role override is supplied and present
	// in x-hasura-allowed-roles.
	Role string
	// Variables holds every x-hasura-* claim from the JWT (keys lowercased,
	// non-prefixed claims filtered out). Always includes "x-hasura-role".
	Variables map[string]any
}

// JWTAuthenticator resolves a session from a JWT, returning a nil result and
// no error if no token was found. AuthenticateWithExpiration also returns the
// token expiry so long-lived connections can close when the token expires.
//
//go:generate mockgen -package mock -destination mock/jwt_authenticator.go . JWTAuthenticator
type JWTAuthenticator interface {
	Authenticate(headers http.Header, roleOverride string) (*SessionResult, error)
	AuthenticateWithExpiration(
		headers http.Header, roleOverride string,
	) (*SessionResult, *time.Time, error)
}

// noOpJWTAuthenticator implements JWTAuthenticator by always returning
// (nil, nil), meaning no token was found. Useful when JWT auth is disabled.
type noOpJWTAuthenticator struct{}

func (noOpJWTAuthenticator) Authenticate(http.Header, string) (*SessionResult, error) {
	return nil, nil //nolint:nilnil // (nil, nil) is the documented "no token found" signal of JWTAuthenticator
}

func (noOpJWTAuthenticator) AuthenticateWithExpiration(
	http.Header, string,
) (*SessionResult, *time.Time, error) {
	return nil, nil, nil
}

// NewNoOpJWTAuthenticator returns a JWTAuthenticator that never finds a token.
// Use this when JWT authentication is disabled and callers should fall through
// to the public role.
//
//nolint:ireturn // Callers only need the interface, not its private implementation.
func NewNoOpJWTAuthenticator() JWTAuthenticator {
	return noOpJWTAuthenticator{}
}

type sessionCtxKey struct{}

// SessionVariables carries the resolved role and the Hasura session variables
// for the current request. The "x-hasura-role" key in Variables always matches
// Role; downstream code can rely on either. ExpiresAt is set only for JWT-backed
// sessions and is nil for admin-secret and public-role sessions.
//
// IsAdminSecret records whether the request presented a valid X-Hasura-Admin-Secret,
// regardless of role overrides. A JWT with the admin role does not set it.
type SessionVariables struct {
	Role          string
	Variables     map[string]any
	ExpiresAt     *time.Time
	IsAdminSecret bool
}

const (
	sessionHeaderAdminSecret = "X-Hasura-Admin-Secret" //nolint:gosec // header name, not a secret value
	sessionHeaderRole        = "X-Hasura-Role"
	sessionVariablesPrefix   = "X-Hasura-"

	publicRole = "public"
	adminRole  = "admin"
)

// SessionFromContext returns the session stored on ctx, or nil if none is set.
func SessionFromContext(ctx context.Context) *SessionVariables {
	session, ok := ctx.Value(sessionCtxKey{}).(*SessionVariables)
	if !ok {
		return nil
	}

	return session
}

// SessionToContext stores an already resolved session without validating it.
func SessionToContext(ctx context.Context, session *SessionVariables) context.Context {
	return context.WithValue(ctx, sessionCtxKey{}, session)
}

// ExtractSession resolves a session from the request headers using the
// precedence admin-secret → JWT → public-role. Returns an error only when JWT
// authentication itself fails; an unrecognised request falls through to the
// public role.
func ExtractSession(
	adminSecret string,
	jwtAuth JWTAuthenticator,
	headers http.Header,
) (*SessionVariables, error) {
	// Constant-time comparison avoids leaking how many leading bytes of the
	// admin secret a caller guessed correctly. The explicit empty-secret guard
	// is kept so an unset admin secret never authenticates an absent or empty
	// header (ConstantTimeCompare("", "") would otherwise return 1).
	if adminSecret != "" &&
		subtle.ConstantTimeCompare(
			[]byte(adminSecret),
			[]byte(headers.Get(sessionHeaderAdminSecret)),
		) == 1 {
		return extractAdminSession(headers), nil
	}

	roleOverride := headers.Get(sessionHeaderRole)

	result, expiresAt, err := jwtAuth.AuthenticateWithExpiration(headers, roleOverride)
	if err != nil {
		return nil, fmt.Errorf("jwt authentication: %w", err)
	}

	if result != nil {
		return &SessionVariables{
			Role:          result.Role,
			Variables:     result.Variables,
			ExpiresAt:     expiresAt,
			IsAdminSecret: false,
		}, nil
	}

	return &SessionVariables{
		Role:          publicRole,
		Variables:     map[string]any{"x-hasura-role": publicRole},
		ExpiresAt:     nil,
		IsAdminSecret: false,
	}, nil
}

func extractAdminSession(headers http.Header) *SessionVariables {
	role := adminRole

	r := headers.Get(sessionHeaderRole)
	if r != "" {
		role = r
	}

	variables := make(map[string]any)

	for key, values := range headers {
		if strings.HasPrefix(key, sessionVariablesPrefix) && len(values) > 0 &&
			key != sessionHeaderAdminSecret &&
			key != sessionHeaderRole {
			variables[strings.ToLower(key)] = values[0]
		}
	}

	variables["x-hasura-role"] = role

	return &SessionVariables{
		Role:          role,
		Variables:     variables,
		ExpiresAt:     nil,
		IsAdminSecret: true,
	}
}

// Session returns a Gin middleware that calls ExtractSession on each request,
// stores the resolved SessionVariables on the request context, and aborts with
// HTTP 401 on JWT errors.
func Session(adminSecret string, jwtAuth JWTAuthenticator) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		logger := LoggerFromContext(ctx.Request.Context())

		session, err := ExtractSession(adminSecret, jwtAuth, ctx.Request.Header)
		if err != nil {
			logger.Error("jwt authentication failed", slog.String("error", err.Error()))
			ctx.JSON(http.StatusUnauthorized, gin.H{"error": "authentication failed"})
			ctx.Abort()

			return
		}

		newCtx := SessionToContext(ctx.Request.Context(), session)
		newCtx = AddLoggerAttrs(
			newCtx,
			slog.Group("session", slog.String("role", session.Role)),
		)

		ctx.Request = ctx.Request.WithContext(newCtx)

		ctx.Next()
	}
}

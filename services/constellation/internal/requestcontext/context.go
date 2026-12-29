// Package requestcontext stores request-scoped values in a [context.Context].
// The client header accessor also accepts a [*gin.Context] and reads the
// headers from its underlying [*http.Request] context.
//
// The request logger lives in [github.com/nhost/nhost/internal/lib/oapi/middleware]
// (LoggerToContext/LoggerFromContext/AddLoggerAttrs); use that directly.
package requestcontext

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"
)

// clientHeadersCtxKey keys the [http.Header] stashed by [ClientHeadersToContext]
// and read back by [ClientHeadersFromContext].
type clientHeadersCtxKey struct{}

// ClientHeaders saves a snapshot of the incoming headers for remote schema forwarding.
func ClientHeaders() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		withHeaders := ClientHeadersToContext(ctx.Request.Context(), ctx.Request.Header.Clone())
		ctx.Request = ctx.Request.WithContext(withHeaders)
		ctx.Next()
	}
}

// ClientHeadersFromContext retrieves the client HTTP headers from context.
func ClientHeadersFromContext(
	ctx context.Context, //nolint:contextcheck // gin.Context unwrap to request ctx is intentional; see package doc
) http.Header {
	ginCtx, ok := ctx.(*gin.Context)
	if ok {
		ctx = ginCtx.Request.Context()
	}

	headers, ok := ctx.Value(clientHeadersCtxKey{}).(http.Header)
	if !ok {
		return nil
	}

	return headers
}

// ClientHeadersToContext stores the client HTTP headers in the context.
func ClientHeadersToContext(ctx context.Context, headers http.Header) context.Context {
	return context.WithValue(ctx, clientHeadersCtxKey{}, headers)
}

// MutationSession holds the resolved role and session variables for a SQL
// mutation. Variables must be treated as read-only.
type MutationSession struct {
	Role      string
	Variables map[string]any
}

type mutationSessionCtxKey struct{}

// MutationSessionToContext scopes the resolved session to SQL mutation execution.
func MutationSessionToContext(ctx context.Context, session MutationSession) context.Context {
	return context.WithValue(ctx, mutationSessionCtxKey{}, session)
}

// MutationSessionFromContext returns the resolved session if this context is
// scoped to SQL mutation execution.
func MutationSessionFromContext(ctx context.Context) (MutationSession, bool) {
	session, ok := ctx.Value(mutationSessionCtxKey{}).(MutationSession)

	return session, ok
}

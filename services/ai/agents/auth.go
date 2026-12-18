package agents

import (
	"context"
	"crypto/subtle"
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gqlgo/gqlgenc/clientv2"
	"github.com/nhost/nhost/services/ai/internal/callerheaders"
)

var errForbidden = errors.New("forbidden")

const authorizeTimeout = 10 * time.Second

func (s *Service) authorizeRequest(c *gin.Context, sessionID string) error {
	adminSecret := c.GetHeader("X-Hasura-Admin-Secret")
	role := c.GetHeader("X-Hasura-Role")
	// Only bypass when the caller is acting as admin. If X-Hasura-Role is set
	// to a non-admin role, Hasura's contract is to impersonate that role and
	// apply its permissions, so fall through and let Hasura evaluate.
	if s.adminSecret != "" &&
		subtle.ConstantTimeCompare([]byte(adminSecret), []byte(s.adminSecret)) == 1 &&
		(role == "" || role == "admin") {
		return nil
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), authorizeTimeout)
	defer cancel()

	resp, err := s.hasuraAuth.GetAgentSession(
		ctx,
		sessionID,
		withUserHeaders(c.Request.Header),
	)
	if err != nil || resp.AiAgentSession == nil {
		return errForbidden
	}

	return nil
}

func withUserHeaders(headers http.Header) clientv2.RequestInterceptor {
	return func(
		ctx context.Context,
		req *http.Request,
		gqlInfo *clientv2.GQLRequestInfo,
		res any,
		next clientv2.RequestInterceptorFunc,
	) error {
		callerheaders.Forward(req.Header, headers)

		return next(ctx, req, gqlInfo, res)
	}
}

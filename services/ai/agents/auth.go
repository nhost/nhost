package agents

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gqlgo/gqlgenc/clientv2"
	oapimw "github.com/nhost/nhost/internal/lib/oapi/middleware"
)

var errForbidden = errors.New("forbidden")

const authorizeTimeout = 10 * time.Second

func (s *Service) authorizeRequest(c *gin.Context, sessionID string) error {
	// Hasura must evaluate permissions when the admin impersonates another role.
	session := oapimw.SessionFromContext(c.Request.Context())
	if session != nil && session.IsAdminSecret && session.Role == "admin" {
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
		if auth := headers.Get("Authorization"); auth != "" {
			req.Header.Set("Authorization", auth)
		}

		for key, values := range headers {
			if !strings.HasPrefix(strings.ToLower(key), "x-hasura-") {
				continue
			}

			req.Header.Del(key)

			for _, v := range values {
				req.Header.Add(key, v)
			}
		}

		return next(ctx, req, gqlInfo, res)
	}
}
